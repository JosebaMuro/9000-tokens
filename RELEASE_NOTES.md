Infinito: chat de IA gratis con FreeLLMAPI, con interfaz gráfica (GUI) y de terminal (TUI), que se instala sin internet.

Novedades de la 1.15.0: **el avatar también en 3D (GLB con textura realista)**.

En las dos apps (Infinito, desde Ajustes → Avatares animados → «Abrir el
editor», e Infinito Avatares):

- Al crear un avatar desde una imagen se crea también su **modelo 3D en
  formato GLB** (glTF 2.0, el estándar), en el propio equipo y sin IA.
- **Textura realista**: por delante lleva la propia foto como textura y un
  mapa de relieve sacado de sus detalles (pelo, telas, arrugas), así que la
  luz los marca. El personaje se recorta con los mismos contornos precisos
  de las animaciones y tiene volumen: cuerpo redondeado, cabeza que sale
  hacia delante y, con los ojos y la boca detectados, nariz, cuencas, labios
  y barbilla. Por detrás, los colores del personaje y el pelo en la cabeza.
  Es un sólido cerrado y pasa el validador oficial de glTF de Khronos.
- Botón **«Modelo 3D (.glb)»** en el editor: un visor que gira solo (y con
  el dedo o el ratón), con **Descargar .glb** (en Android, a
  Descargas/Infinito) y **Rehacer**. Se abre en Blender, el Visor 3D de
  Windows, Android, Unity, Godot o webs con three.js.
- Se rehace solo al cambiar la imagen o marcar los ojos y la boca a mano; va
  dentro del `.zip` exportado y se conserva al importar. En los avatares que
  ya tenías se crea la primera vez que pulsas el botón.
- En la TUI: `/avatar 3d ID` (y `/avatar 3d ID rehacer`).
- **Proporciones reales**: el modelo usa la imagen entera (no el cuadrado
  de la cara, así no pierde piernas ni brazos), cada parte tiene el grosor
  que le toca por su anchura (brazos, cuello y piernas casi redondos, el
  torso la mitad de profundo que de ancho), la cabeza las medidas de una
  cabeza humana (nariz, mandíbula y nuca incluidas) y el conjunto mide lo
  que una persona de verdad (la cabeza, 23,5 cm), centrado y apoyado en el
  suelo, para que en realidad aumentada salga a su tamaño.

Y además, **voz local: hablar y escuchar sin internet** (en Infinito y, para
la voz del avatar, también en Infinito Avatares):

- **Dictar con el micrófono**: en la GUI, el botón del micrófono junto al
  cuadro de texto; en la TUI, `Ctrl+R`, `/escuchar` o **🎙 Dictar** y luego
  `Enter`. Lo pasa a texto **Whisper en tu propio equipo** (con tildes y
  eñes) y lo deja en el cuadro para que lo revises y lo envíes.
- **La IA habla con una voz Piper en español** que va dentro de la app, sin
  FreeLLMAPI y sin internet: lee sus respuestas (el avatar mueve los labios
  igual), «🔊 Voz» crea el audio en el equipo (.wav) y en la TUI hay
  `/hablar [texto]` y `/callar`.
- La herramienta de la IA para **transcribir audios y vídeos** también usa
  Whisper local.
- **Ajustes → Avatares animados**: motor de voz («En este equipo», por
  defecto, o FreeLLMAPI, y el otro queda de reserva) e idioma al dictar. En la
  TUI, `/vozlocal`.
- Funciona en **Windows, Linux, Termux y Android** (la app pide permiso para
  el micrófono la primera vez; en Termux hace falta Termux:API para grabar).
  Nueva orden `infinito voz` (decir, escuchar, grabar). Guía:
  `guias/10-voz-local.md`.

Y **binarios más ligeros**: FreeLLMAPI se instala sin las herramientas de
desarrollo que se colaban (typescript, vite, esbuild, pruebas, tipos y
mapas): ocupa unos 180 MB menos en el disco, la instalación es más rápida y
el binario completo compensa así parte de lo que añaden los modelos de voz
(unos 120 MB).

