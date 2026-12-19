# Voz local: hablar y escuchar sin internet

Desde la 1.15.0 Infinito **habla y escucha en tu propio equipo**, sin
FreeLLMAPI y sin internet. Funciona igual en la GUI y en la TUI, en Windows,
Linux, Termux y la app de Android.

## Qué trae

- **Escuchar (voz a texto)**: Whisper (modelo *base*, 57 MB) con whisper.cpp.
  Entiende español y otros 90 idiomas, con tildes y eñes.
- **Hablar (texto a voz)**: una voz Piper en español de España (*davefx*)
  con sherpa-onnx. Suena natural y tarda menos de un segundo por frase.

Todo va dentro de los binarios completos y del APK. Las versiones `-ligero`
no lo llevan: ahí se usa la voz del sistema si la hay (Windows, macOS,
espeak-ng en Linux) o FreeLLMAPI.

## Dictar

- **GUI**: pulsa el **micrófono** junto al cuadro de texto, habla y vuelve a
  pulsarlo. El texto aparece en el cuadro para que lo revises y lo envíes. La
  primera vez el navegador (o Android) pide permiso para el micrófono.
- **TUI**: `Ctrl+R`, `/escuchar` o el botón **🎙 Dictar**. Habla y pulsa
  `Enter` (o **⏹ Terminar**); `Esc` cancela. Graba con lo que haya en el
  sistema: PipeWire, PulseAudio, ALSA o ffmpeg en Linux; el micrófono de
  Windows sin instalar nada; Termux:API en Termux; el de la app en Android.

## Oír las respuestas

- Con un avatar para la IA y **Voz del avatar** activada, la IA lee sus
  respuestas (en la GUI, moviendo los labios). El altavoz de cada respuesta
  la lee otra vez.
- En la TUI: `/hablar` lee la última respuesta, `/hablar TEXTO` dice lo que
  escribas y `/callar` (o `Esc`) la corta.
- **🔊 Voz** (crear un audio desde un texto) también usa la voz local y
  guarda un `.wav` en Archivos.
- La herramienta de la IA **transcribe_audio** pasa a texto audios y vídeos
  del proyecto con Whisper local.

## Ajustes

En **Ajustes → Avatares animados**:

- **Motor de voz**: «En este equipo» (por defecto) o «FreeLLMAPI». Con
  FreeLLMAPI, la local queda de reserva si falla (y al revés).
- **Idioma al dictar**: español por defecto; «Detectar solo» deja que
  Whisper lo adivine.

En la TUI: `/vozlocal` enseña qué hay, `/vozlocal freellmapi|local` cambia el
motor y `/vozlocal idioma en` el idioma.

## Desde la línea de órdenes

```
infinito voz                      # qué motores hay
infinito voz decir "Hola"         # lo dice por el altavoz
infinito voz decir "Hola" -o h.wav
infinito voz escuchar audio.mp3   # pasa a texto un archivo
infinito voz grabar 5             # graba 5 s del micrófono y lo pasa a texto
```

## Otras voces y modelos

Pon otros modelos en la carpeta de configuración (`infinito config` dice
dónde) y se usan antes que los incluidos:

- `voz/whisper/ggml-*.bin`: cualquier modelo de whisper.cpp (`small`,
  `medium`… reconocen mejor pero van más lentos).
- `voz/piper/<voz>.onnx` con su `tokens.txt` y `espeak-ng-data` (las voces
  Piper preparadas para sherpa-onnx).
