#!/usr/bin/env python3
"""Genera installer/infinito.ico a partir del icono de la app Android
(símbolo de infinito morado sobre fondo oscuro). Necesita Pillow."""
import sys
from PIL import Image, ImageDraw

S = 1024            # lienzo de trabajo (se reduce después, con suavizado)
BOX = (22, 22, 86, 86)  # zona del viewBox 108x108 que se ve en el icono


def bez(p0, p1, p2, p3, n=600):
    for i in range(n + 1):
        t = i / n
        u = 1 - t
        yield (u**3 * p0[0] + 3 * u * u * t * p1[0] + 3 * u * t * t * p2[0] + t**3 * p3[0],
               u**3 * p0[1] + 3 * u * u * t * p1[1] + 3 * u * t * t * p2[1] + t**3 * p3[1])


# M54,54 C46,42 32,42 32,54 C32,66 46,66 54,54 C62,42 76,42 76,54 C76,66 62,66 54,54 Z
segs = [((54, 54), (46, 42), (32, 42), (32, 54)), ((32, 54), (32, 66), (46, 66), (54, 54)),
        ((54, 54), (62, 42), (76, 42), (76, 54)), ((76, 54), (76, 66), (62, 66), (54, 54))]
k = S / (BOX[2] - BOX[0])
pts = []
for s in segs:
    pts += [((x - BOX[0]) * k, (y - BOX[1]) * k) for x, y in bez(*s)]

img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
d = ImageDraw.Draw(img)
d.rounded_rectangle((0, 0, S - 1, S - 1), radius=S // 5, fill=(0x11, 0x13, 0x18, 255))
w = int(7 * k)
# Trazo grueso con extremos redondos: se estampa un círculo en cada punto.
r = w / 2
for x, y in pts:
    d.ellipse((x - r, y - r, x + r, y + r), fill=(0xA7, 0x8B, 0xFA, 255))
out = sys.argv[1] if len(sys.argv) > 1 else "installer/infinito.ico"
img.resize((256, 256), Image.LANCZOS).save(
    out, sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
img.resize((256, 256), Image.LANCZOS).save(out.replace(".ico", ".png"))
