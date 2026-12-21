# Avatares animados (formato Meta Muse)

Desde la 1.7.0 la IA (y tú, si quieres) puede tener un **avatar animado** que
cambia según lo que está haciendo, como el de Muse, el asistente de Meta.

## Cómo lo hace Meta

En la app Muse de Meta eliges una imagen de referencia (una foto, un dibujo,
un animal…), Muse te propone versiones y, al elegir una, **prepara solo la
versión animada**. El avatar se guarda como:

- una **imagen fija** en WebP (la «foto de perfil»);
- un **clip de vídeo por estado**, en **MP4 H.264**, cuadrado (720×720),
  de 5 a 8 segundos, que se repite en bucle;
- a veces **variantes oscuras** para el modo noche.

Los estados que usa Muse son:

| Estado | Cuándo |
| --- | --- |
| `waking` | al abrir, una vez |
| `idle` | en reposo |
| `connecting` | conectando (usa el clip de `idle`) |
| `working` | pensando la respuesta |
| `waiting_for_subagents` | esperando a sus ayudantes (usa el de `working`) |
| `making_something` | creando un archivo, una imagen… |
| `milestone_level_up` | al terminar algo, una vez |

Si falta el clip de un estado se usa otro (como hace Muse), y si no hay
ninguno, la imagen fija. Meta no publica una función para exportar el
avatar: los paquetes que circulan (por ejemplo en GitHub) son la imagen
`.webp` y los `.mp4` descargados de la app, con nombres como `idle.mp4`,
`making-something.mp4`, `milestone.mp4` o `idle-and-connecting.mp4`.

Las videollamadas de Muse («Muse Realtime Avatar») son otra cosa: un modelo
de IA genera el vídeo en directo (448×768, 25 fps) a partir de la imagen y la
voz. Eso no se puede exportar ni hacer sin los servidores de Meta, así que
Infinito usa los clips por estado.

## El formato de Infinito («paquete Muse»)

Cada avatar es una carpeta (`<configuración>/infinito/avatares/<id>/`) o un
`.zip` exportado con:

```
avatar.json              manifiesto (format: "muse-avatar")
avatar.webp | .png       imagen fija
animations/idle.mp4      un clip por estado (.mp4, .webm, .gif…)
animations/working.mp4
animations/making-something.mp4
animations/milestone-level-up.mp4
animations/idle-dark.mp4 variantes oscuras (opcional)
```

`avatar.json`:

```json
{
  "format": "muse-avatar",
  "version": 1,
  "name": "Mi avatar",
  "still": "avatar.webp",
  "states": { "idle": "animations/idle.mp4", "working": "animations/working.mp4" },
  "dark": { "idle": "animations/idle-dark.mp4" }
}
```

Al **importar** no hace falta el manifiesto: Infinito reconoce los estados por
el nombre de cada archivo (también `idle-and-connecting`, `working-and-waiting`,
`_dark`…) y un ZIP con varias carpetas de temas da un avatar por carpeta.

## Crear un avatar desde una imagen

**Sin IA (por defecto).** Infinito recorta la imagen en cuadrado y la anima en
tu equipo para que parezca viva: respira, parpadea en reposo, mueve los
labios e inclina la cabeza al pensar, asiente al crear, levanta la cabeza al
despertar y sonríe y se mece al terminar. Solo se mueve el personaje,
separado del fondo por su contorno: el fondo se queda quieto. El
encuadre no se mueve (ni zoom ni giros) y no se añaden estrellas, confeti ni
otros adornos; en los estados propios la expresión sigue la descripción. Los clips salen en **MP4 H.264 como los de Muse**
con ffmpeg (las apps de Android lo traen dentro; en Termux: `pkg install
ffmpeg`; en Windows o Linux, ffmpeg en el PATH) y si no, en **GIF animado**. No necesita internet.

**Con IA (opcional).** Solo si quieres que cambie de **postura** en cada
estado: FreeLLMAPI redibuja la misma imagen pensando, creando y celebrando
(edición de imagen de `/v1/images/generations`), y luego se anima igual. Con
«estilo» también la redibuja en ese estilo (anime 3D, pixel art…). Si la IA
falla en una pose, se usa la imagen original.

**Cuatro opciones y piezas (1.16.0).** «Crear avatar» pide una imagen de
referencia, una petición o las dos, y enseña **cuatro opciones**: con
petición las dibuja la IA elegida (FreeLLMAPI o la IA local, la petición va
tal cual); con solo la imagen, cuatro encuadres hechos en tu equipo. Nada
cambia hasta que eliges una. El avatar elegido se puede usar al momento y el
resto de **piezas** (variantes de la imagen, animaciones, modo oscuro, modelo
3D) se generan en segundo plano, con su estado en el editor y reintento por
pieza. Los clips sobre verde croma y con transparencia, que solo sirven para
editar vídeo, se hacen con «Completar para edición». El ZIP exportado lleva
`manifest.json`, `README.txt` y `SHA256SUMS`, y si falta algo se marca como
incompleto. TUI: `/avatar opciones RUTA|- [petición]`, `/avatar elegir N`,
`/avatar piezas ID`, `/avatar reintentar ID [pieza]`, `/avatar completar ID`.
IA local: `guias/11-ia-local.md`.

