// Package gen は、計測とデモに使う架空のレジのデータ（CSV）を作る。
// 同じ seed なら、いつも同じデータになる。
package gen

import (
	"bufio"
	"fmt"
	"io"
	"math/rand/v2"
	"strconv"
	"time"
)

// Header は架空のレジが出す見出し。
var Header = []string{"日付", "時刻", "店舗", "レジ", "伝票番号", "区分", "商品コード", "商品名", "数量", "単価", "金額", "税率", "支払方法"}

type item struct {
	code, name string
	price      int
	rate       int
}

var items = []item{
	{"000101", "食パン（1斤）", 380, 8}, {"000102", "クロワッサン", 220, 8}, {"000103", "あんパン", 180, 8},
	{"000104", "メロンパン", 200, 8}, {"000105", "カレーパン", 240, 8}, {"000106", "バゲット", 320, 8},
	{"000107", "くるみパン", 260, 8}, {"000108", "塩パン", 150, 8}, {"000109", "シナモンロール", 280, 8},
	{"000110", "ベーグル（プレーン）", 230, 8}, {"000201", "ブレンドコーヒー", 450, 10}, {"000202", "カフェラテ", 520, 10},
	{"000203", "紅茶", 450, 10}, {"000204", "オレンジジュース", 400, 10}, {"000205", "季節のスープ", 480, 10},
	{"000301", "コーヒー豆（200g）", 1400, 8}, {"000302", "焼き菓子の詰め合わせ", 1800, 8}, {"000303", "マグカップ", 1500, 10},
	{"000401", "サンドイッチ（たまご）", 420, 8}, {"000402", "サンドイッチ（ハム）", 450, 8},
}

var stores = []string{"見本市駅前店", "見本市本店", "みなと店"}
var pays = []string{"現金", "クレジット", "電子マネー", "QR決済"}

// Options はデータの作り方。
type Options struct {
	Rows    int     // 行の数（見出しを除く）
	Seed    uint64  // 乱数のたね
	Broken  float64 // わざと壊す行の割合（0.001 なら 0.1%）
	Start   time.Time
	Spacing bool // 値の前後に空白や全角の数字を混ぜる（現実のデータに近づける）
}

// Write は CSV を w に書く（UTF-8。Shift_JIS にするのは呼ぶ側）。
func Write(w io.Writer, o Options) error {
	if o.Start.IsZero() {
		o.Start = time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	}
	rnd := rand.New(rand.NewPCG(o.Seed, o.Seed^0x9E3779B97F4A7C15))
	bw := bufio.NewWriterSize(w, 1<<20)
	write := func(rec []string) {
		for i, v := range rec {
			if i > 0 {
				bw.WriteByte(',')
			}
			if needsQuote(v) {
				bw.WriteByte('"')
				for j := 0; j < len(v); j++ {
					if v[j] == '"' {
						bw.WriteByte('"')
					}
					bw.WriteByte(v[j])
				}
				bw.WriteByte('"')
			} else {
				bw.WriteString(v)
			}
		}
		bw.WriteString("\r\n")
	}
	write(Header)
	slip := 100000
	day := 0
	perDay := max(1, o.Rows/365)
	rec := make([]string, len(Header))
	for n := 0; n < o.Rows; n++ {
		if n > 0 && n%perDay == 0 {
			day++
		}
		if rnd.IntN(3) == 0 {
			slip++
		}
		d := o.Start.AddDate(0, 0, day%365)
		it := items[rnd.IntN(len(items))]
		qty := 1 + rnd.IntN(3)
		amount := it.price * qty
		kind := "通常"
		if rnd.IntN(200) == 0 {
			kind = "取消"
		}
		if rnd.IntN(150) == 0 {
			kind = "返品"
			qty, amount = -qty, -amount
		}
		rec[0] = d.Format("2006/01/02")
		rec[1] = fmt.Sprintf("%02d:%02d", 8+rnd.IntN(11), rnd.IntN(60))
		rec[2] = stores[rnd.IntN(len(stores))]
		rec[3] = strconv.Itoa(1 + rnd.IntN(3))
		rec[4] = strconv.Itoa(slip)
		rec[5] = kind
		rec[6] = it.code
		rec[7] = it.name
		rec[8] = strconv.Itoa(qty)
		rec[9] = comma(it.price)
		rec[10] = comma(amount)
		rec[11] = strconv.Itoa(it.rate) + "%"
		rec[12] = pays[rnd.IntN(len(pays))]
		if kind == "返品" {
			rec[10] = "△" + comma(-amount)
		}
		if o.Spacing && rnd.IntN(50) == 0 {
			rec[6] = " " + toFull(it.code) // 全角のコードと空白
		}
		if o.Broken > 0 && rnd.Float64() < o.Broken {
			switch rnd.IntN(3) {
			case 0:
				rec[0] = "2026/02/30" // ない日付
			case 1:
				rec[10] = "要確認" // 数でない金額
			case 2:
				rec[4] = "" // 伝票番号が空
			}
		}
		write(rec)
	}
	return bw.Flush()
}

func needsQuote(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ',', '"', '\r', '\n':
			return true
		}
	}
	return false
}

func comma(v int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.Itoa(v)
	out := make([]byte, 0, len(s)+len(s)/3+1)
	if neg {
		out = append(out, '-')
	}
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}

func toFull(s string) string {
	r := make([]rune, 0, len(s))
	for _, c := range s {
		if c >= '0' && c <= '9' {
			c = c - '0' + '０'
		}
		r = append(r, c)
	}
	return string(r)
}