- **Versiones**: Infinito **1.15.0** e Infinito Avatares **1.15.0.a**.
- **Código fuente** de las dos apps:
  `infinito-1.15.0-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.15.0.a-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.14.0.a (arreglo): **respira el personaje, no la imagen**.

En las dos apps (Infinito, desde Ajustes → Avatares animados → «Abrir el
editor», e Infinito Avatares):

- La respiración ya no parece que estire la imagen: ahora se mueve **solo
  el personaje** y el fondo se queda quieto detrás. Los hombros y el pecho
  suben como un bloque al inspirar, la cabeza los acompaña algo menos y de
  cintura para abajo no se mueve nada.
- **Contornos precisos**: el personaje se separa del fondo siguiendo sus
  bordes reales (pelo, moños, peinetas y flores, borlas que cuelgan de las
  horquillas, hombros, mangas), sin IA y en el propio equipo. Se usa el color y la textura del fondo que se ve en los
  bordes, se ajusta el contorno a los bordes de la imagen y se descartan
  halos y reflejos finos pegados al personaje. Si la imagen ya trae fondo
  transparente, se usa tal cual. Donde el personaje se aparta, se ve el
  fondo reconstruido, sin huecos.
- Lo mismo en el avatar en vivo que habla con voz.
- Pulsa «Rehacer animaciones» en los avatares que ya tenías.
- **Versiones**: Infinito **1.14.0.a** e Infinito Avatares **1.14.0.b**.
- **Código fuente** de las dos apps:
  `infinito-1.14.0.a-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.14.0.b-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.14.0: **el avatar también mueve el cuerpo**.

En las dos apps (Infinito, desde Ajustes → Avatares animados → «Abrir el
editor», e Infinito Avatares):

- Además de parpadear y mover la boca, el avatar **respira** (el pecho sube
  y se ensancha), **asiente e inclina la cabeza** y **mece los hombros**,
  distinto en cada estado: levanta la cabeza al despertar, la inclina al
  pensar, asiente mientras crea algo y se mece al terminar.
- En los estados propios el cuerpo sigue la descripción: cabeza baja si es
  tristeza, respiración agitada si es enfado, cabeza hacia atrás si es
  sorpresa, se balancea si es fiesta, cabecea si es cansancio…
- Al hablar con voz, respira y la cabeza acompaña a las palabras.
- Se anima la propia imagen por dentro: el encuadre sigue sin moverse (ni
  zoom ni giros) y no se añaden adornos. Funciona también sin ojos y boca
  marcados (se supone un retrato centrado), aunque queda mejor con ellos.
- Pulsa «Rehacer animaciones» en los avatares que ya tenías.
- **Versiones**: Infinito **1.14.0** e Infinito Avatares **1.14.0.a**.
- **Código fuente** de las dos apps:
  `infinito-1.14.0-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.14.0.a-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.13.0.c (arreglo): **la imagen del avatar ya no se mueve: solo cobra vida**.

En las dos apps (Infinito, desde Ajustes → Avatares animados → «Abrir el
editor», e Infinito Avatares):

- Fuera el movimiento del encuadre y los demás efectos: ni zoom, ni giros,
  ni desplazamientos, ni saltos, ni fundidos, ni el aro que latía alrededor
  del avatar mientras la IA trabajaba. La imagen se queda quieta, en su
  sitio y a su tamaño.
- Solo se anima la propia imagen para que parezca viva: parpadea y mueve
  la boca de forma distinta en cada estado (abre los ojos al despertar,
  mueve los labios al pensar, sonríe al terminar…). En los estados propios
  la expresión sigue la descripción: mirada caída si es tristeza, ojos muy
  abiertos si es sorpresa, sonrisa tierna si es amor, etc.
- Al hablar con voz, la boca sigue el audio y parpadea, sin mover la cabeza.
- Para que se mueva, el avatar necesita los ojos y la boca marcados (se
  encuentran solos o con «Ojos y boca» en el editor). Pulsa «Rehacer
  animaciones» en los avatares que ya tenías.
- **Versiones**: Infinito **1.13.0.c** e Infinito Avatares **1.13.0.d**.
- **Código fuente** de las dos apps:
  `infinito-1.13.0.c-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.13.0.d-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.13.0.b (arreglo): **animaciones sin estrellas ni adornos añadidos**.

