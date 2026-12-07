#!/bin/sh
# 速さを測る。架空のデータ（Shift_JIS）を作り、3回ずつ変換して、かかった時間と使ったメモリの最大を出す。
#   ./scripts/bench.sh [作業用のフォルダ]   （初めは ./bench-work。終わったら消してかまいません）
set -eu
cd "$(dirname "$0")/.."
export GOPROXY=off GOFLAGS=-mod=mod
work="${1:-./bench-work}"
mkdir -p "$work"
go build -trimpath -o "$work/csvconv" ./cmd/csvconv
echo "機械: $(sysctl -n machdep.cpu.brand_string 2>/dev/null || uname -m)・$(go version | cut -d' ' -f3)・$(date '+%Y-%m-%d')"
for rows in 100000 1000000 3000000; do
  "$work/csvconv" gen -rows "$rows" -seed 1 -out "$work/pos-$rows.csv" -overwrite
  size=$(wc -c < "$work/pos-$rows.csv" | tr -d ' ')
  for i in 1 2 3; do
    /usr/bin/time -l "$work/csvconv" convert -config examples/pos-to-uriage.json -in "$work/pos-$rows.csv" \
      -out "$work/out-$rows.csv" -overwrite -max-errors 0 2> "$work/log.txt" || { cat "$work/log.txt"; exit 1; }
    sec=$(grep 'かかった時間' "$work/log.txt" | sed 's/.*: \([0-9.]*\) 秒.*/\1/')
    rss=$(grep 'maximum resident set size' "$work/log.txt" | awk '{printf "%.0f", $1/1048576}')
    echo "$rows 行（$((size / 1000000)) MB） $i 回目: $sec 秒・メモリ最大 ${rss} MB"
  done
done
