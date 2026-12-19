#!/usr/bin/env bash
# Voz local (1.16.0): motores y modelos para hablar y escuchar sin internet.
#   - Escuchar: whisper.cpp (whisper-cli) + modelo ggml-base-q5_1 (Whisper base).
#   - Hablar:   sherpa-onnx (sherpa-onnx-offline-tts) + voz Piper es_ES davefx.
# Uso: scripts/build-voz.sh <linux-x64|linux-arm64|win-x64|termux-arm64> <destino>
# Deja en <destino>: bin/, lib/ y modelos/{whisper,piper}/ (destino = pack/runtime/voz).
# Para termux-arm64 hace falta el NDK de Android (ANDROID_NDK o
# ANDROID_NDK_LATEST_HOME) o un whisper-cli ya compilado en WHISPER_CLI.
set -euo pipefail
TARGET="$1"
DEST="$2"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="${VOZ_WORK:-$(mktemp -d)}"
PY=python3; command -v python3 >/dev/null 2>&1 || PY=python
mkdir -p "$DEST/bin" "$DEST/lib" "$DEST/modelos/whisper" "$DEST/modelos/piper/espeak-ng-data/lang/roa" "$WORK"

# Versiones fijas, comprobadas con SHA-256.
SHERPA_VER=1.13.8   # 2.x ya no trae espeak-ng y no sabe leer texto con voces Piper
WHISPER_SRC_URL="https://files.pythonhosted.org/packages/source/p/pywhispercpp/pywhispercpp-1.5.1.tar.gz"
WHISPER_SRC_SUM=5df897e5dd9d9f16804fc937bd85b9f5880a0b29a55f8843585e0e03d76195e5
HF=https://huggingface.co
WMODEL_URL="$HF/ggerganov/whisper.cpp/resolve/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-base-q5_1.bin"
WMODEL_SUM=422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898
PIPER="$HF/csukuangfj/vits-piper-es_ES-davefx-medium/resolve/d5cddb304d484989611c1684db8878d4ef2fc506"
PIPER_FILES="es_ES-davefx-medium.onnx:329fc723ef304f8688df9ef819eea169a4181f60a77f53e087b19dbca07b09f8
tokens.txt:2619c1a9de1bcf928162f40c583caf39368cfd6b2340c7bcad51dc634411ec36
MODEL_CARD:
espeak-ng-data/es_dict:3fa93e251eab80838a2d6207ee58c9c847270a65fe3fae98850e0185b5a2186c
espeak-ng-data/intonations:3f8af65fd3eda9759a10f021d61361c120871f463515229c925995c7f90918cc
espeak-ng-data/phondata:4e0288957874029a8c3c9f41a8f517ad4bf18127046decbdd4b9d1d6807ce3a3
espeak-ng-data/phonindex:3ca7b8fa3b42624e4b0f152707e7a39245fce569aa99ea47c055d9e622fcf0c4
espeak-ng-data/phontab:886f3fa402cb0ba73d483aa8ad000af47a6b7cc06293c75a97913fba68a530f6
espeak-ng-data/lang/roa/es:966aa015ea5646d79f0ca4807cf5da7339aabd3782b55cfa5eb0d8c3fc8fc588"

sha() { if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }
fetch() { # url destino [sha256]
  local tries=0
  until curl -fsSL --retry 3 -o "$2" "$1"; do
    tries=$((tries + 1)); [ $tries -ge 3 ] && { echo "no se pudo descargar $1"; exit 1; }; sleep $((tries * 5))
  done
  if [ -n "${3:-}" ] && [ "$(sha "$2")" != "$3" ]; then echo "SHA-256 distinto: $1"; exit 1; fi
}

if [ "${VOZ_SOLO_WHISPER:-0}" = 1 ]; then SKIP_MODELS=1; else SKIP_MODELS=0; fi
if [ $SKIP_MODELS = 0 ]; then
echo "== Modelo de Whisper (escuchar)"
fetch "$WMODEL_URL" "$DEST/modelos/whisper/ggml-base-q5_1.bin" "$WMODEL_SUM"

echo "== Voz Piper es_ES davefx (hablar)"
while IFS=: read -r f sum; do
  [ -n "$f" ] && fetch "$PIPER/$f" "$DEST/modelos/piper/$f" "$sum"
done <<< "$PIPER_FILES"

echo "== sherpa-onnx $SHERPA_VER"
case "$TARGET" in
  linux-x64) PLAT=manylinux2014_x86_64 ;;
  linux-arm64) PLAT=manylinux2014_aarch64 ;;
  win-x64) PLAT=win_amd64 ;;
  termux-arm64) PLAT=android_24_arm64_v8a ;;
  *) echo "destino desconocido: $TARGET"; exit 2 ;;
