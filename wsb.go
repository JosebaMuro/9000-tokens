package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Puente con Windows Sandbox. Windows Sandbox es una máquina virtual que se
// abre en una ventana y no tiene una forma de ejecutar órdenes desde fuera,
// así que al arrancar ejecuta un pequeño programa (broker.ps1) que vigila
// una carpeta compartida: Infinito deja ahí trabajos (.job) y el programa
// los ejecuta y escribe su salida y su código de salida.

const wsbUser = `C:\Users\WDAGUtilityAccount\Desktop`

func wsbExe() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	p := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsSandbox.exe")
	if os.Getenv("SystemRoot") == "" {
		p = `C:\Windows\System32\WindowsSandbox.exe`
	}
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

func wsbCtl() string { return filepath.Join(dataDir(), "aislamiento", "windows") }

// wsbPath traduce una ruta de la carpeta de proyectos a la de la caja.
func wsbPath(host string) (string, error) {
	rel, err := filepath.Rel(pcDir(), host)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("la carpeta %s no está dentro de %s, la única que se comparte con Windows Sandbox", host, pcDir())
	}
	if rel == "." {
		return wsbUser + `\pc`, nil
	}
	return wsbUser + `\pc\` + strings.ReplaceAll(rel, "/", `\`), nil
}

const wsbBroker = `$ErrorActionPreference = 'Continue'
$ctl = 'C:\Users\WDAGUtilityAccount\Desktop\infinito'
$q = Join-Path $ctl 'cola'
$procs = @{}
$rt = 'C:\Users\WDAGUtilityAccount\Desktop\runtime'
foreach ($d in @("$rt\node", "$rt\python", "$rt\python\Scripts", "$rt\git\cmd")) { if (Test-Path $d) { $env:Path = "$env:Path;$d" } }
while ($true) {
  Set-Content -Path (Join-Path $ctl 'latido') -Value ([DateTime]::UtcNow.ToString('o'))
  foreach ($f in Get-ChildItem -Path $q -Filter '*.job' -ErrorAction SilentlyContinue) {
    try { $j = Get-Content -Raw -Path $f.FullName | ConvertFrom-Json } catch { continue }
    Remove-Item -Force $f.FullName
    $id = $j.id
    if ($j.type -eq 'stop') {
      $p = $procs[$j.target]
      if ($p) { & taskkill.exe /T /F /PID $p.Id | Out-Null }
      continue
    }
    $out = Join-Path $q "$id.out"; $err = Join-Path $q "$id.err"
    $p = Start-Process -FilePath 'powershell.exe' -ArgumentList @('-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',(Join-Path $q "$id.ps1")) -RedirectStandardOutput $out -RedirectStandardError $err -PassThru -WindowStyle Hidden
    $procs[$id] = $p
  }
  foreach ($k in @($procs.Keys)) {
    $p = $procs[$k]
    if ($p.HasExited) {
      Set-Content -Path (Join-Path $q "$k.code") -Value $p.ExitCode
      $procs.Remove($k)
    }
  }
  Start-Sleep -Milliseconds 250
}
`

var wsbMu sync.Mutex

func wsbAlive() bool {
	b, err := os.ReadFile(filepath.Join(wsbCtl(), "latido"))
	if err != nil {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff")))
	return err == nil && time.Since(t) < 10*time.Second
}

// wsbEnsure abre Windows Sandbox con el puente si no está abierto.
func wsbEnsure(ctx context.Context) error {
	wsbMu.Lock()
	defer wsbMu.Unlock()
	if wsbAlive() {
		return nil
	}
	exe := wsbExe()
	if exe == "" {
		return errors.New("Windows Sandbox no está activado en este equipo")
	}
	ctl := wsbCtl()
	if err := os.MkdirAll(filepath.Join(ctl, "cola"), 0o755); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(ctl, "latido"))
	if err := os.WriteFile(filepath.Join(ctl, "broker.ps1"), []byte(wsbBroker), 0o644); err != nil {
		return err
	}
	_ = os.MkdirAll(pcDir(), 0o755)
	_, _, _, noNet := sandboxCfg()
	netw := "Enable"
	if noNet {
		netw = "Disable"
	}
	mf := func(host, box string, ro bool) string {
		return fmt.Sprintf("  <MappedFolder><HostFolder>%s</HostFolder><SandboxFolder>%s</SandboxFolder><ReadOnly>%t</ReadOnly></MappedFolder>\n", xmlEsc(host), xmlEsc(box), ro)
	}
	folders := mf(pcDir(), wsbUser+`\pc`, false) + mf(ctl, wsbUser+`\infinito`, false)
	if rt := filepath.Join(dataDir(), "runtime"); dirExists(rt) {
		folders += mf(rt, wsbUser+`\runtime`, true)
	}
	wsb := "<Configuration>\n <Networking>" + netw + "</Networking>\n <MappedFolders>\n" + folders + " </MappedFolders>\n" +
		" <LogonCommand><Command>powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Minimized -File " + wsbUser + `\infinito\broker.ps1` + "</Command></LogonCommand>\n</Configuration>\n"
	cfgPath := filepath.Join(ctl, "infinito.wsb")
	if err := os.WriteFile(cfgPath, []byte(wsb), 0o644); err != nil {
		return err
	}
	if err := exec.Command(exe, cfgPath).Start(); err != nil {
		return fmt.Errorf("no se pudo abrir Windows Sandbox: %v", err)
	}
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		if wsbAlive() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return errors.New("Windows Sandbox no arrancó en 4 minutos (¿está abierta otra copia? Solo puede haber una)")
}


func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// wsbSubmit deja un trabajo en la cola y devuelve su id.
func wsbSubmit(ctx context.Context, ws, command string) (string, error) {
	if err := wsbEnsure(ctx); err != nil {
		return "", err
	}
	dir, err := wsbPath(ws)
	if err != nil {
		return "", err
	}
	id := "j" + strconv.FormatInt(time.Now().UnixNano(), 36) + randHex(2)
	q := filepath.Join(wsbCtl(), "cola")
	var sb strings.Builder
	sb.WriteString("$ProgressPreference = 'SilentlyContinue'\n")
	for _, e := range sandboxPassEnv(cmdEnv(ws)) {
		k, v, _ := strings.Cut(e, "=")
		if k == "INFINITO_PROJECT_DIR" {
			v = dir
		}
		sb.WriteString("$env:" + k + " = " + psQuote(v) + "\n")
	}
	sb.WriteString("Set-Location -LiteralPath " + psQuote(dir) + "\n")
	sb.WriteString(command + "\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\n")
	// UTF-8 con BOM: PowerShell 5 lo lee bien.
	if err := os.WriteFile(filepath.Join(q, id+".ps1"), append([]byte("\ufeff"), sb.String()...), 0o644); err != nil {
		return "", err
	}
	job, _ := json.Marshal(map[string]string{"id": id, "type": "run"})
	if err := os.WriteFile(filepath.Join(q, id+".tmp"), job, 0o644); err != nil {
		return "", err
	}
	return id, os.Rename(filepath.Join(q, id+".tmp"), filepath.Join(q, id+".job"))
}

func wsbStop(id string) {
	q := filepath.Join(wsbCtl(), "cola")
	job, _ := json.Marshal(map[string]string{"id": "s" + randHex(4), "type": "stop", "target": id})
	tmp := filepath.Join(q, "stop-"+id+".tmp")
	if os.WriteFile(tmp, job, 0o644) == nil {
		_ = os.Rename(tmp, filepath.Join(q, "stop-"+id+".job"))
	}
}

// wsbOutput devuelve la salida hasta ahora y el código si ya terminó.
func wsbOutput(id string) (string, int, bool) {
	q := filepath.Join(wsbCtl(), "cola")
	o, _ := os.ReadFile(filepath.Join(q, id+".out"))
	e, _ := os.ReadFile(filepath.Join(q, id+".err"))
	out := strings.TrimPrefix(string(o), "\ufeff") + strings.TrimPrefix(string(e), "\ufeff")
	c, err := os.ReadFile(filepath.Join(q, id+".code"))
	if err != nil {
		return out, 0, false
	}
	n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(string(c), "\ufeff")))
	return out, n, true
}

func wsbCleanup(id string) {
	q := filepath.Join(wsbCtl(), "cola")
	for _, ext := range []string{".ps1", ".out", ".err", ".code"} {
		os.Remove(filepath.Join(q, id+ext))
	}
}

// wsbRun ejecuta un comando en Windows Sandbox y espera a que termine.
func wsbRun(ctx context.Context, ws, command string, secs int) (string, bool) {
	id, err := wsbSubmit(ctx, ws, command)
	if err != nil {
		return "No se pudo usar Windows Sandbox: " + err.Error(), false
	}
	defer wsbCleanup(id)
	deadline := time.After(time.Duration(secs) * time.Second)
	for {
		if out, code, done := wsbOutput(id); done {
			res := short(out, toolOutMax)
			if strings.TrimSpace(res) == "" {
				res = "(sin salida)"
			}
			return res + fmt.Sprintf("\n[código de salida: %d · Windows Sandbox]", code), code == 0
		}
		if !wsbAlive() {
			out, _, _ := wsbOutput(id)
			return out + "\n[Windows Sandbox se ha cerrado]", false
		}
		select {
		case <-ctx.Done():
			wsbStop(id)
			out, _, _ := wsbOutput(id)
			return short(out, toolOutMax) + "\n[detenido por el usuario]", false
		case <-deadline:
			wsbStop(id)
			out, _, _ := wsbOutput(id)
			return short(out, toolOutMax) + fmt.Sprintf("\n[detenido: superó %d s]", secs), false
		case <-time.After(300 * time.Millisecond):
		}
	}
}
