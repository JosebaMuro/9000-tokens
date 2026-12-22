# Infinito · Manual de usuario

Infinito es un chat de IA gratis que usa **FreeLLMAPI** como motor (reúne los
planes gratuitos de muchos proveedores detrás de una sola API). Tiene
interfaz gráfica (GUI, estilo app de Android) y de terminal (TUI), y funciona
en **Windows, Linux y Android**. La versión completa se instala sin internet.

Versión de este manual: 1.9.0.

## 1. Qué descargar

Todo está en la página de [Releases](https://github.com/JosebaMuro/9000-tokens/releases).

| Sistema | Archivo recomendado | Otras opciones |
| --- | --- | --- |
| Android (app) | `infinito-android-arm64.apk` | Termux: `infinito-android-termux-arm64` |
| Windows x64 | `infinito-win-x64.msi` (instalador) | `infinito-win-x64.exe` (portable) |
| Linux x64 | `infinito-linux-x64` | |
| Linux ARM64 | `infinito-linux-arm64` | |

Las versiones «-ligero» (~15 MB) no llevan FreeLLMAPI dentro: sirven si ya lo
tienes instalado o si vas a usar otro servidor.

Los archivos `infinito-avatares-*` son la otra app, el editor de avatares
(ver [avatares-usuario.md](avatares-usuario.md)).

## 2. Instalar y abrir

**Android.** Instala el APK (permite «instalar apps de origen desconocido»).
Al abrir eliges **Aplicación** (visual) o **Terminal**. Se queda funcionando
en segundo plano con una notificación.

**Windows.** Ejecuta el `.msi`: instala Infinito en `Archivos de programa`,
añade al menú Inicio «Infinito», «Infinito (GUI)», «Infinito (TUI)» e
«Infinito Avatares», un acceso en el escritorio y el comando `infinito`.
Con el `.exe` portable basta con hacer doble clic.

**Linux.** `chmod +x infinito-linux-x64 && ./infinito-linux-x64`.

**Termux.** `chmod +x infinito-android-termux-arm64 && ./infinito-android-termux-arm64`.

La primera vez instala FreeLLMAPI (sin internet, un par de minutos) y lo
arranca. Después pregunta si quieres la GUI o la TUI (se puede recordar en
Ajustes).

## 3. Usar el chat

- Escribe y pulsa Enviar. El botón **+** permite crear **imágenes, vídeo y
  voz**, guardar la última respuesta o su código y exportar la conversación.
- Arriba eliges el **modelo** y el **nivel de razonamiento** (bajo, medio,
  alto). Con «auto», FreeLLMAPI elige el modelo.
- **El ordenador de la IA**: si lo activas en Ajustes, la IA puede ejecutar
  comandos, trabajar con archivos en la carpeta del proyecto, buscar en
  internet y leer webs. Siempre te pide permiso antes de ejecutar o borrar
  (salvo que lo quites).
- **Proyectos**: cada proyecto tiene su conversación y su carpeta de trabajo.
- **Ordenador de la IA** (1.10.0, en **Proyectos**): sus comandos van en una
  caja aislada (no toca tu sistema y no pide permiso para ejecutar), trae
  Python y git, puede mirar la pantalla para comprobar lo que hace, deja
  servidores en segundo plano, recuerda lo que hizo en cada proyecto y guarda
  instantáneas: si algo sale mal, pulsa **Deshacer**. Guía completa:
  `guias/09-ordenador-avanzado.md`.
- **Android**: en **Ajustes → Ejecutar en segundo plano** da permiso para que
  la IA, sus procesos y las tareas sigan con la app cerrada o la pantalla
  apagada.
- **Tareas programadas y avisos**: pídele algo para más tarde o que se repita
  («cada día a las 8…»).

En la TUI los mismos botones están abajo y hay comandos: `/imagen`, `/video`,
`/voz`, `/escuchar`, `/hablar`, `/callar`, `/vozlocal`, `/guardar`, `/codigo`, `/exportar`, `/modelo`, `/razonamiento`,
`/proyecto`, `/agente`, `/tareas`, `/avatar`, `/deshacer`, `/instantaneas`,
`/procesos`, `/aislamiento`, `/entornos`, `/memoria`, `/historial`… Escribe `/ayuda` para verlos.

### Ver archivos junto al chat (1.17.0)

En la GUI, los archivos y carpetas que aparecen en la conversación están
**subrayados**: púlsalos y se abren en el visor de la derecha, sin
descargarlos. Vale para las respuestas, los pasos de la IA («Escribir
web/index.html») y las imágenes, audios y vídeos creados.

- **Qué enseña**: carpetas, imágenes, vídeo, audio, PDF, Word, Excel, CSV,
  Markdown, código, páginas web en marcha, ZIP y modelos GLB como los de los
  avatares. De PowerPoint, OpenDocument, EPUB y RTF, su texto.
- **Proyecto / Archivos**: cambia entre la carpeta de trabajo del proyecto y
  la carpeta donde guarda el chat.
- **Botones**: atrás, ver el código (páginas web y Markdown), copiar,
  descargar, ampliar y cerrar. El icono de carpeta de arriba lo abre y lo
  cierra; arrastra el borde izquierdo para cambiar el ancho.
- **Móvil**: ocupa toda la pantalla; se abre al pulsar un archivo o con
  **+ → Ver archivos**, y Atrás vuelve al chat. En la app de Android los PDF
  se ven como texto.
- Los archivos muy largos se cortan en el visor; descárgalos para verlos
  enteros.

## 4. Avatares animados

Desde la 1.17.0, en pantallas anchas (1000 píxeles o más) el avatar de la IA
se ve **en grande a la izquierda del chat**. La ✕ lo esconde y el avatar
pequeño de arriba lo devuelve. En pantallas estrechas va en la esquina.

La IA (y tú) podéis tener un avatar animado al estilo de Meta Muse, que cambia
según lo que hace la IA: despertando, en reposo, pensando, creando algo,
¡hecho!… Se gestionan en **Ajustes → Avatares animados** o en el editor
(botón «Abrir el editor de avatares»). Detalles en
[avatares-usuario.md](avatares-usuario.md).

Desde la 1.12.0 el avatar **parpadea, mueve los labios y habla**: la IA lee
sus respuestas en voz alta (desde la 1.15.0 con la voz local del equipo; antes, la de FreeLLMAPI) y su avatar mueve la boca al
ritmo del audio. Se quita o se cambia la voz en Ajustes → Avatares animados
→ «Voz del avatar»; el botón de altavoz de cada respuesta la lee otra vez.

Desde la 1.13.0 la app de Android trae **ffmpeg** dentro, así que los clips
de los avatares salen en MP4 (como los de Muse) sin instalar nada.

### Voz local (1.15.0)

Infinito **habla y escucha en tu equipo, sin internet**: Whisper pasa a texto
lo que dices y una voz Piper en español lee las respuestas.

- **Dictar**: en la GUI, el botón del **micrófono** junto al cuadro de texto
  (púlsalo, habla y vuelve a pulsarlo); en la TUI, `Ctrl+R`, `/escuchar` o
  **🎙 Dictar** y luego `Enter`. El texto queda en el cuadro para revisarlo.
- **Oír**: la IA lee sus respuestas si tiene avatar y la voz activada; en la
  TUI también `/hablar [texto]` y `/callar`.
- **Ajustes → Avatares animados**: motor de voz (en este equipo o
  FreeLLMAPI) e idioma al dictar.
- En Android la primera vez pide permiso para el micrófono. En Termux hace
  falta Termux:API para grabar.

Guía completa: `guias/10-voz-local.md`.

### IA local: chat e imágenes sin internet (1.16.0)

En **Ajustes → IA local** eliges, por separado para el **chat** y para las
**imágenes**, si responde FreeLLMAPI o un modelo que funciona **en tu
equipo**, sin internet ni cuentas:

| Modelo | Para | Descarga | Memoria |
| --- | --- | --- | --- |
| Qwen2.5 1.5B | chat (predeterminado en el PC) | 1,1 GB | unos 2 GB |
| Qwen2.5 0.5B | chat (predeterminado en el móvil) | 0,5 GB | menos de 1 GB |
| SD-Turbo + TAESD | imágenes, opciones de avatar y poses | 2 GB | unos 3 GB |

- Pulsa **Descargar** una vez (se puede cancelar y sigue donde lo dejó).
- Con el chat local, la IA tiene las herramientas básicas de su ordenador
  (comandos, archivos, buscar y leer webs): un modelo pequeño no puede con
  las 50 de FreeLLMAPI. Para tareas largas o difíciles, FreeLLMAPI responde
  mejor.
- **Servidor local propio**: si ya usas Ollama, LM Studio o LocalAI, pon su
  dirección (por ejemplo `http://127.0.0.1:11434/v1`) y el modelo.
- En la TUI: `/ia` (estado), `/ia chat local`, `/ia imagen local`,
  `/ia descargar qwen2.5-0.5b`. En la terminal: `infinito ia …` e
  `infinito ia probar`.

Guía completa: `guias/11-ia-local.md`.

## 5. Dónde se guarda todo

| Qué | Dónde |
| --- | --- |
| Archivos que crea el chat | `Infinito` en tu carpeta de usuario (`Documentos\Infinito` en Windows; `Descargas/Infinito` en el APK al guardar) |
| Carpetas de los proyectos | `InfinitoPC/<proyecto>` |
| Configuración, avatares, tareas | `infinito config` dice la ruta (`~/.config/infinito`, `%AppData%\infinito`) |
| FreeLLMAPI y Node.js | `~/.infinito` (`%LOCALAPPDATA%\infinito`) |
| Voz local (Whisper, Piper) | `~/.infinito/runtime/voz`; tus modelos, en `voz/` de la configuración |
| IA local | motores en `~/.infinito/runtime/ia-local`; modelos descargados en `ia-local/modelos` de la configuración |

## 6. Problemas frecuentes

- **«No hubo respuesta»**: ve a **Inicio** y comprueba que FreeLLMAPI está en
  marcha. Si ningún proveedor responde, abre el panel web de FreeLLMAPI y
  añade una clave gratuita (Groq, Gemini, OpenRouter…). Guía:
  `guias/04-claves.md`.
- **El puerto está ocupado**: cambia el puerto de la GUI en Ajustes.
- **Android 15 o móviles nuevos**: el APK está preparado para páginas de 16 KB.

Más guías dentro del programa, pestaña **Guías**, y en la carpeta `guias/`.
