#!/usr/bin/env python3
"""Comprueba que el APK lleva FreeLLMAPI dentro: la libinfinito.so del APK
tiene que conservar el paquete offline (Node + FreeLLMAPI) pegado al final
del binario, con su pie INFPACK1/INFPACK2. Si Gradle "limpia" (strip) la
librería, el paquete desaparece y el APK queda sin FreeLLMAPI.

Uso: check-apk-pack.py app.apk [binario-original]
Con binario-original, además exige que la librería sea idéntica byte a byte."""
import hashlib, sys, zipfile

apk = sys.argv[1]
orig = sys.argv[2] if len(sys.argv) > 2 else None
bad = 0
with zipfile.ZipFile(apk) as z:
    libs = [n for n in z.namelist() if n.endswith("/libinfinito.so")]
    if not libs:
        print("FALLO el APK no lleva libinfinito.so")
        sys.exit(1)
    for n in libs:
        data = z.read(n)
        foot = data[-16:-8]
        ok = foot in (b"INFPACK1", b"INFPACK2")
        msg = "%s  %.1f MB  pie=%r" % (n, len(data) / 1048576, foot)
        if ok and orig:
            with open(orig, "rb") as f:
                want = f.read()
            if hashlib.sha256(want).digest() != hashlib.sha256(data).digest():
                ok = False
                msg += "  (distinta del binario original: %.1f MB)" % (len(want) / 1048576)
        print(("ok    " if ok else "FALLO ") + msg)
        bad += not ok
if bad:
    print("El APK ha perdido el paquete con FreeLLMAPI. Revisa "
          "packaging.jniLibs.keepDebugSymbols en android/app/build.gradle.kts.")
sys.exit(1 if bad else 0)
