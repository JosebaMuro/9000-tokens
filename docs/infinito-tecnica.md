# Infinito · Documentación técnica

Versión 1.10.0. Repositorio: `JosebaMuro/9000-tokens`.

## 1. Arquitectura

- **Un solo binario Go** (`module infinito`, estático, `CGO_ENABLED=0`) por
  plataforma. Contiene la TUI (Bubble Tea + bubblezone para ratón/táctil), la
  GUI (página `gui/index.html` incrustada con `go:embed` y servida en
  `127.0.0.1`) y todo el motor (`Core`).
- **FreeLLMAPI** (Node.js) es el único motor de IA. `AppManager` (`apps.go`)
  lo instala, arranca en el puerto 3001 y lee su clave. El chat usa su API
  compatible con OpenAI (`/v1/chat/completions`, `/v1/images/generations`,
  `/v1/videos/generations`, `/v1/audio/speech`, `/v1/search`).
- **Versión completa** = binario + paquete `tar.zst` pegado al final
  (marca `INFPACK1` + desplazamiento) con Node.js y FreeLLMAPI. `infinito
  install` lo descomprime en `~/.infinito` (`%LOCALAPPDATA%\infinito`).
  Lo genera `scripts/build-pack.sh <target> dist`. Desde la 1.10.0 el
  paquete trae además **Python 3.12** (python-build-standalone en Linux y
  Windows, comprobado con su `SHA256SUMS`; los paquetes `python` y `git` de
  Termux en Android) y **MinGit** en Windows, en `runtime/python` y
  `runtime/git`. `pack.json` anota sus versiones.

## 2. Código (archivos principales)

| Archivo | Qué hace |
| --- | --- |
| `main.go` | Subcomandos: `gui`, `tui`, `avatares`, `serve`, `install`, `tareas`, `tarea`, `pack`, `config`, `version`. Si el ejecutable se llama `*avatares*`, abre el editor de avatares |
| `config.go` | `config.json` (`INFINITO_HOME`); puertos, modelo, agente, avatares |
| `core.go` | Chat, multimedia, archivos, estado (`Status`) |
| `agent.go`, `tools_*.go`, `auto_agent.go` | Herramientas del agente (ordenador propio) con permisos |
| `projects.go` | Proyectos y carpetas `InfinitoPC/<id>` |
| `knowledge.go`, `custom_tools.go` | Base de conocimiento RAG (BM25) y herramientas creadas por la IA |
| `scheduler.go`, `notify.go`, `email.go`, `browser.go`, `secrets.go`, `documents.go` | Automatización (1.6.0) |
| `gui.go` + `gui/index.html` | Servidor de la GUI y la página (Material 3) |
| `tui*.go` | Interfaz de terminal |
| `avatar*.go`, `tui_avatar.go` | Avatares animados (ver `avatares-tecnica.md`) |
| `sandbox.go`, `wsb.go` | Aislamiento de los comandos (1.10.0): bubblewrap, contenedor podman/docker, proot-distro, Windows Sandbox (puente `broker.ps1` por carpeta compartida) |
| `runtimes.go`, `gitlite.go` | Entornos incluidos en el PATH de la IA y `infinito git` (go-git) con lanzador en `<datos>/shims` |
| `processes.go` | Procesos en segundo plano: espera de texto, entrada, registro en `.infinito/procesos/` |
| `screen.go` | Herramienta `screenshot` (navegador por CDP o escritorio) + visión |
| `history.go` | Historial por proyecto `.infinito/historial.jsonl`, `project_history`, `memory` |
| `snapshots.go` | Instantáneas por contenido en `.infinito/instantaneas` y deshacer |
| `visor.go` | Visor de archivos del chat (sección 12) |
| `gui_computer.go`, `tui_computer.go` | Tarjeta «Ordenador de la IA» y órdenes de la TUI |
| `voice_local.go`, `cli_voice.go`, `tui_voice.go` | Voz local (1.15.0): Whisper (whisper.cpp) y Piper (sherpa-onnx), grabar y reproducir por sistema, `infinito voz`, órdenes de la TUI |

## 3. GUI: API local

Servida en `http://127.0.0.1:<gui_port>/app/` (8686 por defecto). Todas las
llamadas llevan la cabecera `X-Token` (o `?t=`) con la clave de la sesión
(`INFINITO_GUI_TOKEN` o aleatoria) y solo aceptan `Host` local.

- `GET /app/api/state|history|files|models|settings|projects|tools|tasks|avatars|computer`
- `POST /app/api/computer` con `what`: `sandbox` (`mode` ""/si/no, `kind`,
  `ask`, `network`), `prepare`, `stop_proc`, `undo`, `restore`, `snapshot`,
  `snapshots_on`, `memory`, `clear_history`.
