# 9000 tokens · Infinito

Chat de IA gratis que usa **FreeLLMAPI** como motor (el repo que junta los
planes gratis de decenas de proveedores detrás de un solo endpoint), con
interfaz gráfica (GUI) y de terminal (TUI), en Windows, Linux y Android.

- **Sin internet para instalar**: la versión completa lleva dentro Node.js y
  FreeLLMAPI. La primera vez se instala y arranca solo.
- **GUI o TUI al abrir**: la GUI es una app visual estilo Android moderno (en
  el PC se abre en el navegador; en el APK, a pantalla completa). La TUI es
  la de terminal. Las dos comparten la misma conversación.
- **Avatar y visor junto al chat** (1.17.0): en pantallas anchas, el avatar en
  grande a la izquierda y, a la derecha, los archivos y carpetas que pulses en
  la conversación, sin descargarlos.
- **Voz local** (1.15.0): dictas con el micrófono (Whisper) y la IA te lee
  sus respuestas (voz Piper en español), todo en tu equipo y sin internet,
  en la GUI y en la TUI. Guía: `guias/10-voz-local.md`.
- **Archivos y multimedia**: desde el chat creas imágenes, vídeo y voz con
  FreeLLMAPI, guardas respuestas y su código en archivos y exportas la
  conversación. Todo queda en la pestaña Archivos.
- **Ordenador propio para la IA** (1.3.0): la IA puede ejecutar comandos,
  crear y editar archivos, buscar en internet y leer webs, en una carpeta de
  trabajo por proyecto. Te pide permiso antes de ejecutar o borrar.
- **Gestor de proyectos**: cada proyecto con su conversación y su carpeta
  (`InfinitoPC/<proyecto>`). Guía: [guias/02-ordenador.md](guias/02-ordenador.md).
- **Más herramientas y base de conocimiento** (1.4.0): la IA busca dentro de
  los archivos, llama a APIs, deja servidores en marcha, crea imágenes y voz,
  recuerda notas de cada proyecto y consulta una base de conocimiento local
  (RAG) que le explica cómo **crear sus propias herramientas** cuando le
  faltan. Guía: [guias/06-herramientas.md](guias/06-herramientas.md).
- **La IA trabaja sola** (1.6.0): tareas programadas (cron, cada X tiempo,
  a una hora o cuando cambian archivos), avisos al móvil (ntfy, Telegram,
  Discord, Slack, correo), subagentes, plan de trabajo, navegador de verdad
  (Chrome/Edge), correo (leer y enviar), secretos, documentos (PDF, Word,
  Excel…), comprimidos, código, git y más. `infinito tareas` las deja
  funcionando sin interfaz. Guía: [guias/07-automatizacion.md](guias/07-automatizacion.md).
- **Avatares animados como los de Meta Muse** (1.7.0): imagen fija y un clip
  por estado (en reposo, pensando, creando algo, ¡hecho!…) que cambia según
  lo que hace la IA. Importa y exporta paquetes Muse (.webp + .mp4, o .zip) y
  crea uno desde cualquier imagen, animado en tu equipo sin IA (MP4 con
  ffmpeg o GIF). La IA de FreeLLMAPI solo si quieres poses distintas.
  Guía: [guias/08-avatares.md](guias/08-avatares.md).
- **Editor de avatares y app aparte** (1.9.0): rehacer, cambiar o quitar
  cada estado, y un segundo APK, **Infinito Avatares**, con el mismo motor
  y FreeLLMAPI dentro, solo para crear y editar avatares
  (`infinito avatares` en el PC).
- **Ordenador de la IA mejorado** (1.10.0): sus comandos van en una caja
  aislada (bubblewrap o contenedor en Linux, proot en Termux, Windows
  Sandbox), Python y git incluidos, capturas de pantalla que mira con un
  modelo con visión, procesos en segundo plano, memoria e historial por
  proyecto, e instantáneas con botón **Deshacer**. Guía:
  [guias/09-ordenador-avanzado.md](guias/09-ordenador-avanzado.md).
- **Ratón, panel táctil y pantalla táctil** en la TUI; también teclado.

Recursos originales: <https://antonspain-ia-recursos.surge.sh/infinito/>

## Descargas

En [Releases](../../releases) hay dos versiones por sistema:

| Sistema | Completa (offline, 280–400 MB) | Ligera (~10 MB) |
| --- | --- | --- |
| **Android (app, sin Termux)** | `infinito-android-arm64.apk` | |
| **Windows x64 (instalador)** | `infinito-win-x64.msi` | |
| Windows x64 | `infinito-win-x64.exe` | `infinito-win-x64-ligero.exe` |
| Linux x64 | `infinito-linux-x64` | `infinito-linux-x64-ligero` |
| Linux ARM64 | `infinito-linux-arm64` | `infinito-linux-arm64-ligero` |
| Android (Termux) | `infinito-android-termux-arm64` | `infinito-android-termux-arm64-ligero` |

