#!/usr/bin/env bash
# Prueba el APK de avatares en el emulador: abre el editor (WebView con el
# servidor local en el puerto 8687), crea un avatar animado desde una imagen
# sin IA, lo exporta en formato Muse y comprueba que convive con la app
# principal (8686).
set -x
APK="$1"
PKG=app.infinito.avatares
mkdir -p shots
adb install -r -g "$APK"
adb logcat -c

. "$(dirname "$0")/android-lib.sh"

ok=1
adb shell am start -W -n $PKG/app.infinito.tui.GuiActivity
sleep 20
adb exec-out screencap -p > shots/av-1-editor.png
adb shell ps -A -o PID,NAME,ARGS | grep -i "infinito avatares" | tee shots/av-procesos.txt
grep -q "infinito avatares" shots/av-procesos.txt || { echo "FALLO: no arrancó el editor de avatares"; ok=0; }
adb forward tcp:18687 tcp:8687
code=$(curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:18687/app/)
echo "Editor /app/: $code"; [ "$code" = 200 ] || ok=0
PID=$(adb shell ps -A -o PID,ARGS | grep -E 'infinito avatares' | head -1 | awk '{print $1}')
TOK=$(adb shell "run-as $PKG cat /proc/$PID/environ" | tr '\0' '\n' | grep INFINITO_GUI_TOKEN | cut -d= -f2 | tr -d '\r')
ST=$(curl -s -m 5 -H "X-Token: $TOK" http://127.0.0.1:18687/app/api/state)
echo "estado: $ST" | tee shots/av-estado.txt
echo "$ST" | grep -q '"editor":true' || { echo "FALLO: no está en modo editor"; ok=0; }
AVV=$(sed -n 's/^var avatarVersion = "\(.*\)"/\1/p' avatar.go)
echo "$ST" | grep -q "\"version\":\"$AVV\"" || { echo "FALLO: el editor no dice la versión $AVV de Infinito Avatares"; ok=0; }
adb shell dumpsys package app.infinito.avatares | grep -q "versionName=$AVV" || { echo "FALLO: el APK de avatares no tiene versionName=$AVV"; ok=0; }

# Imagen de prueba (PNG hecho sin dependencias).
python3 - shots/cara.png <<'PY'
import struct, sys, zlib
w = h = 96
rows = b""
for y in range(h):
    row = b"\x00"
    for x in range(w):
        dx, dy = x - 48, y - 40
        row += bytes((250, 200, 150) if dx*dx + dy*dy < 600 else (120, 180, 230))
    rows += row
def chunk(t, d):
    return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b"")
open(sys.argv[1], "wb").write(png)
PY
R=$(curl -s -m 300 -H "X-Token: $TOK" -F mode=create -F name=Prueba -F file=@shots/cara.png http://127.0.0.1:18687/app/upload/avatar)
echo "crear: ${R:0:600}" | tee shots/av-crear.txt
echo "$R" | grep -q '"milestone_level_up":"animations/milestone-level-up' || { echo "FALLO: no se creó el avatar animado"; ok=0; }
R=$(curl -s -m 60 -H "X-Token: $TOK" -H 'Content-Type: application/json' -d '{"what":"export","id":"prueba"}' http://127.0.0.1:18687/app/api/avatar)
echo "exportar: ${R:0:300}"
echo "$R" | grep -q '"exported":"avatar-prueba' || { echo "FALLO: no se exportó"; ok=0; }
R=$(curl -s -m 120 -H "X-Token: $TOK" -H 'Content-Type: application/json' -d '{"what":"reanimate","id":"prueba","kind":"working"}' http://127.0.0.1:18687/app/api/avatar)
echo "$R" | grep -q '"working":"animations/working' || { echo "FALLO: no se rehízo el estado"; ok=0; }
sleep 2
adb exec-out screencap -p > shots/av-2-creado.png
texts | tee shots/av-ui.txt

# La app principal sigue funcionando a la vez (si la prueba anterior la abrió).
code=$(curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:18686/app/)
echo "App principal a la vez: $code"

adb logcat -d | grep -E "chromium.*CONSOLE|Uncaught" | tee shots/av-consola.txt
grep "CONSOLE" shots/av-consola.txt | grep -q "Uncaught" && { echo "FALLO: error de JavaScript en el editor"; ok=0; }
adb logcat -d > shots/av-logcat.txt || true
grep -E "app.infinito|Infinito|AndroidRuntime|FATAL" shots/av-logcat.txt | tail -60
[ $ok = 1 ]
