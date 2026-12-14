# Infinito · Documentación técnica

Versión 1.9.0. Repositorio: `JosebaMuro/9000-tokens`.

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
  Lo genera `scripts/build-pack.sh <target> dist`.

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

## 3. GUI: API local

Servida en `http://127.0.0.1:<gui_port>/app/` (8686 por defecto). Todas las
llamadas llevan la cabecera `X-Token` (o `?t=`) con la clave de la sesión
(`INFINITO_GUI_TOKEN` o aleatoria) y solo aceptan `Host` local.

- `GET /app/api/state|history|files|models|settings|projects|tools|tasks|avatars`
- `POST /app/api/chat` (respuesta NDJSON: `delta`, `tool`, `route`, `error`),
  `media`, `stop`, `approve`, `save`, `code`, `export`, `project`, `avatar`…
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
- Puente JS `window.Android`: `switchMode`, `setStartMode`, `saveFile`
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

## Código fuente en la release

Cada release adjunta el código fuente de las dos apps, generado con
`git archive` del commit publicado: `infinito-<versión>-codigo-fuente.tar.gz`
y `.zip`, e `infinito-avatares-<avatarVersion>-codigo-fuente.tar.gz` y `.zip`.
Es el mismo código: Infinito Avatares es el mismo binario con otro nombre
(o el sabor `avatares` del APK).