## Dónde se usa

- **GUI**: en Ajustes → Avatares animados creas, importas, exportas (.zip,
  también a Descargas en el APK), borras y eliges el avatar de la IA y el
  tuyo. En el chat el avatar de la IA va en la barra de arriba y en grande
  abajo a la derecha (púlsalo para esconderlo o mostrarlo). Si el sistema
  pide reducir el movimiento, se muestra la imagen fija.
- **TUI**: una carita que cambia con el estado en la barra del chat y, con
  `/avatar grande`, el propio clip dibujado con bloques de color (los GIF se
  leen directamente; los MP4 necesitan ffmpeg).

- **Editor de avatares** (1.9.0): en la GUI, Ajustes → «Abrir el editor de
  avatares», o la app aparte (ver abajo). Para cada avatar puedes ver cada
  estado, **rehacer** uno o todos (sin IA, en MP4 o GIF), rehacerlos **con
  poses de IA**, **poner un clip propio** en un estado (también la variante
  oscura), **quitar** un clip para que use el de respaldo, **cambiar la
  imagen**, renombrar, exportar y borrar.

## App aparte: Infinito Avatares (1.9.0)

Además del APK principal hay un segundo APK, `infinito-avatares-android-arm64.apk`,
que solo es el editor y generador de avatares. Lleva **el mismo binario y el
mismo FreeLLMAPI dentro** que la app principal, así que funciona igual: sin
internet para crear y animar, y con IA (FreeLLMAPI) solo si la pides. La IA no
se instala ni se arranca hasta que la usas por primera vez.

- Se instala junto a la app principal (es otra app: «Infinito Avatares») y
  pueden estar abiertas a la vez: usa sus propios puertos (8687 y 3002).
- Sus avatares son suyos. Para pasarlos a la app principal: **Exportar**
  (se guarda en Descargas/Infinito) y en la app principal **Importar** ese .zip.
- En el PC lo mismo es `infinito avatares`.

Comandos de la TUI:

```
/avatar                           lista
/avatar crear RUTA [nombre] [ia] [gif|mp4] [estilo TEXTO]
/avatar importar RUTA             .zip, carpeta o archivo
/avatar usar ID [ia|yo]
/avatar quitar [ia|yo]
/avatar exportar ID               .zip en la carpeta de archivos
/avatar 3d ID [rehacer]           modelo 3D .glb con textura en la carpeta de archivos
/avatar borrar ID
/avatar grande                    ver el clip en la barra
```

Fuentes: [Meta: Muse Realtime Avatar](https://alphasignal.ai/news/meta-s-muse-turns-any-portrait-into-a-real-time-talking-avatar),
[estados del avatar de Muse](https://github.com/mowthow-works/muse-win-gadets/issues/10),
[clips MP4 H.264 720×720 y respaldos](https://github.com/Uplift-Foundation/Orbweaver/pull/477),
[paquetes de la comunidad](https://github.com/Kaliwinki/muse-avatars),
[Muse Image API (WebP por defecto)](https://dev.meta.ai/docs/image-generation).

## Escenas y estados de ánimo propios

En el editor puedes añadir los tuyos: estados de ánimo, sentimientos,
situaciones o escenas («Alegre», «Nostalgia», «En la playa»…), con una
descripción, la acción que debe representar (un prompt: «sopla las velas de
una tarta») y palabras clave. Se animan en local (o con una pose dibujada por
la IA si eliges «Crear con IA»). En el chat, si tu mensaje o la respuesta de
la IA dicen alguna de sus palabras clave, el avatar lo reproduce al terminar.

## Más información

Manual completo y documentación técnica: `docs/avatares-usuario.md` y
`docs/avatares-tecnica.md` en el repositorio (también se publican en cada release).

## Parpadeo, labios y voz (1.12.0)

Los avatares creados desde una imagen ya **parpadean y mueven los labios**:
Infinito encuentra los ojos y la boca en la foto (sin IA) y los anima en cada
estado. Si no los encuentra, en el editor pulsa «Ojos y boca», márcalos y
«Rehacer animaciones».

La IA además **habla**: lee sus respuestas en voz alta y su avatar mueve la
boca al ritmo de la voz. Actívalo, quítalo o elige la voz en Ajustes →
Avatares animados → «Voz del avatar».