- `POST /app/api/chat` (respuesta NDJSON: `delta`, `tool`, `route`, `error`),
  `media`, `stop`, `approve`, `save`, `code`, `export`, `project`, `avatar`…
- `POST /app/api/voz` (`what`: `info` o `set` con `motor` local/freellmapi e
  `idioma`) y `POST /app/voz/escuchar` (audio en el cuerpo, WAV de 16 kHz
  desde la GUI) → `{text, via}`; `POST /app/api/speak` devuelve WAV (voz
  local) o MP3 (FreeLLMAPI).
- `/app/files/<nombre>` (archivos), `/app/ws/<ruta>` (carpeta del proyecto,
  con CSP `sandbox`), `/app/avatars/<id>/<archivo>`, `POST /app/upload/avatar`.

## 4. Android

Proyecto Gradle en `android/` con dos **sabores de producto**:

| Sabor | applicationId | App | Lanza |
| --- | --- | --- | --- |
| `chat` | `app.infinito.tui` | Infinito | `ChooserActivity` → `GuiActivity` (WebView) o `MainActivity` (terminal de Termux) |
| `avatares` | `app.infinito.avatares` | Infinito Avatares | `GuiActivity` con `infinito avatares` |

- El binario de Termux va como `lib/arm64-v8a/libinfinito.so` (sin *strip*:
  `jniLibs.keepDebugSymbols`, para no perder el paquete pegado). `InfinitoService`
  lo ejecuta en una `TerminalSession` y mantiene un *wake lock*.
- `targetSdk 28` para poder ejecutar Node.js desde la carpeta de la app (como
  Termux); por eso no puede ir a Google Play.
- `libtermux.so` se compila en el proyecto, alineada a 16 KB
  (`scripts/check-16k.py`).
- Permiso para ejecutar en segundo plano (1.10.0): `Background.kt` pide la
  excepción de optimización de batería
  (`REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`); la GUI lo muestra en Ajustes.
- Puente JS `window.Android`: `switchMode`, `setStartMode`, `backgroundAllowed`,
  `requestBackground`, `saveFile`
  (a `Descargas/Infinito` con MediaStore). Selector de archivos del WebView en
  `onShowFileChooser`.

## 5. Compilar

```bash
go build -o infinito .                         # versión ligera
scripts/build-pack.sh linux-x64 dist           # completa + infinito-avatares-*
gradle -p android assembleRelease              # los dos APK (necesita el .so en jniLibs)
scripts/build-msi.sh dist/infinito-win-x64.exe dist/infinito-win-x64.msi   # WiX 5.0.2
```

## 6. Integración continua y releases

- `release.yml` (`workflow_dispatch` con `tag` o etiqueta `v*`): compila los
  paquetes en Linux x64/ARM64, Termux ARM64 y Windows; prueba cada binario
  completo (`scripts/smoke-test.sh`: instala, arranca FreeLLMAPI, GUI, chat y
  el editor de avatares); construye y prueba el MSI; compila los dos APK,
  comprueba 16 KB y el paquete, los prueba en un emulador
  (`scripts/apk-test.sh`, `scripts/apk-avatares-test.sh`) y publica todo con
  `SHA256SUMS.txt` y la documentación de `docs/`.
- `apk-test.yml` (cambios en `android/`, GUI o avatares): emulador API 30 y API 35
  con páginas de 16 KB.
- Versionado: funciones nuevas suben la versión (1.9.0); correcciones añaden
  una letra (1.9.0.a).

## 7. Variables de entorno

| Variable | Uso |
| --- | --- |
| `INFINITO_HOME` | Carpeta de configuración |
| `INFINITO_DATA` | Dónde se instala FreeLLMAPI/Node |
| `INFINITO_FILES` | Carpeta de archivos del chat |
| `INFINITO_GUI_TOKEN` | Clave fija de la GUI |
| `INFINITO_GUI_PORT` | Puerto del editor de avatares |
| `INFINITO_FREELLMAPI_PORT` | Puerto de FreeLLMAPI en una configuración nueva |
| `INFINITO_FFMPEG` | Ruta de ffmpeg para los clips MP4 |
| `INFINITO_PC` | Carpeta de los proyectos (por defecto `~/InfinitoPC`) |
| `INFINITO_VOZ_FILE` | (APK) archivo que vigila la app para grabar y reproducir audio |

## 8. Ordenador de la IA (1.10.0)

