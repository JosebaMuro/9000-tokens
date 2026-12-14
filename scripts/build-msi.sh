#!/usr/bin/env bash
# Construye el instalador MSI de Windows a partir del .exe completo.
# Uso: scripts/build-msi.sh <infinito-win-x64.exe> <salida.msi>
# Necesita WiX Toolset 5 (dotnet tool install --global wix --version 5.0.2)
# con la extensión WixToolset.UI.wixext/5.0.2. La 5 no pide la cuota OSMF
# de la 6 en adelante.
set -euo pipefail
EXE="$1"; OUT="$2"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="${VERSION:-dev}"
TMP="${RUNNER_TEMP:-/tmp}/msi"
mkdir -p "$TMP" "$(dirname "$OUT")"
if command -v cygpath >/dev/null 2>&1; then
  ROOT="$(cygpath -m "$ROOT")"; TMP="$(cygpath -m "$TMP")"
  EXE="$(cygpath -m "$EXE")"; OUT="$(cygpath -m "$OUT")"
fi

# Windows Installer solo entiende versiones numéricas x.y.z (z < 65536) y no
# mira un cuarto número, así que la letra de los arreglos va en el tercero:
# v1.4.0 -> 1.4.0, v1.4.0.a -> 1.4.1, v1.4.0.e -> 1.4.5, v1.4.1 -> 1.4.100.
msi_version() {
  local v="${1#v}" maj min pat letra n=0
  if [[ "$v" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)(\.([a-z]))?$ ]]; then
    maj=${BASH_REMATCH[1]}; min=${BASH_REMATCH[2]}; pat=${BASH_REMATCH[3]}; letra=${BASH_REMATCH[5]}
    [ -n "$letra" ] && n=$(( $(printf '%d' "'$letra") - 96 ))
    echo "$maj.$min.$(( pat * 100 + n ))"
  else
    echo "0.0.1"
  fi
}
MSIVER=$(msi_version "$VERSION")
echo "== MSI $VERSION (versión de Windows Installer $MSIVER)"

# Licencia (MIT) en RTF para el asistente.
{
  printf '{\\rtf1\\ansi\\ansicpg1252\\deff0{\\fonttbl{\\f0 Segoe UI;}}\\fs18\n'
  sed -e 's/\\/\\\\/g' -e 's/{/\\{/g' -e 's/}/\\}/g' -e 's/$/\\par/' "$ROOT/LICENSE"
  printf '}\n'
} > "$TMP/License.rtf"

wix build "$ROOT/installer/infinito.wxs" -arch x64 \
  -ext WixToolset.UI.wixext -culture es-ES \
  -d "Version=$MSIVER" -d "Exe=$EXE" -d "Icon=$ROOT/installer/infinito.ico" -d "IconAv=$ROOT/installer/avatares.ico" -d "License=$TMP/License.rtf" \
  -out "$OUT"
rm -f "${OUT%.msi}.wixpdb"
ls -la "$OUT"
