# La IA trabajando sola (1.6.0)

Desde la 1.6.0 la IA puede hacer trabajo sin que estés delante: programarlo
para más tarde, repetirlo, vigilar carpetas, repartirlo entre subagentes,
manejar un navegador, leer y enviar correo y avisarte cuando termina.
Todo funciona igual en Windows, Linux y Termux (lo que depende de un
programa externo te lo dice ella si falta).

## Tareas programadas

Pídeselo con tus palabras: «cada día laborable a las 8 búscame las noticias
de IA y mándame un resumen a Telegram», «el domingo a las 22:00 haz copia
de la carpeta fotos en un zip», «dentro de 2 horas comprueba si la web
responde», «cuando aparezca un CSV en entrada/, conviértelo a Excel».

- Se pueden programar con cron (`0 8 * * 1-5`), cada cierto tiempo
  (`30m`, `2h`, `1d`), una sola vez (`18:00`, `2026-12-24 18:00`, `+45m`)
  o cuando cambien archivos de una carpeta del proyecto.
- Crear una tarea siempre te pide permiso. Por defecto la tarea podrá
  ejecutar comandos sin preguntarte (no habrá nadie para responder); si no
  quieres, dile que la cree «sin permiso para comandos».
- Cada ejecución es la IA trabajando sola en la carpeta del proyecto, sin
  escribir en tu chat. El resultado queda en el historial de la tarea
  (`tareas/ID.log` en la configuración) y te avisa.
- Se ven y se controlan en Ajustes → Tareas programadas (lanzar ya, pausar,
  reanudar, borrar), con `/tareas` en la TUI o pidiéndoselo a la IA.
- Funcionan mientras Infinito esté abierto (GUI o TUI). Para tenerlas
  siempre: `infinito tareas` (sin interfaz; en Termux, con Termux:Boot y
  `termux-wake-lock`; en Linux, como servicio de systemd; en Windows, en el
  Programador de tareas al iniciar sesión). Solo un Infinito a la vez lanza
  las tareas.
- `infinito tareas lista` las enseña y `infinito tarea ID` ejecuta una ya.

## Avisos

La IA te avisa con una notificación del sistema (Windows, Linux con
notify-send, Termux con Termux:API) y en la GUI. Si quieres recibirlos en el
móvil, dale los datos y los guarda como secretos:

- ntfy: `NTFY_TOPIC` (y `NTFY_SERVER` si no usas ntfy.sh). Instala la app
  ntfy y suscríbete al tema.
- Telegram: `TELEGRAM_BOT_TOKEN` (de @BotFather) y `TELEGRAM_CHAT_ID`.
- Discord o Slack: `DISCORD_WEBHOOK_URL` / `SLACK_WEBHOOK_URL`.
- Un webhook tuyo (n8n, Home Assistant…): `WEBHOOK_URL`.
- Correo: `NOTIFY_EMAIL` con la cuenta de correo configurada.

## Secretos

Claves de API, tokens y contraseñas se guardan en `secretos.json` de la
configuración (solo tu usuario puede leerlo). La IA nunca ve los valores:
los usa como `{{secret:NOMBRE}}` y los programas los reciben como variables
de entorno. Si aparecen en una salida, se tapan.

## Correo

Dale tu dirección y una contraseña de aplicación (Gmail: Cuenta de Google →
Seguridad → Contraseñas de aplicaciones) y los guarda como `EMAIL_ADDRESS` y
`EMAIL_PASSWORD`. Gmail, Outlook/Hotmail, Yahoo, iCloud, GMX, Zoho y Yandex
se configuran solos; para otros, `SMTP_HOST`/`SMTP_PORT` e
`IMAP_HOST`/`IMAP_PORT`. Puede leer, buscar, guardar adjuntos, marcar y
borrar correos, y enviarlos con adjuntos (enviar pide permiso).

## Navegador

Para webs con JavaScript, iniciar sesión o rellenar formularios, la IA usa
Chrome, Edge o Chromium sin ventana, con un perfil propio
(`navegador` en la configuración) que guarda las sesiones. En Windows usa
Edge, que siempre está. En Linux instala `chromium`; en Termux,
`pkg install x11-repo && pkg install chromium`. Puede abrir el navegador con
ventana para que inicies sesión tú y luego seguir ella. Hace capturas y
guarda páginas en PDF.

## Más herramientas

- **Plan**: en trabajos largos apunta los pasos y los va marcando.
- **Subagentes**: reparte partes del trabajo entre otros agentes con su
  propio contexto (en paralelo si elegiste «no pedir permiso»).
- **Memoria general**: además de la de cada proyecto, apunta lo que sirve
  en todos (tus gustos, tus datos). Está en `memoria.md` de la configuración.
- **Sacar datos de webs** con selectores CSS, enlaces o tablas (CSV).
- **Documentos**: lee PDF, Word, Excel, PowerPoint, OpenDocument, EPUB y RTF;
  crea Word, Excel, PDF y HTML.
- **Comprimir y descomprimir** zip y tar.gz sin programas externos.
- **Ejecutar código** Python, JavaScript (siempre disponible), bash,
  PowerShell o Go (pide permiso).
- **git** sin shell (push, reset y borrar ramas piden permiso).
- **Portapapeles**, **esperar** a que una web, un puerto o un archivo estén
  listos, **vídeo** con IA, **transcribir audio** y **mirar imágenes** (OCR y
  descripción) con FreeLLMAPI.