Infinito Avatares (editor y generador de avatares) tiene los mismos binarios:

| Sistema | Completa | Ligera |
| --- | --- | --- |
| **Android (app)** | `infinito-avatares-android-arm64.apk` | |
| Windows x64 | `infinito-avatares-win-x64.exe` (y acceso «Infinito Avatares» en el MSI) | `infinito-avatares-win-x64-ligero.exe` |
| Linux x64 | `infinito-avatares-linux-x64` | `infinito-avatares-linux-x64-ligero` |
| Linux ARM64 | `infinito-avatares-linux-arm64` | `infinito-avatares-linux-arm64-ligero` |
| Android (Termux) | `infinito-avatares-android-termux-arm64` | `infinito-avatares-android-termux-arm64-ligero` |

Cada release incluye también el código fuente de las dos apps
(`infinito-<versión>-codigo-fuente.tar.gz`/`.zip` e
`infinito-avatares-<versión>-codigo-fuente.tar.gz`/`.zip`) y la documentación de las dos apps:
`infinito-usuario.md`, `infinito-tecnica.md`, `avatares-usuario.md` y
`avatares-tecnica.md` (las mismas que en la carpeta [docs/](docs/)).

En Android, lo más fácil es el APK: se instala como cualquier app, al abrirlo
eliges la app visual o la terminal (con teclas extra: Esc, Tab, Ctrl,
flechas, zoom) y sigue funcionando en segundo plano. Se instala fuera de
Google Play.

En Windows, lo más fácil es el instalador `infinito-win-x64.msi`: lo instala
en `Archivos de programa\Infinito`, añade Infinito, Infinito (GUI) e
Infinito (TUI) al menú Inicio, un acceso en el escritorio y el comando
`infinito` a cualquier terminal. Se desinstala desde Aplicaciones instaladas
y una versión nueva sustituye a la anterior sin desinstalar nada. Windows
puede avisar con SmartScreen porque el instalador no está firmado: «Más
información» → «Ejecutar de todas formas».

```bash
chmod +x infinito-linux-x64
./infinito-linux-x64
```

## Uso

```
infinito                 pregunta si abrir la GUI o la TUI
infinito gui [--no-open] interfaz gráfica (http://127.0.0.1:8686/app/)
infinito tui             interfaz de terminal
infinito serve           solo FreeLLMAPI, para usar su API en :3001
infinito install         instala el paquete offline sin abrir la interfaz
```

Los archivos que crea el chat se guardan en la carpeta `Infinito` de tu
usuario (`Documentos\Infinito` en Windows).

Las guías completas están dentro del programa, en la pestaña **Guías**, y en
la carpeta [`guias/`](guias/).

## Cómo está hecho

- Un solo binario en Go (estático, sin dependencias) por plataforma. La TUI
  usa Bubble Tea; la GUI es una página web incluida en el binario que sirve
  él mismo solo en 127.0.0.1, protegida con una clave por sesión.
- La versión completa es ese binario con un paquete `tar.zst` pegado al
  final. Al instalar se descomprime en `~/.infinito` (Windows:
  `%LOCALAPPDATA%\infinito`).
- En Android el paquete lleva el Node.js de Termux y sus bibliotecas en una
  carpeta propia, sin tocar los paquetes del sistema.
- La app de Android (carpeta [`android/`](android/)) tiene una pantalla de
  elección nativa, muestra la GUI en un WebView y la TUI con la terminal de
  Termux (Apache 2.0). Lleva el binario de Termux como librería nativa.
  Apunta a la API 28 para poder ejecutar Node.js desde su carpeta, como
  Termux; por eso no puede publicarse en Google Play.
- El flujo [`release.yml`](.github/workflows/release.yml) compila cada
  paquete en su propio sistema (Windows, Linux x64, Linux ARM64), lo prueba
  arrancando FreeLLMAPI y la GUI, y publica el release al subir una
  etiqueta `v*`.

Compilar a mano:

```bash
go build -o infinito .                      # versión ligera
scripts/build-pack.sh linux-x64 dist        # versión completa
```

## Licencias

Código de este repo: MIT. El software de terceros que va dentro de la
versión completa está en [THIRD_PARTY.md](THIRD_PARTY.md). Los tokens gratis
vienen de los planes de cada proveedor, con sus propios límites y
condiciones.
