package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

// Ver la pantalla (1.8.0): la IA hace una captura del navegador o del
// escritorio y se la pasa a un modelo con visión para comprobar lo que hace
// (si la web que ha creado se ve bien, en qué estado está un programa…).

const screenVisionMax = 1600 // lado mayor de la imagen que se manda al modelo

var screenTools = []toolSpec{
	{Name: "screenshot",
		Desc: "Mira la pantalla: hace una captura del navegador (una web, o un HTML de tu carpeta) o del escritorio, la guarda en el proyecto y, si haces una pregunta, un modelo con visión te dice lo que se ve. Úsala para comprobar que lo que has hecho se ve bien (una web, un gráfico, una app) en vez de suponerlo.",
		Params: map[string]any{
			"target":    str("«navegador» (por defecto) o «escritorio»."),
			"url":       str("Dirección que abrir antes de la captura (navegador). Para un archivo del proyecto usa file, no url."),
			"file":      str("Archivo HTML o imagen del proyecto que abrir en el navegador antes de la captura."),
			"question":  str("Qué quieres saber de la captura (por ejemplo: «¿se ve bien el formulario? ¿hay errores?»). Vacío = describirla."),
			"path":      str("Dónde guardarla, relativo al proyecto (por defecto capturas/<fecha>.png)."),
			"full_page": boolean("Página entera y no solo lo visible (navegador)."),
			"look":      boolean("false para solo guardar la captura sin mirarla con el modelo de visión."),
		}},
}

func init() { agentTools = append(agentTools, screenTools...) }

func (c *Core) screenshotTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	target := strings.ToLower(strings.TrimSpace(argStr(a, "target")))
	p := argStr(a, "path")
	if p == "" {
		p = filepath.Join("capturas", time.Now().Format("20060102-150405")+".png")
	} else if filepath.Ext(p) == "" {
		p += ".png"
	}
	dst, err := insideDir(ws, p)
	if err != nil {
		return err.Error(), false
	}
	rel, _ := filepath.Rel(ws, dst)
	rel = filepath.ToSlash(rel)
	switch target {
	case "escritorio", "desktop", "pantalla", "screen":
		if err := captureDesktop(ctx, dst); err != nil {
			return "No pude capturar el escritorio: " + err.Error(), false
		}
	default:
		u := strings.TrimSpace(argStr(a, "url"))
		if f := argStr(a, "file"); f != "" {
			fp, err := insideDir(ws, f)
			if err != nil {
				return err.Error(), false
			}
			if _, err := os.Stat(fp); err != nil {
				return "No existe " + f, false
			}
			u = fileURL(fp)
		}
		if u != "" {
			if out, ok := c.browserTool(ctx, ws, map[string]any{"action": "open", "url": u}); !ok {
				return out, false
			}
		}
		if out, ok := c.browserTool(ctx, ws, map[string]any{"action": "screenshot", "path": rel, "full_page": argBool(a, "full_page")}); !ok {
			return out, false
		}
	}
	st, err := os.Stat(dst)
	if err != nil {
		return "La captura no se guardó.", false
	}
	msg := fmt.Sprintf("Captura guardada en %s (%s).", rel, humanSize(st.Size()))
	if v, ok := a["look"].(bool); ok && !v {
		return msg, true
	}
	q := argStr(a, "question")
	if q == "" {
		q = "Es una captura de pantalla. Describe lo que se ve, copia los textos importantes y di si hay errores, avisos o algo que se vea mal. Responde en español."
	} else {
		q = "Es una captura de pantalla. " + q + " Responde en español y menciona cualquier error o cosa que se vea mal."
	}
	small, err := visionCopy(dst)
	if err != nil {
		return msg + " No pude prepararla para mirarla: " + err.Error(), true
	}
	defer os.Remove(small)
	srel, _ := filepath.Rel(ws, small)
	seen, ok := c.analyzeImageTool(ctx, ws, map[string]any{"path": srel, "question": q})
	if !ok {
		return msg + "\nNo pude mirarla con un modelo de visión: " + seen, true
	}
	return msg + "\n\nLo que se ve:\n" + seen, true
}

func fileURL(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/… en Windows
	}
	return "file://" + p
}

// visionCopy hace una copia JPEG reducida de la captura para el modelo.
func visionCopy(src string) (string, error) {
	f, err := os.Open(src)
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > screenVisionMax || h > screenVisionMax {
		if w >= h {
			h, w = h*screenVisionMax/w, screenVisionMax
		} else {
			w, h = w*screenVisionMax/h, screenVisionMax
		}
		dst := image.NewRGBA(image.Rect(0, 0, max(w, 1), max(h, 1)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return "", err
	}
	out := filepath.Join(filepath.Dir(src), ".vision-"+randHex(3)+".jpg")
	return out, os.WriteFile(out, buf.Bytes(), 0o644)
}

// captureDesktop guarda una captura de todo el escritorio en dst (PNG).
func captureDesktop(ctx context.Context, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	run := func(name string, args ...string) error {
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s: %v %s", name, err, short(strings.TrimSpace(string(out)), 200))
		}
		if st, err := os.Stat(dst); err != nil || st.Size() == 0 {
			return fmt.Errorf("%s no guardó la imagen", name)
		}
		return nil
	}
	switch {
	case runtime.GOOS == "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms,System.Drawing
$b=[System.Windows.Forms.SystemInformation]::VirtualScreen
$bmp=New-Object System.Drawing.Bitmap $b.Width,$b.Height
$g=[System.Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen($b.Left,$b.Top,0,0,$bmp.Size)
$bmp.Save($env:INFINITO_SHOT,[System.Drawing.Imaging.ImageFormat]::Png)`
		cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", ps)
		cmd.Env = append(os.Environ(), "INFINITO_SHOT="+dst)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%v %s", err, short(strings.TrimSpace(string(out)), 300))
		}
		return nil
	case runtime.GOOS == "darwin":
		return run("screencapture", "-x", dst)
	case runtime.GOOS == "android" || isTermux() || isTermuxRuntime():
		return fmt.Errorf("Android no deja a las apps capturar la pantalla de otras. Puedes capturar webs con target=navegador")
	}
	var tried []string
	try := func(name string, args ...string) bool {
		if which(name) == "" {
			return false
		}
		tried = append(tried, name)
		return run(name, args...) == nil
	}
	wayland := os.Getenv("WAYLAND_DISPLAY") != ""
	if wayland {
		if try("grim", dst) || try("gnome-screenshot", "-f", dst) || try("spectacle", "-b", "-n", "-f", "-o", dst) {
			return nil
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if try("maim", dst) || try("scrot", "-o", dst) || try("import", "-window", "root", dst) || try("gnome-screenshot", "-f", dst) || try("spectacle", "-b", "-n", "-f", "-o", dst) {
			return nil
		}
	}
	if !wayland && os.Getenv("DISPLAY") == "" {
		return fmt.Errorf("no hay escritorio gráfico (ni DISPLAY ni WAYLAND_DISPLAY). Puedes capturar webs con target=navegador")
	}
	if len(tried) == 0 {
		return fmt.Errorf("no hay ningún programa de capturas: instala grim (Wayland), maim o scrot (X11)")
	}
	return fmt.Errorf("fallaron %s", strings.Join(tried, ", "))
}
