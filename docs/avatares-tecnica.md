# Infinito Avatares · Documentación técnica

Versión 1.9.0. Código: `avatar.go`, `avatar_anim.go`, `tui_avatar.go`,
`gui.go` (rutas de avatares), `gui/index.html` (editor y avatar vivo),
`android/` (sabor `avatares`).

## 1. El formato de Meta Muse (investigación)

- Muse guarda el avatar como una **imagen fija WebP** y un **clip MP4 H.264
  por estado**, cuadrado (720×720), de 5–8 s, en bucle; con variantes
  oscuras opcionales. Estados: `waking`, `idle`, `connecting`, `working`,
  `waiting_for_subagents`, `making_something`, `milestone_level_up`.
  Respaldos: `connecting`→`idle`, `waiting_for_subagents`→`working`; un
  estado sin clip usa `idle` y, si no, la imagen.
- No hay exportación oficial. Los paquetes de la comunidad son la imagen y
  los `.mp4` descargados (`avatar.webp`, `animations/idle.mp4`…).
- Las videollamadas («Muse Realtime Avatar») las genera en directo un modelo
  de difusión (448×768, 25 fps) en los servidores de Meta: no se reproducen.
- Fuentes en `guias/08-avatares.md`.

## 2. Paquete en disco

`<config>/avatares/<id>/`:

```
avatar.json
avatar.png | avatar.webp
animations/<estado-con-guiones>.(mp4|gif|webm…)
animations/<estado>-dark.<ext>
```

```json
{"format":"muse-avatar","version":1,"id":"mi-avatar","name":"Mi avatar",
 "still":"avatar.png","states":{"idle":"animations/idle.mp4"},
 "dark":{"idle":"animations/idle-dark.mp4"},"source":"creado en local (sin IA)",
 "created":"2026-12-14T07:00:00Z"}
```

`rev` (no se guarda) es la fecha de `avatar.json` y se añade a las URL para
no usar clips viejos de la caché. El avatar de la IA y el del usuario se
guardan en `config.json` (`avatar_ia`, `avatar_usuario`).

## 3. Importar (`importPack`)

- Agrupa los archivos por carpeta (saltando `animations/`, `states/`,
  `clips/`…): un grupo = un avatar. Ignora `__MACOSX` y ocultos.
- Con `avatar.json` (`format: muse-avatar`) se respeta el manifiesto. Si no,
  `statesFromName` reconoce los estados por palabras del nombre (también
  combinados: `idle-and-connecting`, `working-and-waiting`; `dark`).
  Imagen fija: la que se llame avatar/main/still/portrait; si no hay, el
  primer fotograma del clip idle. Un clip sin nombre de estado hace de `idle`.
- Límites: 200 MB por archivo, 1 GB en total. Rutas limpiadas
  (`AvatarFile` nunca sale de la carpeta del avatar).

## 4. Crear y animar sin IA (`avatar_anim.go`)

1. Decodifica PNG/JPEG/GIF/WebP (`golang.org/x/image/webp`) y recorta un
   cuadrado (en retratos, centrado algo arriba).
2. Difumina los bordes (`featherEdges`) y toma como fondo la mediana del
   borde superior y laterales (`borderColor`).
