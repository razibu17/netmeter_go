"""Draw the Net Meter icon (green down arrow + orange-red up arrow) as PNG and ICO.

Usage: python make_icon.py <out_dir>
"""
import struct
import sys
import zlib
from pathlib import Path

BG = (30, 35, 40)
DOWN = (60, 170, 90)
UP = (210, 90, 60)
SS = 4  # supersampling per axis


def in_tri(px, py, a, b, c):
    def s(p1, p2, p3):
        return (p1[0] - p3[0]) * (p2[1] - p3[1]) - (p2[0] - p3[0]) * (p1[1] - p3[1])
    d1, d2, d3 = s((px, py), a, b), s((px, py), b, c), s((px, py), c, a)
    neg = d1 < 0 or d2 < 0 or d3 < 0
    pos = d1 > 0 or d2 > 0 or d3 > 0
    return not (neg and pos)


def in_rect(px, py, x0, y0, x1, y1):
    return x0 <= px <= x1 and y0 <= py <= y1


def in_rounded(px, py, r=0.2):
    cx = min(max(px, r), 1 - r)
    cy = min(max(py, r), 1 - r)
    return (px - cx) ** 2 + (py - cy) ** 2 <= r * r


def shade(x, y):
    """Colour at normalised point (x, y), or None if transparent."""
    if in_rect(x, y, 0.27, 0.12, 0.41, 0.58) or in_tri(x, y, (0.13, 0.55), (0.55, 0.55), (0.34, 0.88)):
        return DOWN
    if in_rect(x, y, 0.59, 0.42, 0.73, 0.88) or in_tri(x, y, (0.45, 0.45), (0.87, 0.45), (0.66, 0.12)):
        return UP
    if in_rounded(x, y):
        return BG
    return None


def render(size):
    rows = []
    for py in range(size):
        row = bytearray()
        for px in range(size):
            r = g = b = a = 0
            for sy in range(SS):
                for sx in range(SS):
                    c = shade((px + (sx + 0.5) / SS) / size, (py + (sy + 0.5) / SS) / size)
                    if c:
                        r += c[0]; g += c[1]; b += c[2]; a += 1
            if a:
                row += bytes((r // a, g // a, b // a, 255 * a // (SS * SS)))
            else:
                row += bytes(4)
        rows.append(bytes(row))
    return rows


def png(size, rows):
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    raw = b"".join(b"\x00" + r for r in rows)
    return (b"\x89PNG\r\n\x1a\n"
            + chunk(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw, 9))
            + chunk(b"IEND", b""))


def main():
    out = Path(sys.argv[1])
    out.mkdir(parents=True, exist_ok=True)
    sizes = [16, 24, 32, 48, 64, 128, 256]
    images = {s: png(s, render(s)) for s in sizes}

    (out / "icon.png").write_bytes(images[256])

    header = struct.pack("<HHH", 0, 1, len(sizes))
    offset = 6 + 16 * len(sizes)
    entries, blobs = b"", b""
    for s in sizes:
        data = images[s]
        dim = 0 if s == 256 else s
        entries += struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(data), offset)
        blobs += data
        offset += len(data)
    (out / "icon.ico").write_bytes(header + entries + blobs)


if __name__ == "__main__":
    main()
