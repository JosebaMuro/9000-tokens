# IA local: chat e imágenes sin internet

Desde la 1.16.0 Infinito puede responder y dibujar **con modelos que
funcionan en tu propio equipo**, sin internet ni cuentas, y alternar con
FreeLLMAPI cuando quieras.

## Elegir quién responde

**Ajustes → IA local** tiene dos interruptores independientes:

- **Chat**: FreeLLMAPI o IA local.
- **Imágenes**: FreeLLMAPI o IA local. Afecta a las cuatro opciones al crear
  un avatar, a las poses con IA y a «🖼 Imagen» del chat.

Así puedes, por ejemplo, chatear con FreeLLMAPI (más listo) y dibujar los
avatares en local (sin depender de internet).

## Descargar los modelos

Los programas vienen dentro de Infinito; los modelos se descargan una vez:

- **Qwen2.5 1.5B** (1,1 GB): el modelo de chat equilibrado, en español y con
  herramientas. Es el predeterminado en el PC.
- **Qwen2.5 0.5B** (0,5 GB): el más ligero, para móviles o equipos con poca
  memoria. Es el predeterminado en el móvil.
- **SD-Turbo** (2 GB): imágenes de 512×512 en un solo paso; también rehace
  una imagen de referencia.

Pulsa **Descargar**. Puedes seguir usando Infinito mientras tanto; si se
corta, vuelve a pulsar y sigue donde lo dejó. Cada descarga se comprueba con
su suma SHA-256.

## Qué esperar

- En un PC normal la IA local de chat contesta al momento y cada imagen tarda
  unos 15-20 segundos. En el móvil, bastante más.
- Un modelo pequeño se equivoca más que los de FreeLLMAPI. Con el chat local
  la IA usa solo las herramientas básicas de su ordenador (comandos,
  archivos, buscar y leer webs).
- Hace falta memoria libre: unos 2 GB para el chat de 1.5B y unos 3 GB para
  las imágenes.

## Si ya tienes Ollama, LM Studio o LocalAI

Abre «Servidor local propio» en la misma tarjeta y pon su dirección (por
ejemplo `http://127.0.0.1:11434/v1` para Ollama) y el nombre del modelo. La
IA local usará ese servidor en lugar de los modelos de arriba.

## En la TUI y en la terminal

- `/ia` muestra el estado; `/ia chat local`, `/ia imagen freellmapi`,
  `/ia descargar sd-turbo`, `/ia modelo qwen2.5-0.5b`,
  `/ia servidor http://127.0.0.1:11434/v1 llama3.2`.
- `infinito ia descargar qwen2.5-0.5b` descarga mostrando el progreso, e
  `infinito ia probar` hace una pregunta al modelo local.

## Licencias

llama.cpp y stable-diffusion.cpp (MIT); Qwen2.5 (Apache-2.0); SD-Turbo
(Stability AI Community License: gratis para uso personal y para empresas con
menos de un millón de dólares al año); TAESD (MIT).