3. Para cada estado, `motions[estado]` da la duración del clip y
   `expressionAt` (o `customExpression` en los estados propios) los ojos y la
   boca en cada instante: parpadear (idle), abrir los ojos y sonreír
   (waking), mover los labios (working, making), abrir la boca de alegría
   (milestone). Solo se anima la propia imagen: desde la 1.13.0.b no se dibuja
   ningún adorno (ni estrellas, ni confeti, ni corazones, ni tintes; a la IA
   se le pide lo mismo con `noEffects`) y desde la 1.13.0.c el encuadre no se
   mueve (ni zoom, ni giros, ni desplazamientos, ni fundidos).
   Desde la 1.14.0 también se anima el cuerpo (`avatar_body.go`): `bodyAt`
   / `customBody` dan respiración, asentir, inclinar la cabeza y vaivén de
   hombros, y `bodyWarp` deforma la imagen por dentro alrededor del cuello y
   el pecho (con la cara marcada; sin ella supone un retrato centrado). Los
   bordes del fotograma no se mueven nunca.
   Desde la 1.14.0.a solo se mueve el personaje (`avatar_mask.go`):
   `figureMask` separa personaje y fondo sin IA (semillas en cara/cuello y
   en los bordes lejos del personaje; histogramas de color 20³ y de textura
   con una forma de retrato como prior, tres pasadas a 160 px; apertura
   morfológica para quitar halos finos, se queda lo unido a la cara, rescata
   piezas sueltas muy probables a menos de una distancia entre ojos
   (adornos del pelo, borlas) y rellena huecos rodeados de personaje de hasta
   el 5 % de la imagen; filtro guiado a resolución completa para ajustar el
   contorno). Si la imagen trae transparencia por dentro se usa su alfa; si
   el resultado no es creíble, una silueta de retrato estándar. `backPlate`
   reconstruye el fondo sin el personaje (push-pull) y `bodyField.warp`
   compone: personaje movido sobre el fondo quieto. Al respirar suben
   hombros y pecho como un bloque (la cabeza un 60 %) y de cintura para
   abajo no se mueve nada. La silueta se calcula una vez por imagen
   (`cachedBodyField`). La GUI la pide en `/app/avatar-body/<id>?s=256`
   (fondo arriba, silueta abajo) y `lfField`/`lfBody` hacen lo mismo en
   vivo. `TestFigureMaskFollowsOutline` y `TestBreathingKeepsBackgroundStill`
   lo comprueban.
   `TestAnimationsAddNoEffects`, `TestAnimationsKeepFrameStill` y
   `TestAnimationsMoveBody` lo comprueban. `renderFrame` escala la imagen al tamaño del clip con
   muestreo bilineal (RGBA premultiplicado).
4. Codifica:
   - **MP4**: `ffmpeg -f rawvideo -pix_fmt rgba … -c:v libx264 -pix_fmt yuv420p
     -movflags +faststart`, 480×480 a 25 fps (`ffmpegPath`, `INFINITO_FFMPEG`). Orden de búsqueda:
     `INFINITO_FFMPEG`, el ffmpeg del PATH (no en la app de Android) y el
     incluido en el paquete de Android (`<datos>/runtime/termux/usr/bin/ffmpeg`,
     de Termux con todas sus bibliotecas; se ejecuta con el `LD_LIBRARY_PATH`
     del paquete, `ffmpegCommand`). `scripts/prune-termux.sh` quita lo que
     ffmpeg no enlaza (libLLVM, Vulkan por software, `.a`).
   - **GIF**: paleta de 256 colores por corte de mediana sobre todos los
     fotogramas, tabla de 15 bits y sin tramado (para que no «hierva»),
     320×320 a 15 fps.

## 5. IA opcional

- Solo si se pide (`ai=1`). `ensureFreeLLMAPI` instala el paquete (si
  falta) y arranca FreeLLMAPI; en el editor no se arranca al abrir.
- `aiEditImage`: `POST /v1/images/generations` con `image` en `data:` base64
  (edición de imagen de FreeLLMAPI) para las poses de `working`,
  `making_something` y `milestone_level_up`, y para el estilo. Si una pose
  falla se anima la imagen original y se devuelve una nota.
- No se usa `/v1/videos/generations` porque su campo `image` necesita una URL
  https pública.

## 6. API (GUI)

