# Software de terceros incluido en la versión completa

Los binarios completos (los que no acaban en `-ligero`) llevan dentro, sin
modificar, estos programas con sus propias licencias:

| Programa | Licencia | Origen |
| --- | --- | --- |
| Node.js | MIT y otras (ver `runtime/node/LICENSE` tras instalar) | https://nodejs.org |
| Node.js, Python y git de Termux y sus bibliotecas (solo Android) | varias, ver `runtime/termux/PACKAGES.txt` | https://packages.termux.dev |
| ffmpeg de Termux y sus bibliotecas (libx264, libx265, libvpx…; solo Android), para los clips MP4 de los avatares | GPL 2.0 o posterior (compilado con x264/x265) y las de cada biblioteca, ver `runtime/termux/PACKAGES.txt`; código fuente en https://ffmpeg.org y https://github.com/termux/termux-packages | https://packages.termux.dev |
| Termux terminal-view y terminal-emulator (solo el APK) | Apache 2.0 | https://github.com/termux/termux-app |
| FreeLLMAPI y sus dependencias npm | MIT (FreeLLMAPI) | https://github.com/tashfeenahmed/freellmapi |
| whisper.cpp (whisper-cli) y el modelo Whisper base q5_1, para la voz local | MIT (whisper.cpp y los pesos de Whisper de OpenAI) | https://github.com/ggml-org/whisper.cpp |
| sherpa-onnx 1.13.8 (sherpa-onnx-offline-tts) y ONNX Runtime | Apache 2.0 (sherpa-onnx), MIT (ONNX Runtime) | https://github.com/k2-fsa/sherpa-onnx |
| llama.cpp (llama-server), para el chat con IA local | MIT | https://github.com/ggml-org/llama.cpp |
| stable-diffusion.cpp (sd-server), para las imágenes con IA local | MIT | https://github.com/leejet/stable-diffusion.cpp |
| Modelos que se descargan al usarlos: Qwen2.5 0.5B y 1.5B Instruct (GGUF), SD-Turbo (GGUF) y TAESD | Apache 2.0 (Qwen2.5), Stability AI Community License (SD-Turbo), MIT (TAESD) | https://huggingface.co/Qwen · https://huggingface.co/stabilityai/sd-turbo · https://huggingface.co/madebyollin/taesd |
| Voz Piper es_ES davefx (medium) | datos CC0; modelo de https://huggingface.co/csukuangfj/vits-piper-es_ES-davefx-medium | https://github.com/rhasspy/piper |
| Datos de espeak-ng para el español (fonemas de la voz Piper) | GPL 3.0 o posterior; código fuente en https://github.com/espeak-ng/espeak-ng | https://github.com/espeak-ng/espeak-ng |


- github.com/muesli/cancelreader (MIT): copia parcheada en third_party/cancelreader para usar epoll_pwait en Android.

Bibliotecas de Go añadidas en la 1.6.0 (compiladas dentro del binario):

- github.com/andybalholm/cascadia (BSD-2-Clause): selectores CSS para scrape_page.
- github.com/coder/websocket (ISC): conexión con el navegador (DevTools).
- github.com/emersion/go-imap, go-message, go-sasl, go-textwrapper (MIT): leer correo por IMAP.
- github.com/go-pdf/fpdf (MIT): crear PDF.
- github.com/ledongthuc/pdf (BSD-3-Clause): leer el texto de los PDF.
- golang.org/x/net (BSD-3-Clause): analizar HTML.
