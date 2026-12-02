# Plantillas de herramientas por lenguaje

Plantillas mínimas para el código de create_tool. Todas leen los argumentos
JSON de la entrada estándar (o de INFINITO_ARGS), validan, trabajan y
escriben el resultado. Cópialas y rellena la parte del trabajo.

## Plantilla Python (runtime python)

Usa solo la biblioteca estándar si puedes (json, urllib, csv, re, math,
datetime, pathlib, zipfile, sqlite3, statistics). Así funciona sin instalar
nada.

```python
import json, os, sys

def main():
    raw = sys.stdin.read() or os.environ.get("INFINITO_ARGS", "{}")
    try:
        args = json.loads(raw or "{}")
    except json.JSONDecodeError as e:
        print(f"Argumentos no válidos: {e}")
        return 1
    texto = args.get("texto")
    if not texto:
        print("Falta el argumento 'texto'")
        return 1
    # --- trabajo ---
    resultado = {"palabras": len(texto.split()), "caracteres": len(texto)}
    # ---------------
    print(json.dumps(resultado, ensure_ascii=False, indent=2))
    return 0

if __name__ == "__main__":
    sys.exit(main())
```

Para pedir datos a internet en Python sin instalar nada:

```python
import json, urllib.request, urllib.parse
url = "https://api.ejemplo.com/datos?" + urllib.parse.urlencode({"q": "bilbao"})
req = urllib.request.Request(url, headers={"User-Agent": "Infinito"})
with urllib.request.urlopen(req, timeout=30) as r:
    datos = json.load(r)
```

## Plantilla Node.js (runtime node)

Node.js viene con Infinito, así que esta es la opción más segura en todos los
sistemas, también en la app de Android. Node 18+ tiene fetch integrado. Usa
módulos integrados (fs, path, os, crypto, zlib, child_process) con require.

```javascript
const fs = require('fs');

async function main() {
  let raw = '';
  try { raw = fs.readFileSync(0, 'utf8'); } catch (e) {}
  if (!raw.trim()) raw = process.env.INFINITO_ARGS || '{}';
  let args;
  try { args = JSON.parse(raw); } catch (e) {
    console.log('Argumentos no válidos: ' + e.message); return 1;
  }
  if (!args.texto) { console.log("Falta el argumento 'texto'"); return 1; }
  // --- trabajo ---
  const resultado = { palabras: args.texto.trim().split(/\s+/).length };
  // ---------------
  console.log(JSON.stringify(resultado, null, 2));
  return 0;
}

main().then(code => process.exit(code ?? 0))
      .catch(e => { console.log('Error: ' + (e.stack || e)); process.exit(1); });
```

Para pedir datos a internet en Node:

```javascript
const r = await fetch('https://api.ejemplo.com/datos?q=' + encodeURIComponent(args.q),
                      { headers: { 'User-Agent': 'Infinito' } });
if (!r.ok) { console.log('HTTP ' + r.status + ': ' + await r.text()); return 1; }
const datos = await r.json();
```

## Plantilla shell (runtime shell)

Para Linux, Termux y la app de Android. Infinito añade #!/bin/sh si falta.
Leer JSON en shell es incómodo: si hay python o node, mejor usa esos. Si no,
para argumentos simples puedes extraerlos así (o usar jq si system_info dice
que existe):

```sh
#!/bin/sh
ARGS="${INFINITO_ARGS:-$(cat)}"
# Valor de una clave de texto sencilla (sin comillas dentro):
carpeta=$(printf '%s' "$ARGS" | sed -n 's/.*"carpeta"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
[ -z "$carpeta" ] && carpeta="."
if [ ! -d "$carpeta" ]; then echo "No existe la carpeta $carpeta"; exit 1; fi
du -sh "$carpeta"
```

## Plantilla PowerShell (runtime powershell, Windows)

```powershell
$raw = [Console]::In.ReadToEnd()
if (-not $raw.Trim()) { $raw = $env:INFINITO_ARGS }
try { $args0 = $raw | ConvertFrom-Json } catch { Write-Output "Argumentos no válidos: $_"; exit 1 }
if (-not $args0.carpeta) { Write-Output "Falta el argumento 'carpeta'"; exit 1 }
# --- trabajo ---
$archivos = Get-ChildItem -Path $args0.carpeta -File -Recurse | Measure-Object -Property Length -Sum
# ---------------
[pscustomobject]@{ archivos = $archivos.Count; bytes = $archivos.Sum } | ConvertTo-Json
exit 0
```

## Dependencias

- Prefiere siempre la biblioteca estándar.
- Si de verdad necesitas un paquete de Python, instálalo una vez con
  run_command (pip install --user paquete; en Termux pip install paquete) y
  en el código captura ImportError para decir qué falta instalar.
- En Node, si necesitas un paquete npm, instálalo dentro de la carpeta de la
  herramienta (INFINITO_TOOL_DIR, que system_info y create_tool te dicen)
  con run_command: cd a esa carpeta y npm install paquete. require lo
  encontrará porque main.js está en esa carpeta.
