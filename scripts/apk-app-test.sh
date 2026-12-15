#!/usr/bin/env bash
# Instala el APK (con el paquete offline), abre la GUI y comprueba que
# FreeLLMAPI arranca dentro de la app y que el chat le llega.
set -x
adb install -r -g "$1" || exit 1
RA() { adb shell "run-as app.infinito.tui sh -c 'cd /data/data/app.infinito.tui && $1'"; }
. "$(dirname "$0")/android-lib.sh"
adb shell am start -W -n app.infinito.tui/.ChooserActivity
sleep 4
tap_text "Aplicación"
adb forward tcp:18686 tcp:8686; adb forward tcp:13001 tcp:3001
ok=0
for i in $(seq 1 40); do
  sleep 15
  PID=$(adb shell ps -A -o PID,ARGS | grep -E 'infinito (gui|tui)' | head -1 | awk '{print $1}')
  TOK=$(RA "cat /proc/$PID/environ" | tr '\0' '\n' | grep INFINITO_GUI_TOKEN | cut -d= -f2 | tr -d '\r')
  ST=$(curl -s -m 10 -H "X-Token: $TOK" http://127.0.0.1:18686/app/api/state)
  echo "intento $i: $ST"
  RA "tail -2 files/infinito/logs/freellmapi.log 2>/dev/null"
  echo "$ST" | grep -q '"ok":true' && { ok=1; break; }
done
# La configuración inicial de FreeLLMAPI tiene que quedar hecha sola.
for i in $(seq 1 10); do
  AUTH=$(curl -s -m 10 http://127.0.0.1:13001/api/auth/status); echo "auth: $AUTH"
  echo "$AUTH" | grep -q '"needsSetup":false' && break; sleep 3
done
echo "$AUTH" | grep -q '"needsSetup":false' || { echo "FALLO: FreeLLMAPI sigue pidiendo la configuración inicial"; ok=0; }
curl -s -m 60 -N -H "X-Token: $TOK" -X POST -d '{"text":"Hola"}' http://127.0.0.1:18686/app/api/chat | head -5
curl -s -m 10 -H "X-Token: $TOK" http://127.0.0.1:18686/app/api/history | head -c 600; echo
# ffmpeg incluido: el generador de avatares tiene que sacar clips MP4 dentro de la app.
RA "LD_LIBRARY_PATH=files/infinito/runtime/termux/usr/lib files/infinito/runtime/termux/usr/bin/ffmpeg -hide_banner -version | head -1"
FACE="$(dirname "$0")/../testdata/cara.jpg"
AV=$(curl -s -m 600 -H "X-Token: $TOK" -F mode=create -F name=Prueba -F format=mp4 -F "file=@$FACE" http://127.0.0.1:18686/app/upload/avatar)
echo "avatar: $(echo "$AV" | head -c 800)"
echo "$AV" | grep -q '"created"' && echo "$AV" | grep -q 'idle[^"]*\.mp4' || { echo "FALLO: el generador de avatares no ha hecho los clips MP4 con el ffmpeg incluido"; ok=0; }
RA "ls -la files/config/avatares/*/animations 2>/dev/null | head -20"
# Actualizar la app: con un paquete instalado más viejo (sin ffmpeg), al
# abrirla tiene que instalar el nuevo sola, sin pulsar «Actualizar».
RA "rm -f files/infinito/runtime/termux/usr/bin/ffmpeg && echo {\\\"built\\\":\\\"viejo\\\"} > files/infinito/pack.json && cat files/infinito/pack.json"
adb shell am force-stop app.infinito.tui; sleep 2
adb shell am start -W -n app.infinito.tui/.ChooserActivity; sleep 4; tap_text "Aplicación"
up=0
for i in $(seq 1 30); do
  sleep 10
  RA "test -x files/infinito/runtime/termux/usr/bin/ffmpeg && ! grep -q viejo files/infinito/pack.json && echo LISTO" | grep -q LISTO && { up=1; break; }
done
[ $up = 1 ] && echo "actualización: el paquete nuevo (con ffmpeg) se instaló solo" || {
  echo "FALLO: al actualizar la app no se instaló el paquete nuevo con ffmpeg"; ok=0
  adb shell ps -A -o PID,ARGS | grep -iE "infinito|node" | grep -v grep
  RA "cat files/infinito/pack.json; ls -la files/infinito files/infinito/runtime/termux/usr/bin | head -30"
  PID=$(adb shell ps -A -o PID,ARGS | grep -E 'infinito (gui|tui)' | head -1 | awk '{print $1}')
  TOK=$(RA "cat /proc/$PID/environ" | tr '\0' '\n' | grep INFINITO_GUI_TOKEN | cut -d= -f2 | tr -d '\r')
  curl -s -m 10 -H "X-Token: $TOK" http://127.0.0.1:18686/app/api/state | head -c 800; echo
  adb shell uiautomator dump /sdcard/ui.xml >/dev/null; adb shell cat /sdcard/ui.xml | grep -o 'text="[^"]*"' | grep -v 'text=""' | head -20
}
adb shell uiautomator dump /sdcard/ui.xml >/dev/null; adb shell cat /sdcard/ui.xml | grep -o 'text="[^"]*"' | grep -v 'text=""' | head -40
RA "for f in files/infinito/logs/*.log; do echo \"--- \$f\"; tail -60 \$f; done"
adb logcat -d | grep -E "Infinito|libinfinito|node|avc: denied|SIGSYS|seccomp|AndroidRuntime" | tail -80
[ $ok = 1 ]
