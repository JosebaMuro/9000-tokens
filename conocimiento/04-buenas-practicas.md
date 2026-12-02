# Buenas prácticas y errores típicos al crear herramientas

## Diseño

- Una herramienta, una tarea. Mejor tiempo_ciudad y convertir_moneda que
  una utilidades_varias con un parámetro modo.
- Descripción concreta: qué hace, de dónde saca los datos y sus límites.
- Pocos parámetros y con nombres claros en español; pon valores por defecto
  en el código para los opcionales.
- Devuelve texto breve o JSON con lo útil, no volcados enormes. Si el
  resultado puede ser largo, añade un parámetro limite.
- Que sea idempotente cuando se pueda: llamarla dos veces no debe romper nada.
- Si escribe archivos, que sea dentro de la carpeta del proyecto y que diga
  qué ha creado.

## Robustez

- Valida los argumentos y explica qué falta; sal con código 1.
- Pon tiempo máximo a las peticiones de red (timeout=30 en Python,
  AbortSignal.timeout(30000) en Node).
- Captura las excepciones y escribe un mensaje entendible.
- Escribe en UTF-8. En Python, Infinito ya activa PYTHONUTF8=1.
- No uses input(), readline del teclado ni ventanas: no hay nadie escribiendo.
- No dejes procesos colgados: si arrancas servidores usa start_process, no
  una herramienta.

## Seguridad

- Nunca pongas contraseñas o claves en el código, la descripción o la base
  de conocimiento. Léelas de un archivo en INFINITO_TOOL_DIR o de una
  variable de entorno.
- No borres nada fuera de la carpeta del proyecto.
- No descargues y ejecutes código de internet sin que el usuario lo sepa.

## Errores típicos y cómo arreglarlos

- «no hay Python en este equipo»: rehaz la herramienta con runtime node, o
  instala Python (Termux: pkg install -y python; Debian/Ubuntu: sudo apt
  install -y python3; Windows: winget install Python.Python.3.12).
- «Argumentos no válidos» o JSONDecodeError: lee stdin una sola vez y usa
  INFINITO_ARGS si stdin está vacío, como en las plantillas.
- ModuleNotFoundError / Cannot find module: falta una dependencia. Usa la
  biblioteca estándar o instálala (ver «Dependencias» en las plantillas).
- «Permission denied» con shell: Infinito ejecuta el archivo con sh, no
  hace falta chmod; revisa que no uses bashismos si solo hay sh.
- «[detenida: superó 120 s]»: la tarea tarda; sube timeout en create_tool
  o haz el trabajo por partes.
- En Windows, usa runtime powershell o node; shell no funciona.
- fetch is not defined: Node antiguo. Usa require('https') o comprueba la
  versión con node --version.
- La herramienta no aparece: el nombre no cumple el formato (minúsculas,
  números y _) o coincide con una integrada. Mira manage_tools list.

## Probar y mejorar

- Pasa siempre test_args a create_tool. Si falla, lee la salida, corrige y
  vuelve a crearla con el mismo nombre.
- Prueba también un caso de error (un argumento que falte) con
  manage_tools action test.
- Cuando el usuario pida un cambio, usa manage_tools action show para ver
  el código actual antes de reescribirla.
