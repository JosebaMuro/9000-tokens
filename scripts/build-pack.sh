#!/usr/bin/env bash
# Construye el binario completo (con paquete offline) para un destino.
# Uso: scripts/build-pack.sh <linux-x64|linux-arm64|win-x64|termux-arm64> [salida]
set -euo pipefail
TARGET="$1"
OUT="$(mkdir -p "${2:-dist}" && cd "${2:-dist}" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="${WORK:-$ROOT/work-$TARGET}"
# En Windows (Git Bash) usamos rutas C:/... que entienden tanto bash como node.
if command -v cygpath >/dev/null 2>&1; then
  WORK="$(cygpath -m "$WORK")"; ROOT="$(cygpath -m "$ROOT")"; OUT="$(cygpath -m "$OUT")"
fi
PACK="$WORK/pack"
NODE_MAJOR="${NODE_MAJOR:-22}"
VERSION="${VERSION:-dev}"
PY=python3; command -v python3 >/dev/null 2>&1 || PY=python
rm -rf "$WORK"; mkdir -p "$PACK/runtime" "$PACK/apps"

echo "== Node.js $NODE_MAJOR para $TARGET"
NODE_VER=$(curl -fsSL https://nodejs.org/dist/index.json | $PY -c "import json,sys; print([r['version'] for r in json.load(sys.stdin) if r['version'].startswith('v$NODE_MAJOR.')][0])")
case "$TARGET" in
  linux-x64|linux-arm64)
    a="${TARGET#linux-}"
    curl -fsSL "https://nodejs.org/dist/$NODE_VER/node-$NODE_VER-linux-$a.tar.xz" | tar -xJ -C "$PACK/runtime"
    mv "$PACK/runtime/node-$NODE_VER-linux-$a" "$PACK/runtime/node"
    rm -rf "$PACK/runtime/node/include" "$PACK/runtime/node/share"
    GOOS=linux; GOARCH="${a/x64/amd64}"; EXE="" ;;
  win-x64)
    curl -fsSLo "$WORK/node.zip" "https://nodejs.org/dist/$NODE_VER/node-$NODE_VER-win-x64.zip"
    # La imagen de Windows de GitHub ya no trae unzip: 7z o PowerShell.
    if command -v unzip >/dev/null; then
      (cd "$PACK/runtime" && unzip -q "$WORK/node.zip")
    elif command -v 7z >/dev/null; then
      (cd "$PACK/runtime" && 7z x -y -bd "$WORK/node.zip" >/dev/null)
    else
      powershell.exe -NoProfile -Command "Expand-Archive -Force -Path '$(cygpath -w "$WORK/node.zip")' -DestinationPath '$(cygpath -w "$PACK/runtime")'"
    fi
    mv "$PACK/runtime/node-$NODE_VER-win-x64" "$PACK/runtime/node"
    GOOS=windows; GOARCH=amd64; EXE=".exe" ;;
  termux-arm64)
    # Node, Python, git y ffmpeg (clips MP4 del generador de avatares) para la
    # app de Android; en Termux se usan los de pkg si los hay.
    $PY "$ROOT/scripts/termux_fetch.py" "$PACK/runtime/termux" nodejs-lts ca-certificates python git ffmpeg
    bash "$ROOT/scripts/prune-termux.sh" "$PACK/runtime/termux/usr"
    NODE_VER="termux-$(grep '^nodejs-lts ' "$PACK/runtime/termux/PACKAGES.txt" | cut -d' ' -f2)"
    # GOOS=android (no linux): Go evita así las llamadas al sistema que el
    # seccomp de Android 11 o anterior castiga con SIGSYS (pidfd, faccessat2…).
    # Con GOOS=linux la app se cerraba con "SIGSYS: bad system call".
    GOOS=android; GOARCH=arm64; EXE="" ;;
  *) echo "destino desconocido: $TARGET"; exit 2 ;;
esac