| Ruta | Uso |
| --- | --- |
| `GET /app/api/avatars` | Lista, `bot`, `user`, `ffmpeg`, estados y respaldos |
| `POST /app/api/avatar` | `what`: `use` (`who` bot/user), `rename`, `delete`, `export`, `model3d` (`kind` vacío = crearlo si falta, `rebuild` = rehacerlo, `save` = copia en Archivos → `exported`), `reanimate` (`kind` = estado o vacío, `level` = formato, `answer: "ia"`), `removeclip` (`kind`, `files` = oscuro), `face` (`face` = `{lx,ly,rx,ry,mx,my}` en fracciones del cuadrado, o vacío para detectar), `voice` (`on`, `name`) |
| `POST /app/api/speak` | `{text}` → audio: desde la 1.15.0, WAV de la voz local (Piper con sherpa-onnx, ver `voice_local.go`) y, de reserva o si `voz_motor` es `freellmapi`, MP3 de FreeLLMAPI (`/v1/audio/speech`, `voice` de la configuración); limpia Markdown, código y enlaces y corta a ~1200 caracteres |
| `POST /app/upload/avatar` (multipart) | `mode`: `import`, `create` (`name`, `format`, `ai`, `style`, `use`), `clip` (`id`, `state`, `dark`), `still` (`id`) |
| `GET /app/avatars/<id>/<archivo>` | Archivos del avatar (CSP `sandbox`, `nosniff`) |

## 7. La app de avatares

- **Escritorio**: el mismo binario completo con otro nombre
  (`infinito-avatares-*`, copiado en `scripts/build-pack.sh`). Si el nombre
  contiene «avatar» y no hay argumentos (o solo `--no-open`), `main.go` llama
  a `runAvatarEditor`: la GUI con `Editor=true`, en el puerto de la GUI + 1
  (o `INFINITO_GUI_PORT`), sin arrancar FreeLLMAPI ni el planificador.
  También `infinito avatares`. El MSI añade el acceso «Infinito Avatares».
- **Android**: sabor `avatares` (`app.infinito.avatares`), mismo
  `libinfinito.so` con el paquete de FreeLLMAPI. `BuildConfig.AVATAR_EDITOR`
  hace que `InfinitoService` ejecute `infinito avatares --no-open` con
  `INFINITO_GUI_PORT=8687` e `INFINITO_FREELLMAPI_PORT=3002` (para convivir
  con la app principal), y `GuiActivity` es el lanzador y carga
  `…/app/#t=…&editor=1`.
- **Página**: con `editor=1` (o `state.editor`), `body.editor` oculta todo
  menos «Avatares» e «Inicio».
- **TUI** (app principal): carita por estado y `/avatar grande` (medios
  bloques con color real; GIF con `image/gif`, MP4 con ffmpeg).

## 8. Pruebas

- `go test ./...`: `TestStatesFromName`, `TestImportCommunityPacks`,
  `TestCreateExportImport` (GIF y MP4), `TestAvatarEditor`,
  `TestAvatarFileStaysInside`.
- `scripts/smoke-test.sh`: el binario `infinito-avatares-*` completo abre el
  editor y crea un avatar (Linux y Windows).
- `scripts/apk-avatares-test.sh` (emulador API 30 y 35/16 KB): abre el APK,
  comprueba `editor:true`, crea, exporta y rehace un avatar.

## Versiones

El número de la release es la versión de Infinito (`version` en main.go).
Infinito Avatares tiene la suya en `avatarVersion` (avatar.go):

- Si en una release cambia algo de los avatares, `avatarVersion` pasa a ser
  la versión de esa release con una letra: 1.9.0 → **1.9.0.a**; en la 1.10.0,
  1.10.0.a; si vuelve a cambiar en un arreglo, la letra siguiente.
- Si no cambia, se deja igual: la release lleva una copia de la misma app.

La muestran `infinito-avatares version`, el editor (`/app/api/state`
devuelve `version` = avatarVersion en modo editor y `avatar_version` siempre)
y el `versionName` del APK de avatares, que Gradle lee de avatar.go.

## Icono

El icono de Infinito Avatares es el rostro de una imagen que eligió Joseba,
en un disco con borde rojo y halo blanco sobre el fondo oscuro de Infinito:

- Android: `android/app/src/avatares/res/drawable-nodpi/ic_fg.png` (primer
  plano del icono adaptativo, 432 px, dentro de la zona segura).
- Windows: `installer/avatares.ico` (acceso «Infinito Avatares» del MSI;
  `build-msi.sh` lo pasa como `IconAv`).
