"""Makes src/assets from Tally's key PNG files and a font sheet: assets.py KEYS_DIR SKY_ON.png FONT.png OUT_DIR
The images are the 8 keys, the 8 FAILED faces, and Sky when it is on but not live."""
import struct, sys, zlib


def png(path):
    d = open(path, "rb").read()
    i, idat = 8, b""
    while i < len(d):
        n, t = struct.unpack(">I4s", d[i:i + 8])
        b = d[i + 8:i + 8 + n]
        i += 12 + n
        if t == b"IHDR":
            w, h, _, ct = struct.unpack(">IIBB", b[:10])
        if t == b"IDAT":
            idat += b
    raw, c = zlib.decompress(idat), {2: 3, 6: 4, 0: 1}[ct]
    s, out, prev, k = w * c, bytearray(), bytearray(w * c), 0
    for _ in range(h):
        f, l = raw[k], bytearray(raw[k + 1:k + 1 + s])
        k += 1 + s
        for x in range(s):
            a, u, q = l[x - c] if x >= c else 0, prev[x], prev[x - c] if x >= c else 0
            if f == 4:
                e = a + u - q
                v = min((abs(e - a), 0, a), (abs(e - u), 1, u), (abs(e - q), 2, q))[2]
            else:
                v = (0, a, u, (a + u) // 2)[f]
            l[x] = (l[x] + v) & 255
        out += l
        prev = l
    return w, h, c, out


keys, sky_on, font, out = sys.argv[1:5]
buf = bytearray()
for path in [f"{keys}/key-{n}-{s}.png" for s in ("default", "failed") for n in range(8)] + [sky_on]:
    w, h, c, o = png(path)
    s = w // 120
    for y in range(120):
        for x in range(120):
            r, g, b = (sum(o[((y * s + j) * w + x * s + i) * c + ch] for j in range(s) for i in range(s)) // (s * s) for ch in range(3))
            buf += struct.pack("<H", (r >> 3) << 11 | (g >> 2) << 5 | b >> 3)
open(f"{out}/keys.rgb565", "wb").write(buf)
w, h, c, o = png(font)
open(f"{out}/font.a8", "wb").write(bytes(o[(y * w + x) * c] for y in range(95 * 28) for x in range(14)))