- **Aislamiento** (config `aislamiento`: `""` automático, `si`, `no`;
  `aislamiento_tipo`, `aislamiento_preguntar`, `aislamiento_sin_red`,
  `aislamiento_imagen`). `sandboxedCmd` envuelve `run_command`,
  `start_process` y `run_code`. bubblewrap: `/` en solo lectura, `$HOME`
  sustituido por `<datos>/aislamiento/home`, `runtime/` en solo lectura y la
  carpeta del proyecto escribible. Contenedor: uno por carpeta
  (`infinito-<sha>`), `sleep infinity` + `exec`; con docker se devuelve la
  propiedad de los archivos al usuario. Con una caja de verdad, esos comandos
  no piden permiso salvo `aislamiento_preguntar`.
- **Instantáneas**: antes de cada herramienta que cambia archivos
  (`mutatingTools`), si la carpeta cambió desde la última; objetos SHA-256
  compartidos, 40 instantáneas, sin `node_modules`, `.git`, `.venv` ni
  archivos de más de 50 MB. Restaurar guarda antes el estado actual.
  «Deshacer» vuelve a la primera instantánea del último mensaje (`turn`).
- **Historial**: una línea JSON por pedido, herramienta y respuesta final; la
  IA ve las últimas 14 en sus instrucciones. Se recorta a la mitad a los 4 MB.
- **Pruebas**: `computer_test.go` (incluye bubblewrap real si está instalado
  y captura con Chromium).

## 9. Voz local (1.15.0)

- **Paquete**: `scripts/build-voz.sh <destino> pack/runtime/voz` deja
  `bin/whisper-cli`, `bin/sherpa-onnx-offline-tts`, `lib/libonnxruntime.so`
  (en Windows, `onnxruntime.dll` junto al `.exe`) y `modelos/whisper/ggml-base-q5_1.bin`
  y `modelos/piper/` (voz `es_ES-davefx-medium`, `tokens.txt` y solo los datos
  de espeak-ng del español). Versiones fijas y SHA-256 comprobados:
  sherpa-onnx 1.13.8 desde PyPI (`sherpa-onnx-bin`/`-core`; la 2.x quitó
  espeak-ng y ya no lee texto con voces Piper) y whisper.cpp compilado del
  código que trae `pywhispercpp` 1.5.1 (estático, AVX2 en x86-64, CRT
  estático en Windows). Para Android, el job `whisper-android` lo compila
  con el NDK (páginas de 16 KB) y el de Termux lo recoge en `WHISPER_CLI`.
- **Motores** (`voice_local.go`): primero los modelos de `<config>/voz`,
  luego los del paquete y, si no, el PATH. Hablar: Piper → espeak-ng →
  Windows SAPI (PowerShell) → `say`. Escuchar: whisper-cli (`-l` del
  idioma, sin marcas de tiempo; quita `[BLANK_AUDIO]`, `(música)`…); otros
  formatos pasan por ffmpeg a WAV de 16 kHz. `Speak`, la voz de 🔊 Voz y
  `transcribe_audio` usan el motor elegido (`voz_motor`, por defecto local) y
  el otro de reserva. `vozEnv` pone `LD_LIBRARY_PATH` (en Android también la
  libc++ de Termux).
- **Grabar y reproducir** (TUI y CLI): Linux `pw-record`/`parecord`/
  `arecord`/ffmpeg y `pw-play`/`paplay`/`ffplay`/`aplay`; Windows MCI de
  winmm y `Media.SoundPlayer` por PowerShell; Termux
  `termux-microphone-record` y `play-audio`/`termux-media-player`; macOS sox
  o ffmpeg y `afplay`. En el APK, `VoiceBridge.kt` vigila `INFINITO_VOZ_FILE`
  (peticiones `grabar`, `parar`, `reproducir`, `callar`; respuesta en
  `<archivo>.<id>.ok|.error`), graba con `AudioRecord` a WAV de 16 kHz y pide
  `RECORD_AUDIO` a la actividad visible. La GUI del APK concede el micrófono
  a `getUserMedia` en `onPermissionRequest` solo para 127.0.0.1.
- **Pruebas**: `voice_local_test.go` (motores de prueba), `smoke-test.sh`
  (Piper dice una frase con tildes y eñes y Whisper la tiene que entender,
  en Linux y Windows).

## 10. Tamaño de los binarios (1.15.0)

`scripts/prune-deps.cjs` deja en `apps/freellmapi` solo el cierre de las
dependencias de producción de `server` y `shared` (npm dejaba typescript,
vite, esbuild, vitest, msw… por los workspaces) y quita fuentes TypeScript,
mapas, tipos, documentación y el código de SQLite ya compilado: FreeLLMAPI
pasa de ~231 MB a ~49 MB instalado. También se quitan `libtcl`/`libtk` de
Python y el binario de pruebas `infinito.test` que estaba en el repositorio.

## 11. IA local (1.16.0)

