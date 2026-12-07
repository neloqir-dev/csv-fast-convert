"""比べるための、同じ変換を Python の標準ライブラリだけで書いたもの（速さを比べるためだけ。はじいた行の理由などは簡単にしてある）。

  python3 scripts/compare_python.py 元.csv 出力.csv
"""
import csv
import re
import sys
import time

DATE = re.compile(r"^(\d{4})/(\d{1,2})/(\d{1,2})$")
FULL = str.maketrans("０１２３４５６７８９", "0123456789")


def to_int(s):
    s = s.strip().translate(FULL)
    neg = s.startswith(("△", "▲", "-"))
    s = s.lstrip("△▲-").replace(",", "").replace("￥", "").removesuffix("円")
    if not s.isdigit():
        raise ValueError("数として読めません")
    return -int(s) if neg else int(s)


def to_date(s):
    m = DATE.match(s.strip())
    if not m:
        raise ValueError("日付として読めません")
    y, mo, d = map(int, m.groups())
    import datetime
    datetime.date(y, mo, d)
    return f"{y:04d}-{mo:02d}-{d:02d}"


def main(src, dst):
    start = time.perf_counter()
    rows = written = rejected = skipped = 0
    summary = {}
    with open(src, encoding="cp932", errors="replace", newline="") as f, open(dst, "w", encoding="utf-8-sig", newline="") as o:
        r = csv.reader(f)
        w = csv.writer(o, lineterminator="\r\n")
        head = next(r)
        ix = {h.strip(): i for i, h in enumerate(head)}
        w.writerow(["売上日", "店舗", "伝票番号", "区分", "商品コード", "商品名", "数量", "金額", "税率", "支払方法"])
        for rec in r:
            rows += 1
            if rec[ix["区分"]].strip() == "取消":
                skipped += 1
                continue
            try:
                if not rec[ix["伝票番号"]].strip():
                    raise ValueError("空")
                out = [
                    to_date(rec[ix["日付"]]), rec[ix["店舗"]].strip(), rec[ix["伝票番号"]].strip(), rec[ix["区分"]].strip(),
                    rec[ix["商品コード"]].strip().translate(FULL), rec[ix["商品名"]].strip(),
                    to_int(rec[ix["数量"]]), to_int(rec[ix["金額"]]), rec[ix["税率"]].strip(), rec[ix["支払方法"]].strip(),
                ]
            except (ValueError, IndexError):
                rejected += 1
                continue
            w.writerow(out)
            written += 1
            k = (out[0], out[1])
            s = summary.setdefault(k, [0, 0, 0])
            s[0] += out[6]; s[1] += out[7]; s[2] += 1
    sec = time.perf_counter() - start
    print(f"python: {rows} 行（書いた {written}・飛ばした {skipped}・はじいた {rejected}）{sec:.2f} 秒", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