esac
for pkg in sherpa_onnx_bin sherpa_onnx_core; do
  name="${pkg}-${SHERPA_VER}-py3-none-${PLAT}.whl"
  url_sum=$(curl -fsSL "https://pypi.org/pypi/${pkg//_/-}/$SHERPA_VER/json" | $PY -c "
import json,sys
for u in json.load(sys.stdin)['urls']:
    if u['filename']=='$name': print(u['url'], u['digests']['sha256'])")
  [ -n "$url_sum" ] || { echo "no encuentro $name en PyPI"; exit 1; }
  fetch "${url_sum% *}" "$WORK/$name" "${url_sum#* }"
  mkdir -p "$WORK/whl"
  $PY -c "import zipfile,sys; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])" "$WORK/$name" "$WORK/whl"
done
if [ "$TARGET" = win-x64 ]; then
  # Windows: el .exe busca las DLL a su lado (CRT estático, no pide nada más).
  cp "$WORK/whl/sherpa_onnx_bin-$SHERPA_VER.data/data/Scripts/sherpa-onnx-offline-tts.exe" "$DEST/bin/"
  cp "$WORK/whl/sherpa_onnx/lib/onnxruntime.dll" "$DEST/bin/"
else
  cp "$WORK/whl/sherpa_onnx_bin-$SHERPA_VER.data/data/bin/sherpa-onnx-offline-tts" "$DEST/bin/"
  cp "$WORK/whl/sherpa_onnx/lib/libonnxruntime.so" "$DEST/lib/"
  chmod +x "$DEST/bin/sherpa-onnx-offline-tts"
fi

fi # SKIP_MODELS

echo "== whisper.cpp (whisper-cli)"
EXE=""; [ "$TARGET" = win-x64 ] && EXE=".exe"
if [ -n "${WHISPER_CLI:-}" ]; then
  cp "$WHISPER_CLI" "$DEST/bin/whisper-cli$EXE"
else
  fetch "$WHISPER_SRC_URL" "$WORK/whisper-src.tar.gz" "$WHISPER_SRC_SUM"
  tar -xzf - -C "$WORK" < "$WORK/whisper-src.tar.gz"
  SRC="$WORK/pywhispercpp-1.5.1/whisper.cpp"
  FLAGS=(-DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF
         -DWHISPER_SDL2=OFF -DGGML_OPENMP=OFF -DGGML_NATIVE=OFF)
  case "$TARGET" in
    linux-x64)
      # AVX2/FMA: cualquier PC x86-64 de los últimos ~10 años.
      FLAGS+=(-DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON "-DCMAKE_EXE_LINKER_FLAGS=-static-libstdc++ -static-libgcc") ;;
    linux-arm64)
      FLAGS+=("-DCMAKE_EXE_LINKER_FLAGS=-static-libstdc++ -static-libgcc") ;;
    win-x64)
      FLAGS+=(-DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON
              -DCMAKE_POLICY_DEFAULT_CMP0091=NEW -DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreaded) ;;
    termux-arm64)
      NDK="${ANDROID_NDK:-${ANDROID_NDK_LATEST_HOME:-}}"
      [ -n "$NDK" ] || { echo "falta el NDK de Android (ANDROID_NDK) o WHISPER_CLI"; exit 1; }
      FLAGS+=("-DCMAKE_TOOLCHAIN_FILE=$NDK/build/cmake/android.toolchain.cmake" -DANDROID_ABI=arm64-v8a
              -DANDROID_PLATFORM=android-24 -DANDROID_STL=c++_static "-DCMAKE_EXE_LINKER_FLAGS=-Wl,-z,max-page-size=16384") ;;
  esac
  cmake -S "$SRC" -B "$WORK/wbuild" "${FLAGS[@]}" >/dev/null
  cmake --build "$WORK/wbuild" --config Release -j 4 --target whisper-cli
  BIN=$(find "$WORK/wbuild/bin" -name "whisper-cli$EXE" | head -1)
  cp "$BIN" "$DEST/bin/whisper-cli$EXE"
  if [ "$TARGET" = termux-arm64 ]; then
    "$NDK"/toolchains/llvm/prebuilt/*/bin/llvm-strip "$DEST/bin/whisper-cli"
  elif [ -z "$EXE" ]; then
    strip "$DEST/bin/whisper-cli" || true
  fi
fi
chmod +x "$DEST/bin/"* 2>/dev/null || true

cat > "$DEST/VOZ.txt" <<TXT
Voz local de Infinito
- Escuchar: whisper.cpp (MIT) con el modelo Whisper base q5_1 (MIT, OpenAI).
- Hablar: sherpa-onnx $SHERPA_VER (Apache-2.0) + ONNX Runtime (MIT) con la voz
  Piper es_ES davefx medium (datos CC0) y datos de espeak-ng (GPL-3.0).
TXT
du -sh "$DEST"; find "$DEST" -type f | sort
