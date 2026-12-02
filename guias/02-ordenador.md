# El ordenador de la IA y los proyectos

Desde la 1.3.0 la IA del chat tiene su propio "PC": puede trabajar en una
carpeta, ejecutar comandos y usar internet. Así no solo te dice cómo hacer
algo, sino que lo hace: crea el script, lo ejecuta, mira el error y lo
corrige.

## Qué puede hacer

- Ejecutar comandos en la terminal (bash o sh en Linux y Termux,
  PowerShell en Windows). Node.js del paquete de Infinito está disponible.
- Crear, leer, editar y borrar archivos en la carpeta del proyecto.
- Buscar en internet. Usa los buscadores que tengas en FreeLLMAPI y, si
  no hay ninguno, DuckDuckGo (sin clave).
- Leer páginas web y descargar archivos a la carpeta del proyecto.
- Desde la 1.4.0, mucho más: buscar en los archivos, llamar a APIs,
  servidores en marcha, memoria del proyecto y herramientas que crea ella
  misma. Mira la guía «Herramientas de la IA y base de conocimiento».

Pídeselo con normalidad: "crea una web con un contador y pruébala", "busca
el tiempo de mañana en Bilbao", "haz un script en Python que ordene mis
fotos por fecha".

## Permisos

Antes de ejecutar un comando o borrar algo, la IA te pide permiso:

- GUI: aparece una tarjeta con el comando y los botones Permitir,
  Permitir siempre y No.
- TUI: aparece un recuadro; pulsa s (sí), a (siempre) o n (no), o toca el
  botón.

"Permitir siempre" activa "No pedir permiso" en Ajustes; lo puedes quitar
ahí cuando quieras. Leer y escribir archivos dentro de la carpeta del
proyecto y usar internet no piden permiso. Las herramientas de archivos no
pueden salir de la carpeta del proyecto; los comandos sí, por eso piden
permiso.

Si quieres solo charlar, apaga "Dejar que la IA use su ordenador" en
Ajustes (en la TUI: /agente no). Hace falta un modelo con herramientas
("auto" ya elige uno); si el proveedor no las admite, el chat sigue sin
ellas.

## Proyectos

Cada proyecto tiene su conversación y su carpeta de trabajo:

    ~/InfinitoPC/<proyecto>         (Windows: C:\Users\TÚ\InfinitoPC\<proyecto>)

El proyecto General existe siempre y conserva la conversación que ya
tenías. Para gestionarlos:

- GUI: pestaña Proyectos (crear, abrir, renombrar, borrar y ver los
  archivos que ha creado la IA), o toca el nombre del proyecto arriba en
  el chat para cambiar rápido.
- TUI: pestaña Proyectos (Enter abrir, n nuevo, r renombrar, d borrar,
  D borrar con su carpeta, f abrir la carpeta), o en el chat
  /proyecto NOMBRE para abrirlo o crearlo.

Al borrar un proyecto se borra su conversación; su carpeta se queda en el
PC salvo que elijas borrarla también.

Puedes cambiar la carpeta del PC con la variable INFINITO_PC.

## En Android

- Termux: la IA puede instalar programas con `pkg install`.
- App (APK): tiene las órdenes básicas de Android y Node.js, pero no puede
  instalar paquetes del sistema. La carpeta está dentro de la app.
