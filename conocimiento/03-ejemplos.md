# Ejemplos completos de herramientas

Herramientas de ejemplo listas para pasar a create_tool. Sirven de modelo
para crear otras parecidas.

## Ejemplo: tiempo de una ciudad (node, API sin clave)

Usa Open-Meteo, que no necesita clave: primero busca las coordenadas de la
ciudad y luego pide la previsión.

- name: tiempo_ciudad
- description: Da el tiempo actual y la previsión de 3 días de una ciudad (Open-Meteo, sin clave).
- parameters: {"ciudad": {"type": "string", "description": "Nombre de la ciudad"}}
- required: ["ciudad"]
- runtime: node
- test_args: {"ciudad": "Bilbao"}

```javascript
const fs = require('fs');
async function main() {
  let raw = ''; try { raw = fs.readFileSync(0, 'utf8'); } catch (e) {}
  const args = JSON.parse(raw.trim() || process.env.INFINITO_ARGS || '{}');
  if (!args.ciudad) { console.log("Falta 'ciudad'"); return 1; }
  const g = await (await fetch('https://geocoding-api.open-meteo.com/v1/search?count=1&language=es&name=' + encodeURIComponent(args.ciudad))).json();
  if (!g.results || !g.results.length) { console.log('No encuentro la ciudad ' + args.ciudad); return 1; }
  const { latitude, longitude, name, country } = g.results[0];
  const u = `https://api.open-meteo.com/v1/forecast?latitude=${latitude}&longitude=${longitude}` +
    '&current=temperature_2m,weather_code,wind_speed_10m&daily=temperature_2m_max,temperature_2m_min,precipitation_probability_max&forecast_days=3&timezone=auto';
  const w = await (await fetch(u)).json();
  console.log(JSON.stringify({ lugar: `${name} (${country})`, ahora: w.current, dias: w.daily }, null, 2));
  return 0;
}
main().then(c => process.exit(c)).catch(e => { console.log('Error: ' + e.message); process.exit(1); });
```

## Ejemplo: resumen de un CSV (python)

- name: resumen_csv
- description: Resume un archivo CSV del proyecto: filas, columnas y estadísticas de las columnas numéricas.
- parameters: {"ruta": {"type": "string", "description": "Ruta del CSV, relativa al proyecto"}, "separador": {"type": "string", "description": "Separador (por defecto lo detecta)"}}
- required: ["ruta"]
- runtime: python

```python
import csv, json, os, statistics, sys
args = json.loads(sys.stdin.read() or os.environ.get("INFINITO_ARGS", "{}"))
ruta = args.get("ruta")
if not ruta or not os.path.isfile(ruta):
    print(f"No encuentro el archivo {ruta!r}"); sys.exit(1)
with open(ruta, newline="", encoding="utf-8", errors="replace") as f:
    muestra = f.read(4096); f.seek(0)
    sep = args.get("separador") or csv.Sniffer().sniff(muestra, ",;\t|").delimiter
    filas = list(csv.DictReader(f, delimiter=sep))
res = {"filas": len(filas), "columnas": list(filas[0].keys()) if filas else [], "numericas": {}}
for col in res["columnas"]:
    nums = []
    for r in filas:
        try: nums.append(float((r[col] or "").replace(",", ".")))
        except ValueError: pass
    if len(nums) > len(filas) / 2:
        res["numericas"][col] = {"min": min(nums), "max": max(nums), "media": round(statistics.mean(nums), 4)}
print(json.dumps(res, ensure_ascii=False, indent=2))
```

## Ejemplo: conversor de unidades (node, sin internet)

- name: convertir_unidades
- description: Convierte entre unidades de longitud, peso y temperatura (km, m, cm, mi, ft, in, kg, g, lb, oz, C, F, K).
- parameters: {"valor": {"type": "number", "description": "Cantidad"}, "de": {"type": "string", "description": "Unidad de origen"}, "a": {"type": "string", "description": "Unidad de destino"}}
- required: ["valor", "de", "a"]
- runtime: node
- test_args: {"valor": 10, "de": "km", "a": "mi"}

```javascript
const fs = require('fs');
let raw = ''; try { raw = fs.readFileSync(0, 'utf8'); } catch (e) {}
const { valor, de, a } = JSON.parse(raw.trim() || process.env.INFINITO_ARGS || '{}');
const f = { km: 1000, m: 1, cm: 0.01, mm: 0.001, mi: 1609.344, ft: 0.3048, in: 0.0254,
            kg: 1, g: 0.001, lb: 0.45359237, oz: 0.028349523 };
const grupo = u => ['km','m','cm','mm','mi','ft','in'].includes(u) ? 'l' : ['kg','g','lb','oz'].includes(u) ? 'p' : ['C','F','K'].includes(u) ? 't' : null;
if (typeof valor !== 'number' || !grupo(de) || grupo(de) !== grupo(a)) {
  console.log('Unidades no válidas o de distinto tipo'); process.exit(1);
}
let r;
if (grupo(de) === 't') {
  const c = de === 'C' ? valor : de === 'F' ? (valor - 32) * 5 / 9 : valor - 273.15;
  r = a === 'C' ? c : a === 'F' ? c * 9 / 5 + 32 : c + 273.15;
} else r = valor * f[de] / f[a];
console.log(`${valor} ${de} = ${+r.toFixed(6)} ${a}`);
```

## Ejemplo: tamaño de carpetas (shell)

- name: tamano_carpetas
- description: Dice cuánto ocupa cada subcarpeta de una carpeta del proyecto, de mayor a menor.
- parameters: {"carpeta": {"type": "string", "description": "Carpeta relativa al proyecto (por defecto la raíz)"}}
- runtime: shell

```sh
#!/bin/sh
ARGS="${INFINITO_ARGS:-$(cat)}"
dir=$(printf '%s' "$ARGS" | sed -n 's/.*"carpeta"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
[ -z "$dir" ] && dir=.
[ -d "$dir" ] || { echo "No existe $dir"; exit 1; }
du -sk "$dir"/* 2>/dev/null | sort -rn | head -30 | awk '{printf "%8.1f MB  %s\n", $1/1024, $2}'
```

## Ejemplo: herramienta que usa una clave de API

Si una API necesita clave, NO la escribas en el código ni en la descripción.
Pide al usuario que la guarde una vez en un archivo de la carpeta de la
herramienta y léela desde ahí:

```python
import os, pathlib, sys
clave_f = pathlib.Path(os.environ["INFINITO_TOOL_DIR"]) / "clave.txt"
if not clave_f.exists():
    print(f"Falta la clave: guárdala en {clave_f}"); sys.exit(1)
clave = clave_f.read_text().strip()
```

Para guardarla, usa run_command (pide permiso) con la ruta exacta que te dé
el error; write_file no puede escribir fuera de la carpeta del proyecto.