En las dos apps (Infinito, desde Ajustes → Avatares animados → «Abrir el
editor», e Infinito Avatares):

- Las animaciones ya no dibujan estrellas, chispas, confeti, corazones,
  lluvia, puntos, anillos ni tintes de color. Solo se mueve el propio
  personaje: lo que dice la descripción si la das, o un movimiento lógico
  para ella (bota de alegría, se encoge de tristeza, tiembla de miedo…).
- Con «Crear con IA» también se pide que no añada efectos que no estén en la
  descripción.
- Pulsa «Rehacer animaciones» en los avatares que ya tenías para quitarles
  los adornos.
- **Versiones**: Infinito **1.13.0.b** e Infinito Avatares **1.13.0.c**.
- **Código fuente** de las dos apps:
  `infinito-1.13.0.b-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.13.0.c-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.13.0.a (arreglo): **los avatares ya salen en vídeo MP4 al actualizar**.

- En la 1.13.0, al actualizar el APK la app seguía usando el paquete que
  tenía instalado (sin ffmpeg) hasta pulsar «Actualizar», y la app Infinito
  Avatares no lo instalaba hasta usar la IA: los clips salían en GIF. Ahora
  las dos apps instalan solas el paquete nuevo (con ffmpeg) al abrirse.
- Si un avatar se pide mientras se está instalando, espera a que termine
  para hacerlo en MP4. Pulsa «Rehacer animaciones» en los avatares que se
  crearon en GIF.
- Deshacer el último mensaje de la IA en Windows podía volver a un estado
  equivocado si dos instantáneas se guardaban en el mismo instante; ahora
  nunca se pisan.
- **Versiones**: Infinito **1.13.0.a** e Infinito Avatares **1.13.0.b**.
- **Código fuente** de las dos apps:
  `infinito-1.13.0.a-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.13.0.b-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.13.0: **el generador de avatares lleva todo lo que necesita dentro del APK, ffmpeg incluido**.

En las dos apps de Android (Infinito e Infinito Avatares):

- **ffmpeg incluido**: el APK trae ffmpeg de Termux con todas sus bibliotecas
  (x264, x265, libvpx, libwebp…). Los avatares se crean y se rehacen en
  **MP4 H.264, como los de Meta Muse**, sin instalar nada y sin internet; ya
  no hace falta conformarse con GIF en el móvil. «Automático» elige MP4.
- La vista grande del avatar en el modo terminal (TUI) también lee los MP4
  con el ffmpeg incluido, y la IA puede usar ffmpeg en sus comandos.
