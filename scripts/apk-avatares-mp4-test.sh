#!/usr/bin/env bash
# App Infinito Avatares con el paquete completo: recién instalada, sin tocar
# nada, tiene que crear los clips en MP4 con el ffmpeg incluido.
set -x
PKG=app.infinito.avatares
adb install -r -g "$1" || exit 1
adb shell am start -W -n $PKG/app.infinito.tui.GuiActivity
adb forward tcp:18687 tcp:8687
ok=0
for i in $(seq 1 20); do
  sleep 6
  PID=$(adb shell ps -A -o PID,ARGS | grep -E 'infinito avatares' | head -1 | awk '{print $1}')
  [ -n "$PID" ] || continue
  TOK=$(adb shell "run-as $PKG cat /proc/$PID/environ" | tr '\0' '\n' | grep INFINITO_GUI_TOKEN | cut -d= -f2 | tr -d '\r')
  [ -n "$TOK" ] && curl -s -m 5 -H "X-Token: $TOK" http://127.0.0.1:18687/app/api/state | grep -q '"editor":true' && break
done
FACE="$(dirname "$0")/../testdata/cara.jpg"
AV=$(curl -s -m 900 -H "X-Token: $TOK" -F mode=create -F name=Prueba -F "file=@$FACE" http://127.0.0.1:18687/app/upload/avatar)
echo "avatar: ${AV:0:800}"
echo "$AV" | grep -q '"ffmpeg":true' && echo "$AV" | grep -q 'idle[^"]*\.mp4' && ok=1
[ $ok = 1 ] || echo "FALLO: Infinito Avatares no ha hecho los clips en MP4 (Automático) con el ffmpeg incluido"
adb shell "run-as $PKG sh -c 'ls -la files/config/avatares/*/animations; tail -30 files/infinito/logs/*.log'" 2>/dev/null | tail -40
[ $ok = 1 ]
