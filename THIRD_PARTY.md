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


- github.com/muesli/cancelreader (MIT): copia parcheada en third_party/cancelreader para usar epoll_pwait en Android.

Bibliotecas de Go añadidas en la 1.6.0 (compiladas dentro del binario):

- github.com/andybalholm/cascadia (BSD-2-Clause): selectores CSS para scrape_page.
- github.com/coder/websocket (ISC): conexión con el navegador (DevTools).
- github.com/emersion/go-imap, go-message, go-sasl, go-textwrapper (MIT): leer correo por IMAP.
- github.com/go-pdf/fpdf (MIT): crear PDF.
- github.com/ledongthuc/pdf (BSD-3-Clause): leer el texto de los PDF.
- golang.org/x/net (BSD-3-Clause): analizar HTML.