- En Termux, Windows y Linux se sigue usando el ffmpeg del sistema si lo hay.
- El APK pesa unos 35-40 MB más por ffmpeg y sus bibliotecas.
- **Versiones**: Infinito **1.13.0** e Infinito Avatares **1.13.0.a**.
- **Código fuente** de las dos apps:
  `infinito-1.13.0-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.13.0.a-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.12.0: **avatares que parpadean, mueven los labios y hablan**.

En las dos apps (Infinito, desde Ajustes → Avatares animados → «Abrir el
editor», e Infinito Avatares):

- **Ojos y boca**: al crear o rehacer un avatar se encuentran los ojos y la
  boca en la imagen, en tu equipo y sin IA. Si no se encuentran (o se
  equivoca), el editor tiene «Ojos y boca» para marcarlos a mano.
- **Expresiones naturales en los clips**: el avatar parpadea en todos los
  estados, mueve los labios mientras piensa o crea algo, abre la boca al
  celebrar y sonríe al despertar, como en Meta Muse. Las escenas y estados
  de ánimo propios también parpadean y gesticulan. Pulsa «Rehacer
  animaciones» en los avatares que ya tenías para aplicarlo.
- **Voz**: la IA lee sus respuestas en voz alta con la voz de FreeLLMAPI (o
  la del sistema si no responde) y su avatar habla con ella: la boca sigue el
  audio, parpadea y mueve un poco la cabeza. Se activa, se quita y se elige
  la voz en Ajustes → Avatares animados → «Voz del avatar», y cada respuesta
  tiene un botón para escucharla. «Probar la voz» del editor hace hablar al
  avatar en las dos apps.
- **Versiones**: Infinito **1.12.0** e Infinito Avatares **1.12.0.a**.
- **Código fuente** de las dos apps:
  `infinito-1.12.0-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.12.0.a-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.11.0: **la acción que representa cada escena o situación del avatar**.

En las dos apps (Infinito, desde Ajustes → Avatares animados → «Abrir el
editor», e Infinito Avatares):

- Al añadir una situación, escena, estado de ánimo o sentimiento hay un
  campo **«Acción a representar (prompt)»**: describes lo que hace el avatar
  («baila y sopla las velas de una tarta», «saluda con la mano mientras
  sonríe»…). Con «Crear con IA» la pose se dibuja haciendo esa acción; sin
  IA, la acción ayuda a elegir el movimiento (más acciones reconocidas:
  saltar, brindar, aplaudir, caminar, mirar…). Se guarda con el avatar, se
  puede editar y va en el paquete exportado.
