# Herramientas de la IA y base de conocimiento

Desde la 1.4.0 la IA tiene más herramientas, una memoria por proyecto y una
base de conocimiento local con la que aprende a crear herramientas nuevas
cuando las necesita.

## Tareas largas

Desde la 1.4.0.d la IA ya no se para cada 24 pasos a preguntar si sigue:
trabaja hasta terminar lo que le has pedido. Puedes pararla cuando quieras
con «Detener» (GUI) o Esc (TUI). También se para sola si se atasca
repitiendo exactamente la misma acción 4 veces seguidas. Si prefieres un
tope de pasos, pon `"agent_max_pasos": 50` (o el número que quieras) en la
configuración; 0 o sin poner es sin tope.

## Herramientas nuevas

- Buscar texto dentro de los archivos del proyecto y buscar archivos por
  nombre.
- Copiar, mover y renombrar archivos y carpetas.
- Llamar a APIs (GET, POST, PUT, DELETE…) con cabeceras y JSON. Las que
  cambian algo (todo menos GET) piden permiso.
- Ver el sistema: qué hay instalado (Python, Node.js, git…), el espacio
  libre y las carpetas.
- Dejar programas en marcha, por ejemplo un servidor web para probar una
  página, ver su salida y pararlos. Arrancarlos pide permiso y se paran
  solos al cerrar Infinito.
- Crear imágenes y voz y guardarlas en la carpeta del proyecto.
- Memoria del proyecto: la IA apunta lo importante (tus preferencias, cómo
  se arranca tu programa…) y lo lee al empezar cada conversación de ese
  proyecto. Está en `.infinito/memoria.md`, dentro de la carpeta del
  proyecto, y la puedes editar.

## Base de conocimiento

Es un conjunto de documentos que la IA consulta por su cuenta (RAG local,
sin internet):

- Guías incluidas: cómo crear herramientas, plantillas en Python, Node.js,
  shell y PowerShell, ejemplos completos, buenas prácticas y errores típicos,
  y notas de Termux, Android, Windows y Linux.
- Tus documentos: pon archivos `.md` o `.txt` en la carpeta
  `conocimiento` de la configuración de Infinito (Linux y Termux:
  `~/.config/infinito/conocimiento`; Windows:
  `%APPDATA%\infinito\conocimiento`) y la IA los encontrará. Ella también
  puede guardar ahí lo que aprenda.
- Las herramientas que haya creado, con su código.

## Herramientas propias

Si la IA necesita algo que no sabe hacer y le servirá más veces (consultar
el tiempo, convertir monedas, resumir un CSV…), crea una herramienta:
consulta la base de conocimiento, mira qué lenguajes hay, escribe el
programa, lo prueba y desde ese momento lo tiene en todas las
conversaciones y proyectos.

Pídeselo directamente si quieres: "crea una herramienta que me diga el
tiempo de una ciudad".

- Crear una herramienta y usarla piden permiso. La tarjeta enseña el código
  o los argumentos.
- Se guardan en la carpeta `herramientas` de la configuración de Infinito,
  una carpeta por herramienta con `herramienta.json` y su programa.
- Para verlas o borrarlas: GUI, Ajustes, «Herramientas propias de la IA»;
  TUI, `/herramientas` y `/herramientas borrar NOMBRE`.
- En la app de Android no hay Python, así que la IA las hace en Node.js.

Puedes cambiar las carpetas con las variables INFINITO_TOOLS e
INFINITO_KNOWLEDGE.
