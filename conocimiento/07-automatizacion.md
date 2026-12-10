# Trabajar solo: tareas programadas, avisos, navegador y más

Guía para la IA sobre las herramientas de automatización (1.6.0).

## Cuándo usar cada una

- El usuario quiere algo «cada día», «cada hora», «el lunes», «a las 18:00»,
  «cuando llegue un archivo», «avísame si cambia»: schedule_task. No le
  pidas que vuelva a escribirte.
- Trabajo largo de muchos pasos: plan (set al empezar, update al acabar
  cada paso).
- Partes independientes o investigación que llenaría tu contexto:
  delegate_task (una tarea o varias en tasks). Explica todo en task: el
  subagente no ve la conversación.
- Avisar de un resultado: notify (sin channel = todos los configurados).
- Claves y contraseñas: secrets action=set. Después úsalas como
  {{secret:NOMBRE}} en run_command, http_request, browser (url, text), git,
  run_code o $NOMBRE dentro de los programas. No las escribas en archivos
  ni en la memoria.
- Web que necesita JavaScript, inicio de sesión o formularios: browser.
  Para leer o sacar datos de una web normal es más rápido fetch_url o
  scrape_page.

## schedule_task

- Exactamente uno de: cron, every, at, watch.
- cron de 5 campos: minuto hora día-del-mes mes día-de-la-semana.
  Ejemplos: «0 8 * * 1-5» laborables a las 8:00; «*/30 * * * *» cada media
  hora; «0 22 * * 0» domingos a las 22:00; «0 9 1 * *» el día 1 de cada mes;
  también @hourly, @daily, @weekly, @monthly. La hora es la local.
- every: 15m, 2h, 1d (mínimo 1 minuto). at: «2026-12-24 18:00», «18:00»,
  «+45m». watch: ruta relativa al proyecto; recibes la lista de cambios.
- prompt: instrucciones completas y autosuficientes (qué hacer, dónde
  guardar, a quién avisar). En cada ejecución no hay conversación previa.
- auto=true (por defecto) deja ejecutar comandos sin preguntar. notify=true
  avisa con el resultado.
- Ejemplo: name «Precio portátil», every «6h», prompt «Mira el precio en
  https://… con scrape_page selector .price. Compáralo con el guardado en
  precio.txt; si ha bajado, avisa con notify y actualiza precio.txt».
- manage_tasks: list, show/history, run, pause, resume, edit, delete.
- Se ejecutan mientras Infinito esté abierto o con `infinito tareas`.

## browser

1. open con url: devuelve texto y elementos numerados [n].
2. type con ref (o selector) y text; submit=true pulsa Intro.
3. click con ref, selector o text (el texto del botón o enlace).
4. text para leer, screenshot/pdf para guardar, eval para JavaScript.
5. Si la página tarda: wait con selector o text.
6. Para que el usuario inicie sesión: open con show=true, pídele que entre y
   luego sigue (la sesión se guarda en el perfil).
Si falta navegador, la herramienta dice cómo instalarlo.

## Correo

send_email (pide permiso) y read_email (list con filtros unread, from,
subject, since_days; read con uid; save_attachments=true guarda adjuntos en
correo/UID/). Cuenta: secretos EMAIL_ADDRESS y EMAIL_PASSWORD (en Gmail,
contraseña de aplicación). Otros servidores: SMTP_HOST, SMTP_PORT,
IMAP_HOST, IMAP_PORT.

## Avisos

notify con title y message. Canales: local (sistema), ntfy (NTFY_TOPIC),
telegram (TELEGRAM_BOT_TOKEN y TELEGRAM_CHAT_ID), discord
(DISCORD_WEBHOOK_URL), slack (SLACK_WEBHOOK_URL), webhook (WEBHOOK_URL),
email (NOTIFY_EMAIL). Para saber el TELEGRAM_CHAT_ID: el usuario escribe
al bot y tú llamas a https://api.telegram.org/bot{{secret:TELEGRAM_BOT_TOKEN}}/getUpdates
con http_request.

## Documentos y datos

- read_document: PDF, docx, xlsx (como CSV), pptx, odt/ods/odp, epub, rtf.
- create_document: docx/pdf/html desde Markdown; xlsx/csv desde rows o CSV.
- archive: create/extract/list de zip y tar.gz.
- run_code: python, javascript (Node siempre está), bash, powershell, go.
- transcribe_audio, analyze_image (OCR, describir), generate_video.

## Memoria

remember scope=global guarda lo que sirve en todos los proyectos (gustos y
datos del usuario); sin scope, solo en este proyecto.
