# libtermux.so (terminal-emulator de Termux, Apache 2.0) recompilada aquí.
# La que trae la dependencia de jitpack está alineada a 4 KB y no carga en
# los móviles con páginas de memoria de 16 KB (Android 15+ en chips nuevos).
cmake_minimum_required(VERSION 3.22.1)
project(termux C)
add_library(termux SHARED termux.c)
target_compile_options(termux PRIVATE -std=c11 -Wall -Wextra -Os -fno-stack-protector)
target_link_options(termux PRIVATE "-Wl,-z,max-page-size=16384" "-Wl,-z,common-page-size=16384" "-Wl,--gc-sections")