- Editor web: `gui/avatares-icono.png`, servido en `/app/avatares-icono.png`
  como favicon cuando se abre en modo editor.

## Estados propios (escenas y estados de ánimo)

`avatar_custom.go`. En `avatar.json` van en `custom_states` (campo extra; un
lector de Muse lo ignora): `id`, `name`, `kind` (animo, sentimiento,
situacion, escena), `description`, `action` (prompt con la acción a representar), `motion`, `triggers`, `clip`
(`animations/x-<id>.<mp4|gif>`) y `pose` (`poses/<id>.png`, la imagen de la
IA). Su nombre de estado es `x-<id>`; `Avatar.Clip("x-<id>")` lo resuelve.

- Movimientos en `customMotions` (duración y expresión de ojos y boca en
  `customExpression`; sin adornos ni movimientos de cámara). `guessMotion` elige por palabras de la descripción.
- `GenerateCustomState` crea o rehace; con IA pide la pose a FreeLLMAPI
  (`/images/generations` con `image`) con `customPrompt` (tipo + descripción + acción); sin IA reutiliza la
  pose guardada si la hay. `RemoveCustomState` borra el estado y sus archivos.
- API: `POST /app/api/avatar` con `what: "custom"` (`custom: {id, name, kind,
  description, action, motion, triggers}`, `level` = formato, `answer: "ia"`) y
  `what: "delcustom"` (`kind` = id). `GET avatars` devuelve `motions` y `kinds`.
- GUI: `avMood` busca las palabras clave en el último mensaje y la respuesta;
  si encaja, `avOnce("x-<id>")` en lugar de `milestone_level_up`.

## Cara: parpadeo, labios y voz (1.12.0)

- **Detección** (`avatar_face.go`): copia de pigo v1.5.1 (MIT) en
  `third_party/pigo`, con sus cascadas `facefinder` y `puploc` embebidas
  (~1,5 MB). `detectFace` busca la cara en el cuadrado de `squareBase` (512
  px, en grises), toma la mejor detección (Q·escala, Q ≥ 4), localiza las
  pupilas con puploc (si caen donde se esperan; si no, por proporciones) y
  pone la boca a una distancia entre ojos por debajo, afinada con
  `mouthLine` (la banda de filas más oscura). Arreglos en la copia de
  puploc: perturbaciones deterministas y mediana sobre las detecciones
  reales (el original ordenaba todo el búfer y devolvía 0,0).
- Los puntos se guardan en `avatar.json` como `face` (`lx`, `ly`, `rx`, `ry`,
  `mx`, `my` en fracciones, `source` `detectada`/`manual`) y viajan en el
  paquete exportado. Los manuales no se pisan al rehacer.
- **Deformación** (`faceFrame`), antes de la transformación de cada
  fotograma: `blinkEye` estira hacia abajo la piel del párpado superior
  (conserva textura y maquillaje), la oscurece un poco y dibuja la línea de
  las pestañas; `openMouth` baja el labio inferior y la mandíbula, sube un
  poco el superior y pinta el hueco (con dientes si se abre mucho).
- **Expresiones**: `expressionAt(estado, t, dur)` (parpadeos en todos,
  sílabas en `working` y `making_something`, boca abierta en
  `milestone_level_up`, abrir los ojos en `waking`) y
  `customExpression(movimiento, t, dur)` para los estados propios. Con poses
  de IA se detecta la cara en cada pose.
- **En vivo** (`gui/index.html`, `lf*`): la misma deformación en JavaScript
  sobre la imagen fija (256 px) en un `<canvas>`. Al hablar, el audio de
  `/app/api/speak` pasa por un `AnalyserNode` (RMS → apertura de la boca),
  parpadeos al azar cada 2–6 s, y el cuerpo respira y la cabeza acompaña
  al habla (`lfBody`, la misma deformación que `bodyWarp`); el encuadre no se
  mueve. Sin audio de
  FreeLLMAPI usa `speechSynthesis` con un ritmo de sílabas simulado.
