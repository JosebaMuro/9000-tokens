Infinito: chat de IA gratis con FreeLLMAPI, con interfaz gráfica (GUI) y de terminal (TUI), que se instala sin internet.

Novedades de la 1.16.0: **IA local para alternar con FreeLLMAPI** y **un
flujo nuevo para crear avatares**: cuatro opciones, nada cambia hasta que
eliges, y cada pieza con su estado.

**IA local (chat e imágenes sin internet)**, en Infinito (chat e imágenes) y
en Infinito Avatares (imágenes):

- **Ajustes → IA local**: por separado para el chat y para las imágenes,
  eliges si responde FreeLLMAPI o un modelo **en tu propio equipo**, sin
  internet ni cuentas.
- Modelos que se descargan una vez (con su SHA-256 comprobado y descarga que
  sigue donde se cortó): **Qwen2.5 1.5B** (chat, predeterminado en el PC),
  **Qwen2.5 0.5B** (chat, predeterminado en el móvil) y **SD-Turbo** (imágenes
  de 512×512 en un paso, también a partir de una imagen de referencia).
- Los motores (llama.cpp y stable-diffusion.cpp) **vienen dentro** de los
  binarios completos y del APK.
- Con el chat local la IA usa las herramientas básicas de su ordenador
  (comandos, archivos, buscar y leer webs), pensadas para un modelo pequeño.
- **Servidor local propio**: si ya usas Ollama, LM Studio o LocalAI, pon su
  dirección.
- TUI: `/ia`. Terminal: `infinito ia` (estado, `descargar`, `probar`…). Guía:
  `guias/11-ia-local.md`.

**Crear avatares** (en las dos apps):

- **Crear avatar**: imagen de referencia, petición o las dos. La petición se
  manda **tal cual**, sin reescribirla.
- **Cuatro opciones** para elegir: con petición las dibuja la IA que elijas
  (FreeLLMAPI o la IA local); con solo una imagen, cuatro encuadres hechos en
  tu equipo sin IA (tal cual, primer plano, busto y recortada sobre blanco).
  **Nada cambia hasta que eliges una**; «Otras 4» pide más.
- **Se puede usar desde el primer momento**: mientras falta una animación se
  ve la de reposo o la imagen fija.
- **Piezas del paquete** en el editor, cada una *pendiente*, *generando*,
  *lista*, *fallida* u *omitida*. Si falla, se reintenta sola y puedes
  **repetir solo esa pieza**. Si cierras la app a medias, sigue al volver.
- **Variantes hechas en tu equipo, sin IA**: la imagen con fondo
  transparente, en modo oscuro y sobre verde croma, y las animaciones para el
  **modo oscuro** (las usa la app al cambiar de tema). Los clips sobre verde
  croma y con transparencia (WebM con alfa), que solo sirven para editar
  vídeo, se hacen al pulsar **Completar para edición**.
- **Exportar comprueba lo que existe de verdad**: el ZIP lleva
  `manifest.json` (cada pieza con su estado, tamaño y SHA-256), `README.txt` y
  `SHA256SUMS`, se verifica después de escribirlo y, si falta algo, se llama
  `…-incompleto.zip` y dice qué falta. Al volver a importarlo, lo que falta se
  genera solo.
- TUI: `/avatar opciones RUTA|- [petición]`, `/avatar elegir N [nombre]`,
  `/avatar piezas ID`, `/avatar reintentar ID [pieza]`, `/avatar completar ID`.

- **Versiones**: Infinito **1.16.0** e Infinito Avatares **1.16.0.a**.