# Entornos listos para la IA (1.10.0): Python y, en Windows, git (MinGit).
# Linux usa el git del sistema o el integrado (infinito git).
PY_VER=""; GIT_VER=""
pbs_triple=""
case "$TARGET" in
  linux-x64) pbs_triple=x86_64-unknown-linux-gnu ;;
  linux-arm64) pbs_triple=aarch64-unknown-linux-gnu ;;
  win-x64) pbs_triple=x86_64-pc-windows-msvc ;;
esac
if [ -n "$pbs_triple" ]; then
  echo "== Python ($pbs_triple)"
  PBS=$(curl -fsSL https://raw.githubusercontent.com/astral-sh/python-build-standalone/latest-release/latest-release.json | $PY -c "import json,sys; print(json.load(sys.stdin)['asset_url_prefix'])")
  PY_FILE=$(curl -fsSL "$PBS/SHA256SUMS" | grep -E " cpython-3\.12\.[0-9]+\+[0-9]+-$pbs_triple-install_only_stripped\.tar\.gz$" | head -1)
  PY_SUM="${PY_FILE%% *}"; PY_FILE="${PY_FILE##* }"
  [ -n "$PY_FILE" ] || { echo "no encuentro Python para $pbs_triple"; exit 1; }
  curl -fsSLo "$WORK/python.tar.gz" "$PBS/$PY_FILE"
  echo "$PY_SUM  $WORK/python.tar.gz" | sha256sum -c -
  # Por tubería: el tar de Git para Windows toma «D:/…» como host remoto.
  tar -xzf - -C "$PACK/runtime" < "$WORK/python.tar.gz"
  PY_VER=$(echo "$PY_FILE" | sed -E 's/^cpython-([0-9.]+)\+.*/\1/')
  ( cd "$PACK/runtime/python"
    rm -rf include share lib/tcl* lib/tk* lib/itcl* lib/thread* tcl
    for d in lib/python3.* Lib; do [ -d "$d" ] && rm -rf "$d/test" "$d/idlelib" "$d/tkinter" "$d/turtledemo" "$d"/config-3.*; done
    rm -f lib/python3.*/lib-dynload/_tkinter* DLLs/_tkinter* DLLs/tcl* DLLs/tk* lib/libtcl* lib/libtk* ) || true
fi
if [ "$TARGET" = win-x64 ]; then
  echo "== MinGit"
  MG_URL=$(curl -fsSL ${GH_TOKEN:+-H "Authorization: Bearer $GH_TOKEN"} https://api.github.com/repos/git-for-windows/git/releases/latest \
    | $PY -c "import json,sys,re; d=json.load(sys.stdin); print([a['browser_download_url'] for a in d['assets'] if re.match(r'^MinGit-[0-9.]+-64-bit\.zip$', a['name'])][0])")
  curl -fsSLo "$WORK/mingit.zip" "$MG_URL"
  mkdir -p "$PACK/runtime/git"
  if command -v unzip >/dev/null; then
    (cd "$PACK/runtime/git" && unzip -q "$WORK/mingit.zip")
  elif command -v 7z >/dev/null; then
    (cd "$PACK/runtime/git" && 7z x -y -bd "$WORK/mingit.zip" >/dev/null)
  else
    powershell.exe -NoProfile -Command "Expand-Archive -Force -Path '$(cygpath -w "$WORK/mingit.zip")' -DestinationPath '$(cygpath -w "$PACK/runtime/git")'"
  fi
  GIT_VER=$(basename "$MG_URL" | sed -E 's/^MinGit-([0-9.]+)-64-bit\.zip$/\1/')
fi
if [ "$TARGET" = termux-arm64 ]; then
  PY_VER="termux-$(grep '^python ' "$PACK/runtime/termux/PACKAGES.txt" | cut -d' ' -f2)"
  GIT_VER="termux-$(grep '^git ' "$PACK/runtime/termux/PACKAGES.txt" | cut -d' ' -f2)"
fi

# Voz local (1.16.0): Whisper para escuchar y Piper para hablar, sin internet.
VOZ_VER=""
if [ "${VOZ:-1}" != 0 ]; then
  echo "== Voz local"
  VOZ_WORK="$WORK/voz-build" bash "$ROOT/scripts/build-voz.sh" "$TARGET" "$PACK/runtime/voz"
  rm -rf "$WORK/voz-build"
  VOZ_VER="whisper-base-q5_1+piper-es_ES-davefx"
fi

# IA local (1.16.0): llama-server y sd-server; los modelos se descargan al usarlos.
IA_VER=""
if [ "${IA_LOCAL:-1}" != 0 ]; then
  echo "== IA local"
  IA_WORK="$WORK/ia-build" bash "$ROOT/scripts/build-ia-local.sh" "$TARGET" "$PACK/runtime/ia-local"
  rm -rf "$WORK/ia-build"
  IA_VER="llama.cpp(llama-cpp-python-0.3.38)+stable-diffusion.cpp(0.4.7)"
fi

echo "== FreeLLMAPI"
git clone --depth 1 ${FREELLMAPI_REF:+--branch "$FREELLMAPI_REF"} https://github.com/tashfeenahmed/freellmapi "$WORK/freellmapi"
( cd "$WORK/freellmapi"
  npm ci --no-audit --no-fund --loglevel=error
  npm run build
  # Solo las dependencias que usa el servidor (el panel web ya está compilado).
  rm -rf node_modules client/node_modules server/node_modules shared/node_modules cli/node_modules
  FLFLAGS=(--omit=dev --no-audit --no-fund --loglevel=error)
  if [ "$TARGET" = termux-arm64 ]; then FLFLAGS+=(--os=android --cpu=arm64 --ignore-scripts); fi
  npm ci "${FLFLAGS[@]}" -w server -w shared
  node "$ROOT/scripts/deref.cjs" "$PWD"
  # 1.16.0: fuera las herramientas de desarrollo que npm deja por los
  # workspaces (typescript, vite, esbuild…), fuentes, tipos y mapas (~180 MB).
  node "$ROOT/scripts/prune-deps.cjs" "$PWD" server shared
  if [ "$TARGET" = termux-arm64 ]; then rm -rf node_modules/better-sqlite3 node_modules/@img node_modules/sharp; fi
  rm -rf .git docs repo-assets desktop client/src client/node_modules examples cli/src node_modules/@freellmapi/server/node_modules )
FL_VER=$(node -p "require('$WORK/freellmapi/server/package.json').version")
mv "$WORK/freellmapi" "$PACK/apps/freellmapi"

cat > "$PACK/pack.json" <<JSON
{"target":"$TARGET","built":"$(date -u +%Y-%m-%dT%H:%M:%SZ)","versions":{"infinito":"$VERSION","node":"$NODE_VER","freellmapi":"$FL_VER","python":"$PY_VER","git":"$GIT_VER","voz":"$VOZ_VER","ia_local":"$IA_VER"}}
JSON
cat "$PACK/pack.json"

echo "== Binarios"
cd "$ROOT"
go build -trimpath -o "$WORK/host-infinito$( [ "$(go env GOOS)" = windows ] && echo .exe)" .
CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$WORK/infinito$EXE" .
NAME="infinito-$TARGET"
[ "$TARGET" = termux-arm64 ] && NAME="infinito-android-termux-arm64"
cp "$WORK/infinito$EXE" "$OUT/$NAME-ligero$EXE"
"$WORK/host-infinito"* pack "$PACK" "$WORK/infinito$EXE" "$OUT/$NAME$EXE"
# App de avatares: el mismo binario con otro nombre abre el editor de avatares.
AV="${NAME/infinito-/infinito-avatares-}"
cp "$OUT/$NAME$EXE" "$OUT/$AV$EXE"
cp "$OUT/$NAME-ligero$EXE" "$OUT/$AV-ligero$EXE"
ls -la "$OUT"
