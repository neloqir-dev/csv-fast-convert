"""CP932（Windows の Shift_JIS）の対応表を、Python の cp932 から作る。

  python3 scripts/gen_cp932.py

出力（internal/sjis/）:
  cp932_decode.bin … 2バイトずつの組（符号, 文字）を並べたもの。1バイトの 0x80〜0xFF と、2バイトの全部
  cp932_encode.bin … 2バイトずつの組（文字, 符号）。文字 0x80 以上で、cp932 にできるもの全部
すべてビッグエンディアン。文字はすべて U+FFFF 以下（cp932 の範囲）。
"""
import os
import struct
import sys

here = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "internal", "sjis")

dec = []
for b in range(0x80, 0x100):
    try:
        dec.append((b, ord(bytes([b]).decode("cp932"))))
    except UnicodeDecodeError:
        pass
for b1 in list(range(0x81, 0xA0)) + list(range(0xE0, 0x100)):
    for b2 in range(0x40, 0x100):
        try:
            s = bytes([b1, b2]).decode("cp932")
        except UnicodeDecodeError:
            continue
        if len(s) == 1:
            dec.append((b1 << 8 | b2, ord(s)))

enc = []
for r in range(0x80, 0x10000):
    if 0xD800 <= r <= 0xDFFF:
        continue
    try:
        b = chr(r).encode("cp932")
    except UnicodeEncodeError:
        continue
    enc.append((r, b[0] if len(b) == 1 else b[0] << 8 | b[1]))

for name, pairs in (("cp932_decode.bin", dec), ("cp932_encode.bin", enc)):
    with open(os.path.join(here, name), "wb") as f:
        for a, b in pairs:
            f.write(struct.pack(">HH", a, b))
    print(name, len(pairs), file=sys.stderr)
