#!/usr/bin/env bash
# IA local (1.16.0): motores para chatear y dibujar sin internet.
#   - Chat:     llama.cpp (llama-server), API de OpenAI.
#   - Imágenes: stable-diffusion.cpp (sd-server), API de OpenAI.
# Los modelos NO van en el paquete (pesan 0,5-2 GB): Infinito los descarga la
# primera vez que se piden (ia_local.go, con su SHA-256 comprobado).
# Uso: scripts/build-ia-local.sh <linux-x64|linux-arm64|win-x64|termux-arm64> <destino>
# Deja en <destino>/bin los dos servidores (destino = pack/runtime/ia-local).
# Para termux-arm64 hace falta el NDK de Android (ANDROID_NDK o
# ANDROID_NDK_LATEST_HOME) o los binarios ya compilados en IA_LOCAL_BIN
# (una carpeta con llama-server y sd-server).
set -euo pipefail
TARGET="$1"
DEST="$2"
WORK="${IA_WORK:-$(mktemp -d)}"
mkdir -p "$DEST/bin" "$WORK"

# Código fuente fijo y comprobado (los sdist de PyPI llevan el código de
# llama.cpp y stable-diffusion.cpp completo; GitHub no siempre es accesible).
LLAMA_URL="https://files.pythonhosted.org/packages/6c/50/e3eba8a25c3927659da15d80bdc3f5ce8692f4f7cda16eeabde5185e1164/llama_cpp_python-0.3.38.tar.gz"
LLAMA_SUM=0570c9736b5e2a239b651da18687238eeba7fc2369dcdfd8cbb009dc1321e23f
SD_URL="https://files.pythonhosted.org/packages/b1/06/300aba9ac36e2166fbe45b4a29039a76f725ef08796f5472caf3e8c4e08d/stable_diffusion_cpp_python-0.4.7.tar.gz"
SD_SUM=998d1957260dd5ae4e18a8acc0c14b0a8757aaa9f96515197b6d5bbf46df9282

EXE=""; [ "$TARGET" = win-x64 ] && EXE=".exe"
if [ -n "${IA_LOCAL_BIN:-}" ]; then
  cp "$IA_LOCAL_BIN/llama-server$EXE" "$IA_LOCAL_BIN/sd-server$EXE" "$DEST/bin/"
  chmod +x "$DEST/bin/"*
  exit 0
fi

sha() { if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }
fetch() { # url destino sha256
  local tries=0
  until curl -fsSL --retry 3 -o "$2" "$1"; do
    tries=$((tries + 1)); [ $tries -ge 3 ] && { echo "no se pudo descargar $1"; exit 1; }; sleep $((tries * 5))
  done
  [ "$(sha "$2")" = "$3" ] || { echo "SHA-256 distinto: $1"; exit 1; }
}

fetch "$LLAMA_URL" "$WORK/llama.tar.gz" "$LLAMA_SUM"
fetch "$SD_URL" "$WORK/sd.tar.gz" "$SD_SUM"
tar -xzf - -C "$WORK" < "$WORK/llama.tar.gz"
tar -xzf - -C "$WORK" < "$WORK/sd.tar.gz"
LLAMA_SRC="$WORK/llama_cpp_python-0.3.38/vendor/llama.cpp"
SD_SRC="$WORK/stable_diffusion_cpp_python-0.4.7/vendor/stable-diffusion.cpp"

COMMON=(-DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DGGML_OPENMP=OFF -DGGML_NATIVE=OFF)
case "$TARGET" in
  linux-x64)
    # AVX2/FMA: cualquier PC x86-64 de los últimos ~10 años.
    COMMON+=(-DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON "-DCMAKE_EXE_LINKER_FLAGS=-static-libstdc++ -static-libgcc") ;;
  linux-arm64)
    COMMON+=("-DCMAKE_EXE_LINKER_FLAGS=-static-libstdc++ -static-libgcc") ;;
  win-x64)
    COMMON+=(-DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON
             -DCMAKE_POLICY_DEFAULT_CMP0091=NEW -DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreaded) ;;
  termux-arm64)
    # armv8-a sin extensiones: funciona en cualquier móvil de 64 bits.
    NDK="${ANDROID_NDK:-${ANDROID_NDK_LATEST_HOME:-}}"
    [ -n "$NDK" ] || { echo "falta el NDK de Android (ANDROID_NDK) o IA_LOCAL_BIN"; exit 1; }
    COMMON+=("-DCMAKE_TOOLCHAIN_FILE=$NDK/build/cmake/android.toolchain.cmake" -DANDROID_ABI=arm64-v8a
             -DANDROID_PLATFORM=android-24 -DANDROID_STL=c++_static "-DCMAKE_EXE_LINKER_FLAGS=-Wl,-z,max-page-size=16384") ;;
  *) echo "destino desconocido: $TARGET"; exit 2 ;;
esac

echo "== llama.cpp (llama-server)"
cmake -S "$LLAMA_SRC" -B "$WORK/lbuild" "${COMMON[@]}" -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF \
  -DLLAMA_BUILD_TOOLS=ON -DLLAMA_BUILD_SERVER=ON -DLLAMA_BUILD_APP=OFF -DLLAMA_CURL=OFF -DLLAMA_OPENSSL=OFF \
  -DLLAMA_USE_PREBUILT_UI=OFF -DLLAMA_BUILD_UI=OFF >/dev/null
cmake --build "$WORK/lbuild" --config Release -j 4 --target llama-server

echo "== stable-diffusion.cpp (sd-server)"
cmake -S "$SD_SRC" -B "$WORK/sbuild" "${COMMON[@]}" -DSD_BUILD_SHARED_LIBS=OFF -DSD_SERVER_BUILD_FRONTEND=OFF >/dev/null
cmake --build "$WORK/sbuild" --config Release -j 4 --target sd-server

for b in llama-server sd-server; do
  BIN=$(find "$WORK/lbuild/bin" "$WORK/sbuild/bin" -name "$b$EXE" -type f 2>/dev/null | head -1)
  [ -n "$BIN" ] || { echo "no encuentro $b$EXE"; exit 1; }
  cp "$BIN" "$DEST/bin/$b$EXE"
  if [ "$TARGET" = termux-arm64 ]; then
    "$NDK"/toolchains/llvm/prebuilt/*/bin/llvm-strip "$DEST/bin/$b"
  elif [ -z "$EXE" ]; then
    strip "$DEST/bin/$b" || true
  fi
done
chmod +x "$DEST/bin/"* 2>/dev/null || true

cat > "$DEST/IA-LOCAL.txt" <<TXT
IA local de Infinito
- Chat: llama.cpp (MIT), del paquete llama-cpp-python 0.3.38.
- Imágenes: stable-diffusion.cpp (MIT), del paquete stable-diffusion-cpp-python 0.4.7.
Los modelos se descargan la primera vez que se usan (Ajustes → IA local o
«infinito ia descargar ID»): Qwen2.5 (Apache-2.0), SD-Turbo (Stability AI
Community License) y TAESD (MIT).
TXT
du -sh "$DEST"; find "$DEST" -type f | sort