- **Versiones**: Infinito **1.11.0** e Infinito Avatares **1.11.0.a**.
- **Código fuente** de las dos apps:
  `infinito-1.11.0-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.11.0.a-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.10.0: **el ordenador de la IA, mejorado**.

- **Aislamiento (sandbox)**: los comandos de la IA se ejecutan en una caja
  para que pueda instalar y romper cosas sin tocar tu sistema: bubblewrap o
  un contenedor (podman/docker) en Linux, Debian con proot-distro en Termux,
  Windows Sandbox en Windows 10/11 Pro y el aislamiento propio de la app en
  Android. Dentro de la caja ya no pide permiso para ejecutar comandos.
  Modos Automático (por defecto), Siempre y Nunca.
- **Entornos listos**: Python 3.12 incluido (Linux, Windows y la app de
  Android), git incluido en Windows (MinGit) y Android, y un **git
  integrado** (`infinito git`) cuando el equipo no tiene ninguno.
- **Ver la pantalla**: la IA hace capturas del navegador o del escritorio y
  las mira con un modelo con visión para comprobar lo que ha hecho.
- **Procesos en segundo plano**: servidores y tareas largas sin bloquear el
  chat; esperar a un texto en su salida, escribirles por la entrada, ver y
  parar los que están en marcha. Registro completo en el proyecto.
- **Memoria e historial por proyecto**: la IA recuerda lo que pediste y lo
  que hizo en cada proyecto y puede buscarlo; memoria editable.
- **Instantáneas y deshacer**: antes de cada cambio se guarda el estado de
  la carpeta; botón **Deshacer** en el chat y lista para volver a cualquier
  punto.
- **Permiso para ejecutar en segundo plano** (Android): Ajustes → Ejecutar
  en segundo plano pide a Android que no corte a la IA, sus procesos ni las
  tareas con la app cerrada o la pantalla apagada.
- Todo en **Proyectos → Ordenador de la IA** (GUI) y con `/aislamiento`,
  `/entornos`, `/procesos`, `/instantaneas`, `/deshacer`, `/memoria` y
  `/historial` (TUI). Guía: «El ordenador de la IA, a fondo».
- **Infinito Avatares 1.10.0.a**:
  - Icono propio (el rostro de la imagen que eligió Joseba) en el APK, el
    MSI y el editor.
  - Escenas, situaciones, estados de ánimo y sentimientos propios en el
    editor (sin IA o con una pose dibujada por la IA). En el chat, el avatar
    los reproduce cuando la conversación dice sus palabras clave.
- **Versiones**: Infinito **1.10.0** e Infinito Avatares **1.10.0.a**.
- **Código fuente** de las dos apps en la release:
  `infinito-1.10.0-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.10.0.a-codigo-fuente.tar.gz`/`.zip`.

Novedades de la 1.9.0: **editor de avatares y app aparte para crearlos**.

- **Nuevo APK `infinito-avatares-android-arm64.apk` («Infinito Avatares»)**:
  solo el editor y generador de avatares animados (formato Meta Muse), con el
  mismo binario y el mismo FreeLLMAPI dentro que la app principal. Crea y
  anima sin internet; la IA solo si la pides (se instala y arranca sola la
  primera vez). Se puede tener abierta a la vez que la app principal.
- **Editor**: ver cada estado, rehacer uno o todos (MP4 o GIF, sin IA),
  rehacer con poses de IA, poner tu propio clip en un estado (también el de
  modo oscuro), quitar un clip, cambiar la imagen, renombrar, exportar y
  borrar. En la app principal: Ajustes → Avatares animados → «Abrir el editor».
- En el PC: `infinito avatares` abre solo el editor (en el puerto siguiente
  al de la GUI).
- **Infinito Avatares también en Windows, Linux y Termux**:
  `infinito-avatares-win-x64.exe`, `infinito-avatares-linux-x64`,
  `infinito-avatares-linux-arm64` e `infinito-avatares-android-termux-arm64`
  (completos y ligeros). Al abrirlos van directos al editor. El instalador
  MSI añade el acceso «Infinito Avatares» al menú Inicio.
- **Versiones**: el número de la release es el de Infinito (1.9.0). Infinito
  Avatares lleva ese número con una letra cuando cambia (esta es la
  **1.9.0.a**); si en una release no cambia, se adjunta una copia de la misma
  versión. `infinito-avatares version` y el editor muestran la suya.
- **Código fuente de las dos apps** en cada release:
  `infinito-1.9.0-codigo-fuente.tar.gz`/`.zip` e
  `infinito-avatares-1.9.0.a-codigo-fuente.tar.gz`/`.zip` (el mismo código:
  las dos apps salen del mismo binario).
- **Documentación de las dos apps** en la release y en `docs/`: manual de
  usuario y documentación técnica de Infinito (`infinito-usuario.md`,
  `infinito-tecnica.md`) y de Infinito Avatares (`avatares-usuario.md`,
  `avatares-tecnica.md`).

Novedades de la 1.7.0: **avatares animados como los de Meta Muse**.

- **Formato Muse**: un avatar es una imagen fija y un clip por estado
  (despertando, en reposo, conectando, pensando, esperando a sus ayudantes,
  creando algo y ¡hecho!), con variantes oscuras. Si falta un clip se usa
  otro, como en Muse.
- **Importar**: paquetes Muse en .zip o sueltos (.webp/.png + .mp4/.webm/.gif),
  también los de la comunidad (`idle.mp4`, `making-something.mp4`,
  `idle-and-connecting.mp4`…); un ZIP con varios temas da varios avatares.
- **Exportar** en el mismo formato (.zip con `avatar.json`), también a
  Descargas en el APK.
- **Crear desde una imagen sin IA**: se anima en tu equipo con un movimiento
  para cada estado. MP4 H.264 como Muse si hay ffmpeg; si no, GIF.
  **Con IA solo si quieres**: FreeLLMAPI dibuja poses distintas (pensando,
  creando, celebrando) y opcionalmente un estilo.
- **GUI**: avatar de la IA en la barra y en grande en el chat, que cambia con
  lo que hace; tu avatar junto a tus mensajes; Ajustes → Avatares animados.
  En el APK ya se pueden elegir archivos desde la página.
- **TUI**: carita animada por estado en la barra del chat, `/avatar grande`
  dibuja el clip con bloques de color y `/avatar` crea, importa, exporta y
  elige avatares.
- Guía: `guias/08-avatares.md`.

Novedades de la 1.6.0: **la IA trabaja sola**.

- **Tareas programadas**: pídele algo para más tarde o que se repita («cada
  día laborable a las 8…», «cada 6 horas mira el precio de…», «el viernes a
  las 18:00…») y lo hace sola, en la carpeta del proyecto, sin escribir en
  tu chat. Admite cron, intervalos, una sola vez y **vigilar carpetas**
  (se ejecuta cuando aparecen o cambian archivos). Se ven y controlan en
  Ajustes → Tareas programadas, con `/tareas` en la TUI y con
  `infinito tareas` (sin interfaz, para tenerlas siempre en marcha).
- **Avisos**: notificación del sistema (Windows, Linux, Termux:API) y en la
  GUI, y al móvil por ntfy, Telegram, Discord, Slack, webhook o correo.
- **Subagentes**: reparte trabajo entre otros agentes con su propio contexto
  (en paralelo si no pide permisos), y **plan** de trabajo que va marcando.
- **Navegador de verdad**: Chrome, Edge o Chromium sin ventana para webs con
  JavaScript, iniciar sesión, pulsar, rellenar formularios, capturas y PDF.
- **Correo**: leer, buscar y guardar adjuntos (IMAP) y enviar con adjuntos
  (SMTP). Gmail, Outlook, Yahoo, iCloud… se configuran solos.
- **Secretos**: guarda claves y contraseñas aparte; la IA nunca ve los
  valores y se tapan si aparecen en una salida.
- **Documentos**: lee PDF, Word, Excel, PowerPoint, OpenDocument, EPUB y RTF;
  crea Word, Excel, PDF y HTML. Sin programas externos.
- Y además: sacar datos de webs con selectores CSS o tablas, comprimir y
  descomprimir zip/tar.gz, ejecutar código (Python, JavaScript, bash,
  PowerShell, Go), git, portapapeles, esperar a webs/puertos/archivos,
  vídeo con IA, transcribir audio, mirar imágenes (OCR) y memoria general
  para todos los proyectos.
- Guía: `guias/07-automatizacion.md`.

Novedades de la 1.5.0:

- **Instalador MSI para Windows** (`infinito-win-x64.msi`). Instala Infinito
  completo (con FreeLLMAPI y Node.js dentro, sin internet) en
  `Archivos de programa\Infinito` con un asistente en español, y añade:
  - en el menú Inicio, una carpeta Infinito con «Infinito» (te deja elegir),
    «Infinito (GUI)» e «Infinito (TUI)»;
  - un acceso directo en el escritorio (se puede quitar en el asistente);
  - el comando `infinito` en cualquier terminal (cmd, PowerShell).
- Se desinstala desde Configuración → Aplicaciones, y al instalar una versión
  nueva sustituye a la anterior sola. Tus chats y tu configuración no se
  borran al desinstalar ni al actualizar.
- Windows puede avisar con SmartScreen porque el instalador no está firmado:
  «Más información» → «Ejecutar de todas formas».
- Cada release prueba el MSI en Windows (instalar, reinstalar y desinstalar)
  antes de publicarse.

Arreglos de la 1.4.0.e:

- **FreeLLMAPI actualizado a su versión más reciente** (4 de diciembre,
  tras la 0.16.64 de escritorio). Trae arreglos en el reparto entre
  proveedores (los fallos de una clave ya no castigan al modelo entero),
  en el estado de `/v1/providers`, en los streams de Puter que se cortaban a
  los 90 s, en los proveedores propios sin clave que impedían arrancar el
  servidor y en la generación de imágenes (`response_format` y edición de
  imágenes).

Arreglos de la 1.4.0.d:

- **La IA ya no se detiene cada 24 pasos a preguntar si sigue.** Ahora
  trabaja hasta terminar lo que le has pedido. Puedes pararla en cualquier
  momento con «Detener» (GUI) o Esc (TUI).
- Para que no se quede dando vueltas, se para sola si repite exactamente la
  misma acción 4 veces seguidas y te dice cuál era.
- Quien quiera un tope puede poner `"agent_max_pasos"` en la configuración
  (sin poner o 0 = sin tope).

Arreglos de la 1.4.0.c:

- **FreeLLMAPI usa todos los proveedores gratuitos que no piden clave.**
  Hasta ahora FreeLLMAPI solo activaba él mismo algunos, y solo en una
  instalación nueva con internet; en instalaciones anteriores o si la primera
  sincronización fallaba, el chat se quedaba con muy pocos modelos. Ahora
  Infinito activa al arrancar todos los proveedores sin clave que trae
  FreeLLMAPI (Kilo, OVH AI Endpoints, AI Horde, Halx, Tanod, AISense,
  ClassifierDev y los buscadores web Keenable y Parallel), también en
  instalaciones que ya existían y los que lleguen en versiones futuras. Sus
  modelos llegan con el catálogo de FreeLLMAPI en cuanto hay internet.
- Si quitas uno en el panel de FreeLLMAPI, Infinito no lo vuelve a activar.
- Para tener todavía más modelos puedes seguir añadiendo claves gratuitas
  (Groq, Gemini, OpenRouter...) en el panel de FreeLLMAPI.

Arreglos de la 1.4.0.b:

- **La app ya no se cierra con «SIGSYS: bad system call»** en móviles con
  Android 11 o anterior (por ejemplo muchos Huawei). El programa de dentro del
  APK y el de Termux se compilan ahora para Android, que evita las llamadas al
  sistema que esos móviles bloquean.
- **FreeLLMAPI ya no falla con «address already in use» (puerto 3001)**. Si al
  volver a abrir la app o cambiar entre GUI y TUI seguía en marcha el
  FreeLLMAPI anterior, Infinito lanzaba otro y fallaba. Ahora reutiliza el que
  ya está funcionando, y al cerrar espera a que FreeLLMAPI se cierre del todo.
- **FreeLLMAPI se configura solo**: ya no pide el código de configuración
  inicial ni crear una cuenta para su panel; Infinito deja la cuenta hecha y
  el panel entra directamente desde el propio equipo.

Arreglos de la 1.4.0.a:

- **El APK vuelve a llevar FreeLLMAPI dentro.** Desde la 1.3.0.a, al compilar
  el APK se "limpiaba" el programa y se perdía el paquete con Node y
  FreeLLMAPI (el APK pesaba 4 MB en lugar de unos 60). Ahora el APK lo
  conserva y arranca FreeLLMAPI en el propio móvil, sin instalar nada aparte.
- Cada release comprueba que el APK lleva FreeLLMAPI; si faltase, el release
  falla en lugar de publicarse.

Novedades de la 1.4.0:

- **Más herramientas para la IA**: buscar texto dentro de los archivos
  (`search_files`) y archivos por nombre (`find_files`), copiar y mover,
  llamar a APIs con cualquier método, cabeceras y JSON (`http_request`),
  ver el sistema y los programas instalados (`system_info`), dejar
  programas en marcha como un servidor web (`start_process`,
  `process_output`, `stop_process`), crear imágenes y voz dentro del
  proyecto y una **memoria por proyecto** (`remember`) que la IA lee al
  empezar cada conversación.
- **Base de conocimiento (RAG) local**: la IA consulta guías incluidas sobre
  cómo crear herramientas nuevas (formato, plantillas en Python, Node.js,
  shell y PowerShell, ejemplos completos, errores típicos y notas de cada
  sistema), además de lo que tú o ella guardéis. Funciona sin internet.
- **La IA crea sus propias herramientas**: cuando le falta algo que va a
  necesitar más veces, consulta la base de conocimiento, escribe la
  herramienta, la prueba y desde ese momento la tiene en todas las
  conversaciones. Crear y usar una herramienta propia pide permiso (la
  tarjeta enseña el código). Las ves y borras en Ajustes (GUI) o con
  `/herramientas` (TUI).
- Las tarjetas de permiso enseñan más detalle (el código o los argumentos).
- Nueva guía «Herramientas de la IA y base de conocimiento».

Arreglos de la 1.3.0.a:

- **El APK ya funciona en móviles nuevos** (por ejemplo con Snapdragon 7 Gen y
  Android 15 o posterior) que usan páginas de memoria de 16 KB. La librería de
  la terminal que lleva el APK estaba preparada solo para páginas de 4 KB y la
  app no podía arrancar. Ahora se compila alineada a 16 KB y cada versión se
  prueba también en un emulador con páginas de 16 KB.

Novedades de la 1.3.0:

- El chat elige el modelo por **nivel de razonamiento** de forma predeterminada:
  bajo (modelos rápidos, `auto:fast`), medio (equilibrado, `auto:balanced`, el
  nivel inicial) o alto (los más inteligentes, `auto:smart`). También se envía
  `reasoning_effort` a FreeLLMAPI; si un modelo no lo admite, se repite sin él.
- Se cambia en la GUI desde el selector de modelo y en la TUI con el botón 🧠,
  la pestaña Modelos o `/razonamiento bajo|medio|alto`. Si eliges un modelo
  concreto se respeta y solo cambia cuánto piensa.

- **La IA tiene su propio ordenador**: en el chat puede ejecutar comandos, crear, leer y editar archivos, buscar en internet, leer páginas web y descargar archivos. Antes de ejecutar un comando o borrar algo te pide permiso (Permitir, Permitir siempre o No).
- **Gestor de proyectos**: cada proyecto tiene su conversación y su carpeta de trabajo (`InfinitoPC/<proyecto>`). Nueva pestaña Proyectos en la GUI y en la TUI, con los archivos que ha creado la IA. Tu conversación anterior sigue en el proyecto General.
- En Ajustes puedes apagar el ordenador de la IA (solo chat) o dejar que no pida permiso. En la TUI: `/proyecto NOMBRE` y `/agente si|no`.
- Nueva guía «El ordenador de la IA y los proyectos».

## Qué descargar

| Sistema | Versión completa (offline) | Versión ligera |
| --- | --- | --- |
| **Android (app)** | `infinito-android-arm64.apk` | |
| Windows x64 | `infinito-win-x64.exe` | `infinito-win-x64-ligero.exe` |
| Linux x64 | `infinito-linux-x64` | `infinito-linux-x64-ligero` |
| Linux ARM64 | `infinito-linux-arm64` | `infinito-linux-arm64-ligero` |
| Android (Termux) | `infinito-android-termux-arm64` | `infinito-android-termux-arm64-ligero` |

- **Completa**: lleva dentro Node.js y FreeLLMAPI. La primera vez se
  instalan y arrancan solos, sin conexión.
- **Ligera**: solo Infinito (unos 10 MB), para usar un FreeLLMAPI que ya
  tengas (cambia la URL en Ajustes).

**Android, lo más fácil**: descarga `infinito-android-arm64.apk` en el móvil
y ábrelo (Android te pedirá permitir instalar apps de esta fuente). Al abrirla
eliges la app visual o la terminal: no hace falta Termux. Necesita unos 2 GB
libres. No está en Google Play.

En Linux y Termux: `chmod +x infinito-*` y ejecútalo. En Windows, ábrelo
desde Windows Terminal. Comprueba la descarga con `SHA256SUMS.txt`.

El soporte de Android es experimental, igual que en los propios repos.
