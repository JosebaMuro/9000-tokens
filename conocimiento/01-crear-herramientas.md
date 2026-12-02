# Cómo crear herramientas nuevas

Guía para la IA de Infinito. Explica cuándo y cómo crear una herramienta
propia con create_tool, qué formato tiene y cómo recibe los argumentos.

## Cuándo crear una herramienta

Crea una herramienta cuando te falte una capacidad que vas a usar más de una
vez o que el usuario te pide expresamente: convertir unidades o monedas,
consultar una API concreta (el tiempo, cotizaciones, una web del usuario),
procesar un tipo de archivo (CSV, imágenes, PDF), calcular algo con
precisión, generar informes con un formato fijo, etc.

No crees una herramienta:
- Si ya existe una integrada que lo hace (mira el documento «Herramientas
  integradas» con knowledge_search("herramientas integradas")).
- Para algo de una sola vez: basta con run_command o con escribir un script
  en la carpeta del proyecto.
- Si necesita un programa que no hay en el equipo y no se puede instalar.

## Pasos

1. Consulta esta base de conocimiento: knowledge_search("plantilla python")
   o knowledge_search("ejemplo herramienta api").
2. Llama a system_info para saber qué lenguajes hay (python, node, shell,
   powershell). Node.js suele estar siempre porque lo lleva Infinito; en la
   app de Android NO hay Python, usa node.
3. Escribe el código siguiendo la plantilla del lenguaje: leer el JSON de
   argumentos, validar, hacer el trabajo y escribir el resultado.
4. Llama a create_tool con name, description, parameters, required,
   runtime, code y test_args (unos argumentos de prueba). create_tool la
   prueba al momento y te devuelve la salida o el error.
5. Si la prueba falla, lee el error, corrige el código y vuelve a llamar a
   create_tool con el MISMO nombre (la reemplaza).
6. Desde el paso siguiente ya la tienes como una herramienta más: llámala
   por su nombre.
7. Si has aprendido algo útil al hacerla (una API que necesita cierta
   cabecera, un truco del sistema), guárdalo con knowledge_add.

## Argumentos de create_tool

- name: snake_case en minúsculas, de 2 a 48 caracteres, empezando por
  letra. Ejemplos: convertir_moneda, tiempo_ciudad, resumen_csv. No puede
  coincidir con una integrada (run_command, read_file, web_search…).
- description: qué hace y cuándo usarla. Es lo único que verás para decidir
  si llamarla, así que sé concreto: «Convierte una cantidad entre dos
  monedas con el cambio del día del BCE».
- parameters: objeto con las propiedades en JSON Schema. Cada propiedad es
  un objeto con type y description. Tipos: string, integer, number,
  boolean, array (con items), object.
- required: lista de nombres obligatorios.
- runtime: python, node, shell (bash o sh, Linux/Termux/Android) o
  powershell (Windows).
- code: el programa completo.
- timeout: segundos máximos por llamada (por defecto 120, máximo 900).
- test_args: objeto con argumentos de prueba. Muy recomendado.

Ejemplo de parameters y required:

```json
{
  "parameters": {
    "cantidad": {"type": "number", "description": "Cantidad a convertir"},
    "de": {"type": "string", "description": "Moneda de origen, código ISO como EUR"},
    "a": {"type": "string", "description": "Moneda de destino, código ISO como USD"}
  },
  "required": ["cantidad", "de", "a"]
}
```

También se acepta el esquema completo {"type": "object", "properties": {…},
"required": […]}: Infinito se queda con las propiedades.

## Cómo recibe los argumentos y devuelve el resultado

- Los argumentos llegan como un objeto JSON por la entrada estándar (stdin).
  El mismo JSON está en la variable de entorno INFINITO_ARGS.
- El directorio de trabajo es la carpeta del proyecto abierto (también en
  INFINITO_PROJECT_DIR). Las rutas relativas que recibas parten de ahí.
- INFINITO_TOOL_DIR es la carpeta de la propia herramienta (por si guarda
  datos o una caché) e INFINITO_TOOL_NAME su nombre.
- Todo lo que el programa escribe en la salida estándar y en la de errores
  es el resultado que verás. Escribe texto claro o JSON; no más de unos
  15 000 caracteres (lo demás se recorta).
- Código de salida 0 = bien. Distinto de 0 = falló (lo verás como error).
  Ante un argumento incorrecto, escribe qué falta y sal con código 1.
- No es interactiva: no pidas datos por teclado ni abras ventanas.

## Dónde se guardan

Cada herramienta tiene su carpeta en la carpeta de herramientas de
Infinito (system_info la muestra; normalmente ~/.config/infinito/herramientas
o INFINITO_TOOLS):

```
herramientas/
  convertir_moneda/
    herramienta.json   (nombre, descripción, parámetros, runtime, timeout)
    main.py            (o main.js, main.sh, main.ps1)
```

Sirven para todos los proyectos y todas las conversaciones. El usuario las
ve en Ajustes (GUI) o con /herramientas (TUI) y puede borrarlas. También
puede crearlas a mano copiando esa estructura.

## Gestionarlas

- manage_tools con action list: lista las herramientas propias.
- manage_tools con action show y name: enseña su JSON y su código.
- manage_tools con action test, name y args: la ejecuta para probarla.
- manage_tools con action delete y name: la borra.
- Para cambiarla, vuelve a llamar a create_tool con el mismo nombre.

## Permisos

Crear una herramienta y ejecutar una herramienta propia piden permiso al
usuario (salvo que haya activado «No pedir permiso»), porque ejecutan código.
Si el usuario dice que no, no intentes lo mismo por otro camino: pregúntale.