- **Configuración**: `avatar_sin_voz` (la voz está activada por defecto) y
  `avatar_voz` (alloy, ash, coral, echo, fable, nova, onyx, sage, shimmer o
  vacío = la del proveedor).
- Pruebas: `avatar_face_test.go` (detección sobre `testdata/cara.jpg`,
  parpadeo y boca cambian la imagen, expresiones, limpieza del texto).

## Modelo 3D GLB (1.15.0)

`avatar_3d.go`, `BuildAvatarGLB(imagen, cara, nombre)`: en local, sin IA
(FreeLLMAPI no crea modelos 3D) y sin dependencias (escritor GLB propio).

1. **Imagen entera**: `padSquare` centra la imagen completa en un cuadrado
   (márgenes = borde repetido) en vez de recortarla como `squareBase`; las
   marcas de la cara se pasan del cuadrado de `squareBase` a este. Al crear
   el avatar (y al cambiar la imagen) se guarda `original.jpg`/`.png`
   (≤ 1600 px, campo `original`) porque la imagen fija va recortada;
   `modelSource` la usa y, si falta (avatares anteriores), la imagen fija.
   Silueta: `figureMask` a 384 px.
2. **Volumen con proporciones**: `localRadius` da la media anchura `r` de
   la parte a la que pertenece cada punto (círculos máximos pintados desde
   la cresta de la distancia, a 128 px) y la sección es una elipse
   `k·√(t(2r−t))` con `t` = distancia al borde: `k` = 1 en lo estrecho
   (brazos, cuello: redondos) y 0,55 delante / 0,45 detrás en lo ancho
   (torso: la mitad de profundo que de ancho), según `r` frente a la
   distancia entre pupilas `d`. Cabeza: elipsoide humano (`headHalfW` 1,25 d,
   `headHalfH` 1,85 d, delante 1,55 d, detrás 1,6 d, centro 0,2 d sobre los
   ojos, mandíbula más estrecha) unido con `smoothUnion`. `faceRelief`:
   nariz 0,38 d, cuencas 0,14 d, cejas, labios y barbilla, solo delante.
3. **Malla**: rejilla 192×192; entran los triángulos con sus tres vértices
   dentro; los vértices del contorno se mueven a la isolínea 0,5 de la
   silueta; delante + detrás + una banda que une las aristas del contorno
   (sólido cerrado: cada arista en dos triángulos). Normales por vértice y
   tangentes (u → +X; `w = −1` en la espalda).
4. **Texturas**: color = la imagen a 1024 px (JPEG 90); `normalTexture` =
   detalle de la luminancia (pasa-altos) en 512 px (PNG); espalda = colores
   del personaje muy suavizados con el color del pelo en la cabeza (512 px).
5. **Tamaño real** (`realScale`): metros con la cabeza de 0,235 m
   (= 2·`headHalfH`·d), entre 0,15 y 2,2 m de alto (sin cara, 1 m),
   centrado en X y apoyado en y = 0.
6. **GLB**: glTF 2.0, Y arriba, el personaje mira a +Z; dos
   primitivas (material «Foto» con `baseColorTexture` + `normalTexture`, y
   «Espalda»), vistas alineadas a 4 bytes, `min`/`max` en POSITION. Pasa el
   validador oficial de Khronos sin errores ni avisos. ~2–3 MB.

En el paquete: `modelo.glb` y `model` en avatar.json. Se crea al crear el
avatar, se rehace al cambiar la imagen o marcar la cara a mano, va en el
`.zip` exportado y se conserva al importar (un `.glb` suelto también).
`AvatarModel3D(id, rebuild, save)` lo usan la GUI (`what: "model3d"`) y la
TUI (`/avatar 3d ID [rehacer]`). Visor de la GUI (`glbViewer`): WebGL 1 sin
librerías (la app funciona sin internet), lee nuestro GLB, gira solo y con
el dedo. En Android `mimeOf` da `model/gltf-binary` al guardarlo.

Prueba: `TestAvatarGLB` (cabecera y trozos, vistas dentro del búfer,
índices válidos, sólido cerrado, texturas y materiales, y medidas de una
cabeza humana apoyada en el suelo).