- **Motores** (`ia_local.go`): llama.cpp `llama-server` (chat) y
  stable-diffusion.cpp `sd-server` (imágenes), los dos con la API de OpenAI,
  así que el resto de Infinito los usa como a FreeLLMAPI. Se arrancan al
  pedirlos, en un puerto libre de 127.0.0.1, con el modelo elegido
  (`-c 8192 --jinja` en llama-server; SD-Turbo con `--steps 1 --cfg-scale 1
  --seed -1 --taesd`), y se cierran al salir (`AppManager.StopAll`).
- **Ajustes** (`config.json`): `ia_chat` e `ia_imagen` (`""` = FreeLLMAPI,
  `"local"`), `ia_local_modelo_chat`, `ia_local_modelo_imagen`,
  `ia_local_url` y `ia_local_url_modelo` (servidor propio). `Core.backend`
  devuelve base, clave, modelo y etiqueta «IA local · …»; `aiImage` usa
  `/images/edits` (multipart) para imágenes con referencia en los motores
  locales.
- **Modelos** (catálogo `localModels`): Qwen2.5 0.5B/1.5B Instruct Q4_K_M
  (Apache-2.0), SD-Turbo q8_0 GGUF y TAESD (MIT, decodifica en ~4 s en vez de
  ~40 s). Revisión de Hugging Face fija y SHA-256 comprobado; descarga en
  `<config>/ia-local/modelos` con reanudación (`.part` + Range). En el móvil
  el modelo de chat predeterminado es el de 0,5B.
- **Chat local**: `agent.go`/`auto_agent.go` dan al modelo solo
  `localAgentTools` (8 herramientas, ~1 000 tokens en vez de ~10 000).
- **Paquete**: `scripts/build-ia-local.sh <destino> pack/runtime/ia-local`
  compila los dos servidores del código de los sdist de PyPI
  `llama-cpp-python` 0.3.38 y `stable-diffusion-cpp-python` 0.4.7 (SHA-256
  fijos; sin interfaz web; estáticos, AVX2 en x86-64, CRT estático en
  Windows). Android: el job `whisper-android` los compila con el NDK
  (armv8-a, páginas de 16 KB) y Termux los recoge en `IA_LOCAL_BIN`.
  `smoke-test.sh` descarga Qwen2.5 0.5B y le pregunta con `infinito ia probar`.
- **Medidas** (PC de pruebas, 4 núcleos, sin GPU): chat 0.5B, primera
  respuesta en ~0,6 s; una imagen de 512×512 en ~15 s; cuatro opciones de
  avatar con referencia en ~1 min 25 s.

## Código fuente en la release

Cada release adjunta el código fuente de las dos apps, generado con
`git archive` del commit publicado: `infinito-<versión>-codigo-fuente.tar.gz`
y `.zip`, e `infinito-avatares-<avatarVersion>-codigo-fuente.tar.gz` y `.zip`.
Es el mismo código: Infinito Avatares es el mismo binario con otro nombre
(o el sabor `avatares` del APK).

## 12. Visor del chat (1.17.0, `visor.go`)

La página del chat tiene tres columnas: `#avCol` (avatar, desde 1000 px),
`.chatmain` y `#viewer` (fijo desde 1240 px; por debajo, encima del chat).
`#avStage` es un único elemento que `avPlace()` mueve entre la columna y la
esquina del chat.

| Ruta | Qué hace |
| --- | --- |
| `GET /app/api/view?src=ws\|files&path=…` | Tipo y contenido de un archivo o carpeta (`viewInfo`) |
| `GET /app/api/view?…&text=1` | Texto de un PDF (WebView de Android, sin visor de PDF) |
| `POST /app/api/view` `{"paths":[…]}` | Qué rutas existen y en qué sitio; con eso el chat las convierte en enlaces (`vLinks`) |
| `GET /app/vista/<clave>/<sitio>/<ruta>` | El archivo tal cual, para `<img>`, `<video>` e `<iframe>` |

- `ws` es la carpeta del proyecto y `files` la de Archivos. Las rutas pasan
  por `insideDir`: no se puede salir de ellas, tampoco con enlaces simbólicos.
- La clave de `/app/vista/` no es el token de la API y solo lee archivos. Va
  en la ruta para que una web del proyecto encuentre sus archivos relativos.
- El HTML se sirve con `sandbox allow-scripts allow-forms` (origen opaco) y
  `connect-src https:`: no puede leer la app ni llamar a servicios del equipo.
- `docxHTML` y `textHTML` escapan todo el texto antes de mandarlo.
- Límites: 512 KB de texto, 64 MB por documento, 500 filas y 60 columnas por
  hoja, 2000 elementos por carpeta.
- Android: `onBackPressed` llama a `infinitoBack()`, que cierra el visor, una
  hoja o un diálogo antes de dejar la app en segundo plano.
