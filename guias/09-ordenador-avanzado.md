# El ordenador de la IA, a fondo (1.10.0)

Desde la 1.10.0 el ordenador de la IA es más seguro y más completo. Todo se
ve y se cambia en **Proyectos → Ordenador de la IA** (GUI) o con las órdenes
de la TUI que hay al final.

## Aislamiento (sandbox)

Los comandos de la IA se ejecutan dentro de una «caja», así que puede
instalar cosas y equivocarse sin tocar tu sistema. Por eso, dentro de la
caja ya no te pide permiso para ejecutar comandos (puedes volver a activarlo
con «Pedir permiso aunque esté aislado»).

| Sistema | Caja | Qué hace falta |
|---|---|---|
| Linux | bubblewrap | `sudo apt install bubblewrap` (muchas distribuciones ya lo traen). Instantánea. |
| Linux | Contenedor | podman (recomendado) o docker. Un Debian por proyecto donde la IA puede usar apt. |
| Termux | Debian con proot-distro | Pulsa **Preparar**: instala proot-distro y Debian (unos 100 MB). |
| Windows 10/11 Pro | Windows Sandbox | Actívalo una vez (PowerShell como administrador): `Enable-WindowsOptionalFeature -Online -FeatureName Containers-DisposableClientVM` y reinicia. Se abre en una ventana. |
| App de Android | La propia app | Android ya aísla la app: no hay que hacer nada. |

Modos:

- **Automático** (por defecto): usa la caja si hay una lista sin preparar
  nada (bubblewrap, Debian de Termux ya descargado o la app de Android).
- **Siempre**: usa siempre una caja; si hay que prepararla (descargar la
  imagen o Debian), lo hace la primera vez. Sin caja posible, los comandos
  no se ejecutan.
- **Nunca**: los comandos van directos a tu sistema, pidiendo permiso.

Dentro de la caja la IA solo puede escribir en la carpeta del proyecto (y,
con bubblewrap, en su propia carpeta personal). **No ve tus documentos**: si
quieres que trabaje con archivos tuyos, cópialos a la carpeta del proyecto o
pon el aislamiento en «Nunca». Con «Internet dentro de la caja» apagado, la
caja no tiene red (buscar en internet y leer webs siguen funcionando, porque
no van por la caja).

## Entornos listos para usar

La versión completa trae, además de Node.js:

- **Python 3.12** en Linux, Windows y la app de Android (con pip).
- **git**: MinGit en Windows y el de Termux en la app de Android. En Linux
  se usa el de tu sistema y, si no hay, el **git integrado** de Infinito
  (`infinito git`), que entiende init, clone, status, add, commit, log,
  diff, branch, checkout, pull, push, remote y config.

Si tienes tus propias versiones instaladas, la IA usa las tuyas.

## Ver la pantalla

Con la herramienta `screenshot` la IA abre una web o un HTML que ha creado,
hace una captura y se la pasa a un modelo con visión para comprobar que se
ve bien. También puede capturar el escritorio (Windows, macOS y Linux con
grim, maim, scrot o ImageMagick). Las capturas quedan en `capturas/` dentro
del proyecto. Para «mirar» hace falta un proveedor con visión en FreeLLMAPI
(Gemini, Groq…).

## Procesos en segundo plano

Para servidores y tareas largas la IA no se queda esperando: los arranca en
segundo plano, sigue trabajando y consulta su salida cuando quiere (incluso
espera a que aparezca un texto, como «listening on»). También puede
escribirles por la entrada. En la tarjeta ves los que están en marcha y
puedes pararlos. La salida completa queda en `.infinito/procesos/` dentro
del proyecto.

## Memoria e historial por proyecto

- **Memoria**: las notas que la IA guarda con `remember`. Puedes leerlas y
  editarlas en la tarjeta.
- **Historial**: lo que le has pedido y lo que ha hecho (comandos, archivos,
  errores) en cada proyecto. La IA ve lo último al empezar y puede buscar en
  todo, así que puede retomar un trabajo de otro día. Se guarda en
  `.infinito/historial.jsonl` y puedes borrarlo.

## Instantáneas y deshacer

Antes de cada cambio que hace la IA en la carpeta del proyecto se guarda su
estado. Si algo sale mal:

- En el chat, pulsa el botón ⟳ **Deshacer** de su última respuesta.
- En la tarjeta, **Deshacer lo último de la IA** o **volver** a cualquier
  instantánea de la lista.

Al deshacer, el estado actual también se guarda, así que deshacer se puede
deshacer. Se conservan las últimas 40 instantáneas; los archivos iguales se
guardan una sola vez. No se guardan `node_modules`, `.git`, `.venv` ni
archivos de más de 50 MB (y deshacer no los toca).

## Seguir funcionando en segundo plano (Android)

Android puede dormir o cerrar las apps que gastan batería, y entonces se
cortan el chat, los procesos de la IA y las tareas programadas. En **Ajustes
→ Ejecutar en segundo plano** pulsa **Permitir en segundo plano** y acepta el
aviso de Android. Infinito ya muestra una notificación mientras trabaja; con
este permiso Android deja de limitarlo.

## En la TUI

- `/aislamiento [auto|si|no|preparar]`
- `/entornos`
- `/procesos [parar ID]`
- `/instantaneas [volver ID | guardar]` y `/deshacer`
- `/memoria [nota nueva]` y `/historial [buscar]`
