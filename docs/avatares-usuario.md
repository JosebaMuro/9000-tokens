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

Si un avatar no parpadea ni mueve los labios, abre «Ojos y boca» en el
editor, márcalos y pulsa «Rehacer animaciones».
