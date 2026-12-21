# Infinito Avatares · Manual de usuario

**Infinito Avatares** es el editor y generador de avatares animados de
Infinito. Hace avatares como los de **Meta Muse**: una imagen y un clip
animado para cada estado del asistente. Funciona en **Windows, Linux y
Android**, con el mismo motor que Infinito: crea y anima **sin internet ni
IA**, y usa la IA (FreeLLMAPI, incluido) solo si tú lo pides.

Versión de este manual: 1.9.0.

## 1. Qué descargar

En [Releases](https://github.com/JosebaMuro/9000-tokens/releases):

| Sistema | Archivo |
| --- | --- |
| Android (app) | `infinito-avatares-android-arm64.apk` |
| Windows x64 | `infinito-avatares-win-x64.exe` (o el instalador `infinito-win-x64.msi`, que añade «Infinito Avatares» al menú Inicio) |
| Linux x64 | `infinito-avatares-linux-x64` |
| Linux ARM64 | `infinito-avatares-linux-arm64` |
| Android (Termux) | `infinito-avatares-android-termux-arm64` |

Las versiones «-ligero» no llevan FreeLLMAPI: crean y animan igual, pero la
opción de IA necesita un FreeLLMAPI ya instalado.

Si ya tienes Infinito instalado en el PC, también puedes abrir el editor con
`infinito avatares`, y desde la app principal en **Ajustes → Avatares
animados → Abrir el editor de avatares**.

## 2. Abrir

- **Android**: instala el APK y abre «Infinito Avatares». Es otra app distinta
  de Infinito y pueden estar abiertas a la vez.
- **Windows**: doble clic en `infinito-avatares-win-x64.exe` (se abre en el
  navegador).
- **Linux / Termux**: `chmod +x infinito-avatares-linux-x64 && ./infinito-avatares-linux-x64`.
  Con `--no-open` no abre el navegador y muestra la dirección.

## 3. Crear un avatar desde una imagen

1. Pulsa **Crear desde una imagen** y elige una foto, un dibujo, una mascota…
2. Ponle nombre y elige el formato de los clips:
   - **Automático / MP4**: vídeo H.264, como Muse (usa ffmpeg: en las apps de
     Android ya viene dentro; en el PC hace falta tenerlo instalado y en
     Termux vale `pkg install ffmpeg`).
   - **GIF**: funciona en todas partes (es lo que usa el APK).
3. **Poses distintas con IA (opcional)**: si lo activas, la IA redibuja la
   imagen pensando, creando y celebrando, y opcionalmente en un **estilo**
   (anime 3D, pixel art…). La primera vez instala y arranca FreeLLMAPI solo.
   Necesita internet y tarda unos minutos.
4. Pulsa **Crear**. La imagen se recorta en cuadrado y cobra vida: parpadea
   y mueve la boca de forma distinta en cada estado, respira, y la cabeza y
   los hombros se mueven con naturalidad. Solo se mueve el personaje: se
   separa del fondo siguiendo su contorno y el fondo se queda quieto. El
   encuadre no se mueve y no se añaden adornos.

## 4. Los estados

| Estado | Cuándo se ve en Infinito | Si falta, usa |
| --- | --- | --- |
| Despertando | Al abrir, una vez | En reposo |
| En reposo | Sin hacer nada | Imagen fija |
| Conectando | Mientras arranca FreeLLMAPI | En reposo |
| Pensando | Mientras escribe la respuesta | En reposo |
| Esperando | Esperando a sus ayudantes o a tu permiso | Pensando |
| Creando algo | Creando archivos, imágenes… | Pensando |
| ¡Hecho! | Al terminar, una vez | En reposo |

## 5. Editar

Elige un avatar de la lista. Verás el clip en grande y botones para:

- **Ver cada estado**: pulsa un estado o su miniatura.
- **Rehacer** un estado (botón ↻ de su fila) o **todos** («Rehacer
  animaciones»), en el formato elegido, sin IA.
- **Rehacer con poses de IA**.
- **Poner un clip propio** en un estado (botón +): `.mp4`, `.webm`, `.gif` o
  `.webp` animado.
- **Quitar** el clip de un estado: pasará a usar el de respaldo.
- **Cambiar la imagen** y después «Rehacer animaciones».
- **Modelo 3D (.glb)**: ver y descargar el modelo 3D del avatar (ver
  «Modelo 3D» más abajo).
- **Renombrar**, **Exportar** y **Borrar**.
- **Ojos y boca**: marca a mano el ojo izquierdo, el derecho y la boca si
  la detección automática no los encuentra o se equivoca (dibujos, perfiles,
  gafas oscuras…). «Detectar solo» vuelve a buscarlos. Después pulsa
  «Rehacer animaciones» para que los clips los usen.
- **Probar la voz**: el avatar dice una frase moviendo los labios.

## 6. Importar y exportar (formato Muse)

- **Importar**: un `.zip` o los archivos sueltos (la imagen `.webp`/`.png` y
  los clips `.mp4`). Reconoce los nombres de los paquetes de Muse que circulan
  (`idle.mp4`, `making-something.mp4`, `milestone.mp4`,
  `idle-and-connecting.mp4`, `…_dark.mp4`). Un ZIP con varias carpetas da un
  avatar por carpeta.
- **Exportar**: crea `avatar-<nombre>.zip` (en Android, en
  `Descargas/Infinito`). Para usarlo en la app principal, impórtalo allí en
  **Ajustes → Avatares animados → Importar paquete**.

## 7. Problemas frecuentes

- **«Para MP4 hace falta ffmpeg»**: elige GIF o instala ffmpeg (en las apps de Android no debería salir: ffmpeg viene incluido desde la 1.13.0 y, desde la 1.13.0.a, se instala solo al abrir la app tras actualizarla).
- **La opción de IA falla**: revisa en **Inicio** que FreeLLMAPI está en
  marcha y que tiene algún proveedor de imágenes con clave. Si falla una
  pose, se usa la imagen original y te lo dice.
- **El puerto 8687 está ocupado**: cierra la otra copia del editor.

## Escenas, situaciones, estados de ánimo y sentimientos

Además de los siete estados de Muse, cada avatar puede tener los tuyos. En el
editor, abajo del todo, está «Escenas, situaciones y estados de ánimo»:

1. Elige el **tipo**: estado de ánimo, sentimiento, situación o escena.
2. Ponle un **nombre** («Alegre», «Nostalgia», «En la playa»…) y, si quieres,
   una **descripción** de lo que quieres ver.
3. Escribe la **acción a representar** (el prompt): qué hace el avatar,
   por ejemplo «saluda con la mano mientras sonríe» o «sopla las velas de
   una tarta». En situaciones y escenas es lo principal; en estados de ánimo
   y sentimientos es opcional. Con IA se dibuja la pose haciendo esa acción.
4. El **movimiento** (la expresión de ojos y boca) se elige solo según la
   descripción (alegría, tristeza, enfado, sorpresa, calma, amor, miedo,
   orgullo, cansancio, fiesta, pensativo o escena), o lo eliges tú. Solo se
   anima la propia imagen: el encuadre no se mueve y no se añaden estrellas,
   confeti, corazones ni otros adornos.
5. Escribe las **palabras clave** que lo activan en el chat (el nombre ya
   cuenta).
6. Pulsa **Crear** (se anima en tu equipo, sin IA) o **Crear con IA** (la IA
   dibuja antes una pose con esa emoción o en esa escena; necesita internet).

Cada uno se puede rehacer, editar o borrar. Van dentro del paquete al
exportar y se recuperan al importarlo en Infinito. En el chat, cuando la IA
termina de responder, si tu mensaje o su respuesta dicen alguna de sus
palabras clave, el avatar reproduce ese estado una vez en lugar de «¡Hecho!».

## Parpadeo, labios y voz (1.12.0)

Al crear o rehacer un avatar se buscan en la imagen los **ojos y la boca**
(en tu equipo, sin IA). Con ellos los clips ya no solo se mueven: el avatar
**parpadea** de forma natural en todos los estados, **mueve los labios**
mientras piensa o crea algo, abre la boca al celebrar y sonríe al despertar.
Las escenas y estados de ánimo propios también parpadean y gesticulan según
su movimiento (sorpresa, alegría, cansancio…).

**Voz**: en Infinito, la IA lee sus respuestas en voz alta y su avatar habla
con ellas: la boca sigue el volumen del audio, parpadea al azar, respira y
mueve un poco la cabeza al hablar (el encuadre no se mueve). Se configura en Ajustes → Avatares animados → «Voz del
avatar» (activada por defecto; se puede quitar y elegir la voz). Cada
respuesta tiene además un botón de altavoz para escucharla otra vez. La voz
es la de FreeLLMAPI; si no responde, se usa la voz del sistema. En las dos
apps, «Probar la voz» del editor hace hablar al avatar elegido.

**Voz local (1.15.0)**: en las dos apps el avatar habla con una **voz Piper
en español que va dentro de la app**, sin internet ni FreeLLMAPI, y mueve los
labios igual. En Ajustes → Avatares animados se elige el **motor de voz** («En
este equipo», por defecto, o FreeLLMAPI, y el otro queda de reserva).

Si un avatar no parpadea ni mueve los labios, abre «Ojos y boca» en el
editor, márcalos y pulsa «Rehacer animaciones».

## Modelo 3D en GLB con textura realista (1.15.0)

Al crear un avatar desde una imagen, además de las animaciones se crea su
**modelo 3D** en formato **GLB** (glTF 2.0 binario, el estándar de los
modelos 3D), en el propio equipo y sin IA.

- **Cómo es**: el personaje recortado de la imagen con volumen: un cuerpo
  redondeado, la cabeza ovalada que sale hacia delante y, si tiene ojos y
  boca detectados o marcados, nariz, cuencas de los ojos, labios y barbilla.
  Por delante lleva **la propia foto como textura** (por eso se ve realista)
  y un **mapa de relieve** sacado de sus detalles (pelo, telas, arrugas) que
  hace que la luz los marque. Por detrás tiene los colores del personaje
  suavizados y el pelo en la cabeza. Es un sólido cerrado.
- **Verlo**: en el editor, botón **«Modelo 3D (.glb)»**. Se abre un visor
  que gira solo; arrástralo para girarlo tú.
- **Descargarlo**: en ese visor, **«Descargar .glb»** (en Android va a
  `Descargas/Infinito`; también queda en Archivos). Se abre en Blender, el
  Visor 3D de Windows, Android (Scene Viewer), Unity, Godot o en webs con
  three.js o `<model-viewer>`.
- **Rehacer**: si cambias la imagen o marcas a mano los ojos y la boca, el
  modelo se rehace solo. El botón «Rehacer» del visor lo vuelve a crear.
  Los avatares que ya tenías lo crean la primera vez que pulsas el botón.
- **Exportar/importar**: el `.zip` exportado lleva `modelo.glb`, y al
  importarlo se conserva. Un paquete con un `.glb` suelto también lo
  importa como modelo del avatar.
- **TUI** (app principal): `/avatar 3d ID` guarda el `.glb` en la carpeta
  de archivos; `/avatar 3d ID rehacer` lo vuelve a crear.
- **Proporciones y tamaño**: usa la imagen entera, no solo el cuadrado de
  la cara (un cuerpo entero sale con piernas). Brazos, cuello y piernas son
  casi redondos, el torso más plano y la cabeza tiene medidas humanas. El
  modelo mide lo que una persona real (la cabeza, unos 23 cm) y está de pie
  sobre el suelo: en realidad aumentada (Android, Windows) sale a tamaño
  real.
- **Límites**: sale de una sola imagen, así que los lados y la espalda se
  deducen (no se ven en la foto). Funciona mejor con retratos y personajes
  de frente.

## Crear con cuatro opciones y piezas del paquete (1.16.0)

**Crear avatar** abre un cuadro con tres cosas, todas opcionales salvo que
tiene que haber al menos una de las dos primeras:

1. **Imagen de referencia**: una foto o un dibujo.
2. **Petición**: lo que quieres, por ejemplo «Cambia tu avatar a una geisha
   con kimono rojo, estilo acuarela». Se manda **tal cual**, sin reescribirla.
3. **Quién dibuja las opciones**: FreeLLMAPI (necesita internet) o la **IA
   local** (en tu equipo, sin internet; antes hay que descargar su modelo en
   Ajustes → IA local).

Pulsa **Ver 4 opciones**. Con petición, la IA dibuja cuatro opciones
distintas; con solo una imagen y sin petición, salen cuatro encuadres hechos
en tu equipo sin IA (tal cual, primer plano, busto y recortada sobre blanco).
**Nada cambia hasta que eliges una.** «Otras 4» pide otras cuatro.

Al elegir, el avatar existe ya y **se puede usar desde el primer momento**:
mientras falte una animación se ve la de reposo o la imagen fija. El resto se
genera en segundo plano y en el editor aparece **Piezas del paquete** con el
estado de cada una: *pendiente*, *generando*, *lista*, *fallida* u
*omitida*.

- Si una pieza falla, se reintenta sola hasta tres veces. Si sigue fallando,
  pulsa ↻ junto a ella para repetir **solo esa**, o **Reintentar las
  fallidas**.
- Se hacen solas las piezas que usa la app: la imagen principal y sus
  variantes (fondo transparente, modo oscuro y verde croma), las
  animaciones de cada estado, sus versiones para el **modo oscuro** y el
  modelo 3D.
- Los clips **sobre verde croma** y **con transparencia** solo sirven para
  editar vídeo fuera de Infinito, así que no se hacen solos (en el móvil
  gastarían batería sin que los veas): pulsa **Completar para edición**.
- Si cierras la app a medias, sigue donde lo dejó al volver a abrirla.

**Exportar** comprueba qué archivos existen de verdad. Si falta algo, el ZIP
se llama `avatar-…-incompleto.zip` y su `manifest.json` y `README.txt` dicen
qué falta. Todos los ZIP llevan `SHA256SUMS` (compruébalo con
`sha256sum -c SHA256SUMS`) y la app los verifica después de escribirlos. Al
volver a importar un paquete incompleto, lo que falta se genera solo.

En la TUI: `/avatar opciones RUTA_IMAGEN [petición]` (o `-` en vez de la ruta
para no usar imagen), `/avatar elegir N [nombre]`, `/avatar piezas ID`,
`/avatar reintentar ID [pieza]` y `/avatar completar ID`.

## IA local para las imágenes (1.16.0)

En el editor, la tarjeta **IA local** deja elegir quién dibuja: FreeLLMAPI o
**SD-Turbo** en tu equipo. Pulsa **Descargar** una vez (unos 2 GB). Cada
opción tarda unos 15-20 segundos en un PC moderno y más en el móvil; hace
falta unos 3 GB de memoria libre. Si ya tienes un servidor propio compatible
con la API de OpenAI (por ejemplo LocalAI), pon su dirección en «Servidor
local propio».
