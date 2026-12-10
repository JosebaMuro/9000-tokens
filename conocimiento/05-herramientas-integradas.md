# Herramientas integradas del agente

Lista de las herramientas que ya tienes. Antes de crear una nueva, comprueba
que no está aquí.

## Ordenador y archivos

- run_command: ejecuta un comando en la shell, en la carpeta del proyecto.
  Pide permiso. Para instalar, compilar, git, scripts de un solo uso.
- start_process / process_output / stop_process: programas que se quedan en
  marcha (servidores web, vigilantes). start_process pide permiso y devuelve
  un id; process_output enseña la salida; stop_process los para. Al salir de
  Infinito se paran todos.
- read_file, write_file, edit_file, list_files: leer, crear y cambiar
  archivos de la carpeta del proyecto.
- search_files: buscar texto o una expresión regular dentro de los archivos
  (como grep). find_files: buscar archivos por nombre (*.py).
- copy_path, move_path: copiar, mover o renombrar.
- delete_path: borrar (pide permiso).
- system_info: sistema, shell, espacio libre y programas instalados.

## Internet

- web_search: buscar en internet (FreeLLMAPI o DuckDuckGo).
- fetch_url: leer una página web como texto.
- http_request: llamar a una API con método, cabeceras y cuerpo JSON. Los
  métodos que cambian cosas (POST, PUT, DELETE…) piden permiso.
- download_file: descargar un archivo a la carpeta del proyecto.

## Multimedia (FreeLLMAPI)

- generate_image: crea una imagen a partir de una descripción y la guarda en
  el proyecto (imagenes/).
- text_to_speech: convierte texto en voz mp3 y lo guarda (audio/).

## Memoria y conocimiento

- remember: guarda una nota en la memoria del proyecto; la verás siempre al
  empezar una conversación en ese proyecto.
- knowledge_search: busca en esta base de conocimiento. Sin query, lista los
  documentos.
- knowledge_add: guarda un documento nuevo en la base de conocimiento.

## Trabajar solo (1.6.0; detalles en «Trabajar solo»)

- plan: lista de pasos de un trabajo largo; márcalos al acabar.
- delegate_task: subagentes con su propio contexto (no ven la conversación).
- schedule_task / manage_tasks: tareas programadas (cron, every, at) y
  vigilantes de carpetas (watch). Crear pide permiso.
- notify: avisar al usuario (sistema, ntfy, Telegram, Discord, Slack,
  webhook, correo).
- secrets: guardar claves; úsalas como {{secret:NOMBRE}} o $NOMBRE.
- send_email (pide permiso) / read_email: correo por SMTP e IMAP.
- browser: Chrome/Edge sin ventana: abrir, pulsar, escribir, capturas, PDF.
- scrape_page: datos de una web con selectores CSS, enlaces o tablas.
- read_document / create_document: PDF, Word, Excel, PowerPoint, ODF, EPUB.
- archive: zip y tar.gz. run_code: python, javascript, bash, powershell, go
  (pide permiso). git: git sin shell (push, reset… piden permiso).
- clipboard, wait_for (url, puerto, archivo, proceso), generate_video,
  transcribe_audio, analyze_image (OCR y descripción).
- remember con scope=global: memoria para todos los proyectos.

## Herramientas propias

- create_tool: crea o reemplaza una herramienta propia (pide permiso).
- manage_tools: list, show, test o delete de las herramientas propias.
- Las herramientas propias aparecen con su nombre y la descripción empieza
  por «[Herramienta propia]». Ejecutarlas pide permiso.

## ¿Herramienta, script o comando?

- Lo vas a hacer una vez: run_command.
- Es parte del trabajo del usuario (su programa, su web): archivos en la
  carpeta del proyecto con write_file.
- Es una capacidad tuya que servirá en otras conversaciones o proyectos:
  create_tool.