## Flujo con candidatas y piezas (1.16.0, `avatar_flow.go`)

1. `AvatarCandidates(ref, prompt)`: con `prompt`, 4 llamadas a `aiImage`
   (motor elegido: FreeLLMAPI o IA local, `ia_local.go`) con la petición sin
   tocar; con referencia va por `/images/edits` (multipart, API de OpenAI)
   en los motores locales y por `/images/generations` con el campo `image`
   en FreeLLMAPI. Sin `prompt` (o si la IA no responde y hay referencia),
   `localCandidates`: tal cual, primer plano y busto (cara de pigo pasada a
   píxeles del original, recorte que no sale de la imagen) y recortada sobre
   blanco (`figureMask`). Se guardan en `<config>/avatares-candidatas/<id>/`
   (`candidatas.json`, `1..4.png`, `referencia`), se borran al elegir o a las
   24 h. Nada toca la configuración hasta `ChooseCandidate`.
2. `ChooseCandidate` → `newAvatarBase`: `avatar.png`, `original`, cara y la
   lista `pieces` (`piecePlan`). Tarda menos de un segundo; el avatar ya se
   puede usar (la GUI cae a la imagen fija si falta un clip).
3. `StartPieces` → `runPieces` en segundo plano, una pieza cada vez, por
   orden de utilidad: `image:alpha|dark|keyed`, `clip:idle`, `pose:*` (si se
   pidieron poses de IA), el resto de `clip:*`, `dark:*`, `model3d`. Cada
   cambio de estado se guarda con `updateAvatar` (cerrojo por avatar y
   `avatar.json` escrito aparte y renombrado), así la GUI lo ve al momento.
   Fallo → reintento automático (`pieceAutoTries` = 3, pausa creciente);
   después queda `fallida` y `RetryPiece(id, pieza)` la vuelve a poner en
   cola (vacío = todas las fallidas y omitidas). Una pose nueva pone en cola
   los clips de su estado. `resumePieces` retoma al abrir la GUI.
4. `keyed:*` y `rgba:*` nacen `omitida` con motivo `onDemand`: la app no los
   reproduce y en el móvil gastan batería; `CompleteForEditing` los genera.
5. Variantes sin IA: `cutout` (personaje con alfa premultiplicado),
   `composeOver` (sobre `darkBG` #121316 o `keyedBG` #00B140) y
   `renderLayerClip`/`warpLayer` (los mismos movimientos de cara y cuerpo que
   `renderClip`, solo el personaje). `rgba`: WebM VP9 `yuva420p` si ffmpeg
   tiene libvpx-vp9, si no APNG.
6. Exportar (`writePackZip`): solo archivos que existen (`packEntries`),
   `avatar.json`, `manifest.json` (`complete`, `missing`, `editing_variants`,
   `omitted`, cada pieza con tamaño y SHA-256), `README.txt` y `SHA256SUMS`;
   `verifyPackZip` reabre el ZIP y comprueba cada suma antes de guardarlo.
   Incompleto → `avatar-<id>-incompleto.zip`. Importar un paquete con
   `avatar.json` en la raíz lo trata como un solo avatar (aunque tenga
   subcarpetas) y deja pendientes las piezas que falten.

Nuevos campos de `avatar.json`: `pieces`, `images`, `keyed`, `rgba`, `poses`.
API: `/app/upload/avatar` con `mode=candidates` (+`prompt`), `GET
/app/avatar-cand/<id>/<n>`, `avatar` con `what` = `choose` (id, kind = n,
name, who, answer=ia), `retry` (kind = pieza o vacío), `complete`;
`avatars` devuelve `running` (avatares con piezas en marcha).
Pruebas: `avatar_flow_test.go` (candidatas, piezas, reintentos, manifiesto
incompleto y verificación, IA local simulada con un servidor OpenAI que
comprueba que la petición llega sin cambios, descarga con reanudación y
SHA-256) e `ia_local_e2e_test.go` (motores y modelos de verdad, con
`INFINITO_IA_LOCAL_E2E`).
