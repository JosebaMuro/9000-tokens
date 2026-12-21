#!/usr/bin/env bash
# Instala el paquete offline del binario completo, abre la GUI sin navegador
# y comprueba que FreeLLMAPI responde y que la GUI lo ve.
set -euo pipefail
DIST="$1"
BIN=$(ls "$DIST"/infinito-* | grep -v ligero | grep -v avatares | grep -v '\.msi$' | head -1)
AVBIN=$(ls "$DIST"/infinito-avatares-* 2>/dev/null | grep -v ligero | head -1 || true)
export INFINITO_DATA="${RUNNER_TEMP:-/tmp}/infinito-data"
export INFINITO_HOME="${RUNNER_TEMP:-/tmp}/infinito-home"
export INFINITO_FILES="${RUNNER_TEMP:-/tmp}/infinito-files"
export INFINITO_GUI_TOKEN=prueba
rm -rf "$INFINITO_DATA" "$INFINITO_HOME"
"$BIN" version
"$BIN" install
# Entornos incluidos (1.10.0): Python en Linux y Windows, git en Windows,
# y el git integrado en todos.
PYB="$INFINITO_DATA/runtime/python/bin/python3"; [ -x "$PYB" ] || PYB="$INFINITO_DATA/runtime/python/python.exe"
"$PYB" -c "import ssl, sqlite3, json; print('python incluido OK')" || { echo "FALLO: Python incluido"; exit 1; }
if [ -e "$INFINITO_DATA/runtime/git/cmd/git.exe" ]; then
  "$INFINITO_DATA/runtime/git/cmd/git.exe" --version || { echo "FALLO: MinGit"; exit 1; }
fi
"$BIN" git version
# Voz local (1.16.0): Piper dice una frase con tildes y eñes y Whisper la
# entiende, todo en el equipo y sin FreeLLMAPI.
"$BIN" voz
VOZWAV="${RUNNER_TEMP:-/tmp}/voz-prueba.wav"
"$BIN" voz decir "Mañana iremos al pequeño café de la estación" -o "$VOZWAV" || { echo "FALLO: voz local (hablar)"; exit 1; }
OIDO=$("$BIN" voz escuchar "$VOZWAV") || { echo "FALLO: voz local (escuchar)"; exit 1; }
echo "Whisper ha entendido: $OIDO"
echo "$OIDO" | grep -qi "mañana" && echo "$OIDO" | grep -qi "pequeño" && echo "$OIDO" | grep -qi "estación" \
  || { echo "FALLO: la voz local no entiende bien las tildes o las eñes"; exit 1; }
# IA local (1.16.0): los dos motores vienen en el paquete y el modelo de chat
# más ligero (0,5 GB) se descarga y responde sin FreeLLMAPI.
IAB="$INFINITO_DATA/runtime/ia-local/bin"
for e in llama-server sd-server; do
  ls "$IAB/$e" "$IAB/$e.exe" 2>/dev/null | grep -q . || { echo "FALLO: falta el motor $e"; exit 1; }
done
"$BIN" ia
"$BIN" ia descargar qwen2.5-0.5b || { echo "FALLO: descargar el modelo local"; exit 1; }
RESP=$("$BIN" ia probar "Saluda en una frase corta.") || { echo "FALLO: chat con la IA local"; exit 1; }
echo "$RESP"
# Un modelo de 0,5B puede equivocarse en el contenido: aquí basta con que
# el motor cargue el modelo y conteste algo.
echo "$RESP" | grep -q "IA local · Qwen2.5 0.5B (.*): ..*[[:alpha:]]" || { echo "FALLO: la IA local no ha contestado"; exit 1; }
"$BIN" gui --no-open > "${RUNNER_TEMP:-/tmp}/gui.log" 2>&1 &
PID=$!
ok=0
for i in $(seq 1 60); do
  sleep 3
  f=$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:3001/v1/models || true)
  st=$(curl -s -H 'X-Token: prueba' http://127.0.0.1:8686/app/api/state || true)
  echo "intento $i: freellmapi=$f gui=$st"
  if echo "$st" | grep -q '"ok":true'; then ok=1; break; fi
done
code=$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8686/app/)
echo "página de la GUI: $code"; [ "$code" = 200 ] || ok=0
# Los proveedores gratuitos sin clave tienen que quedar activados solos.
for i in $(seq 1 20); do
  grep -q '"freellmapi_proveedores"' "$INFINITO_HOME/config.json" && break; sleep 2
done
grep -A12 '"freellmapi_proveedores"' "$INFINITO_HOME/config.json" || true
grep -q '"kilo"' "$INFINITO_HOME/config.json" \
  || { echo "FALLO: no se activaron los proveedores gratuitos sin clave"; ok=0; }
curl -s -m 60 -N -H 'X-Token: prueba' -X POST -d '{"text":"Hola"}' http://127.0.0.1:8686/app/api/chat | head -5 || true
kill $PID 2>/dev/null || true
sleep 2
# App de avatares: el binario «infinito-avatares-…» abre el editor (puerto 8687)
# y crea un avatar animado sin IA.
if [ -n "$AVBIN" ]; then
  "$AVBIN" --no-open > "${RUNNER_TEMP:-/tmp}/avatares.log" 2>&1 &
  APID=$!
  for i in $(seq 1 20); do sleep 1; curl -s -o /dev/null http://127.0.0.1:8687/app/ && break; done
  st=$(curl -s -H 'X-Token: prueba' http://127.0.0.1:8687/app/api/state || true)
  echo "editor de avatares: ${st:0:200}"
  echo "$st" | grep -q '"editor":true' || { echo "FALLO: $AVBIN no abrió el editor de avatares"; ok=0; }
  "$AVBIN" version | grep -q '^infinito-avatares [0-9]' || { echo "FALLO: $AVBIN version no da la versión de Infinito Avatares"; ok=0; }
  PYBIN=$(command -v python3 || command -v python)
  "$PYBIN" - "${RUNNER_TEMP:-/tmp}/cara.png" <<'PY'
import struct, sys, zlib
w = h = 64
rows = b"".join(b"\x00" + b"".join(bytes((250, 200, 150) if (x-32)**2 + (y-28)**2 < 300 else (120, 180, 230)) for x in range(w)) for y in range(h))
c = lambda t, d: struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
open(sys.argv[1], "wb").write(b"\x89PNG\r\n\x1a\n" + c(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + c(b"IDAT", zlib.compress(rows)) + c(b"IEND", b""))
PY
  r=$(curl -s -m 300 -H 'X-Token: prueba' -F mode=create -F name=Prueba -F format=gif -F "file=@${RUNNER_TEMP:-/tmp}/cara.png" http://127.0.0.1:8687/app/upload/avatar || true)
  echo "crear avatar: ${r:0:200}"
  echo "$r" | grep -q 'milestone-level-up.gif' || { echo "FALLO: el editor no creó el avatar"; ok=0; }
  kill $APID 2>/dev/null || true
  sleep 1
fi
tail -20 "${RUNNER_TEMP:-/tmp}/gui.log"
for l in "$INFINITO_DATA"/logs/*.log; do echo "--- $l"; tail -15 "$l"; done
[ $ok = 1 ] || { echo "FALLO: FreeLLMAPI o la GUI no respondieron"; exit 1; }
echo "OK: FreeLLMAPI y la GUI responden"
