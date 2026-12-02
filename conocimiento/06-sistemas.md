# Notas de cada sistema para el agente

## Linux

- Shell bash (o sh). Instalar: sudo apt install -y paquete (Debian/Ubuntu),
  sudo dnf install -y paquete (Fedora). Puede que no haya sudo sin
  contraseña: si falla, díselo al usuario.
- Python suele estar como python3; pip como pip3 (en Debian moderno usa
  pip install --user --break-system-packages o un venv).

## Android con Termux

- Shell bash. Instalar: pkg install -y python git clang nodejs jq ffmpeg.
- No uses sudo. Las rutas del sistema empiezan por /data/data/com.termux.
- Para guardar en el almacenamiento del móvil hace falta termux-setup-storage
  (lo ejecuta el usuario una vez); luego está ~/storage/downloads.
- pip install funciona sin --user.

## Android, app de Infinito (APK)

- Solo hay las órdenes básicas de Android (/system/bin/sh, toybox: ls, cp,
  mv, cat, grep, sed…) y el Node.js que lleva Infinito.
- No hay Python, ni apt, ni pkg. Crea las herramientas con runtime node.
- npm puede funcionar para paquetes en JavaScript puro.

## Windows

- Shell PowerShell. Para las herramientas usa runtime powershell o node (no
  shell).
- Python puede llamarse python o py; si no está, el usuario puede instalarlo
  con winget install Python.Python.3.12.
- Rutas con \ ; en código usa path.join (Node) o pathlib (Python).
- Variables de entorno en PowerShell: $env:INFINITO_ARGS.

## macOS

- Shell bash o zsh. Instalar con brew install paquete si existe Homebrew.
