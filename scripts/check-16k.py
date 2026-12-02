#!/usr/bin/env python3
"""Comprueba que todas las librerías .so de un APK cargan en móviles con
páginas de memoria de 16 KB (Android 15+): cada segmento LOAD debe estar
alineado a 16 KB o más. Uso: check-16k.py app.apk"""
import struct, sys, zipfile

def aligns(data):
    if data[:4] != b"\x7fELF" or data[4] != 2:
        return []
    end = "<" if data[5] == 1 else ">"
    phoff, = struct.unpack_from(end + "Q", data, 0x20)
    phentsize, phnum = struct.unpack_from(end + "HH", data, 0x36)
    out = []
    for i in range(phnum):
        o = phoff + i * phentsize
        ptype, = struct.unpack_from(end + "I", data, o)
        if ptype == 1:  # PT_LOAD
            out.append(struct.unpack_from(end + "Q", data, o + 0x30)[0])
    return out

bad = 0
with zipfile.ZipFile(sys.argv[1]) as z:
    for n in z.namelist():
        if not n.endswith(".so"):
            continue
        a = aligns(z.read(n))
        ok = bool(a) and min(a) >= 16384
        print(("ok    " if ok else "FALLO ") + n + "  " + ", ".join(hex(x) for x in a))
        bad += not ok
sys.exit(1 if bad else 0)
