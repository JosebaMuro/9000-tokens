#!/usr/bin/env bash
# Quita del Termux incluido lo que no hace falta para ejecutar Node, Python,
# git y ffmpeg. libLLVM y libvulkan_lvp (unos 140 MB) llegan con ffmpeg por
# libplacebo/Vulkan, pero ffmpeg no las enlaza: solo se cargarían como
# controlador Vulkan por software, que el generador de avatares no usa.
# Uso: prune-termux.sh <carpeta usr>
set -e
U="$1"
[ -d "$U" ] || { echo "no existe $U"; exit 1; }
rm -rf "$U"/lib/python3*/test "$U"/lib/python3*/idlelib "$U"/lib/python3*/tkinter "$U"/lib/python3*/turtledemo \
  "$U"/share/doc "$U"/share/man "$U"/share/info "$U"/share/git-gui "$U"/share/gitk "$U"/include \
  "$U"/share/gir-1.0 "$U"/lib/cmake "$U"/lib/libLLVM* "$U"/lib/libvulkan_lvp* "$U"/share/vulkan/icd.d/lvp*
find "$U" -name '*.a' -type f -delete
