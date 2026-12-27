package convert

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 値の読みかえ。どれも「読めた値」か「読めなかった理由」を返し、勝手に0や空にはしない。

var width = strings.NewReplacer(
	"０", "0", "１", "1", "２", "2", "３", "3", "４", "4",
	"５", "5", "６", "6", "７", "7", "８", "8", "９", "9",
	"，", ",", "．", ".", "／", "/", "－", "-", "−", "-", "ー", "-", "　", " ",
	"（", "(", "）", ")", "＋", "+",
)

// toHalf は全角の英数字・記号（！〜～）を半角に、全角の空白を半角にする。
func toHalf(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range s {
		switch {
		case c >= '！' && c <= '～':
			b.WriteRune(c - '！' + '!')
		case c == '　':
			b.WriteByte(' ')
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

func trimSpace(s string) string {
	return strings.TrimFunc(s, func(c rune) bool {
		return c == ' ' || c == '\t' || c == '　' || c == '\r' || c == '\n'
	})
}

var (
	errNotNumber     = errors.New("数として読めません")
	errDecimal       = errors.New("小数は扱えません（整数の列です）")
	errTwoSigns      = errors.New("符号が2つあります（プラスかマイナスか決められません）")
	errComma         = errors.New("「,」が3けたごとではありません")
	errTooBig        = errors.New("数が大きすぎます")
	errNotDate       = errors.New("日付として読めません")
	errBadDate       = errors.New("ない日付です")
	errAmbiguousDate = errors.New("日付の書き方があいまいです（Excel の通し番号か、和暦の年月日をつなげたものか、決められません）")
	errBadChar       = errors.New("文字コードが読めない文字があります（元のファイルの文字コードを確かめてください）")
)

// parseInt は「1,234」「￥1,234」「1234円」「△100」「▲100」「(100)」「-100」「１２３」を読む。
func parseInt(s string) (int64, error) {
	s = width.Replace(trimSpace(s))
	neg := false
	signs := 0 // 「△-100」のように符号が2つあると、プラスかマイナスか決められない
	for {
		switch {
		case strings.HasPrefix(s, "△"), strings.HasPrefix(s, "▲"):
			neg = true
			signs++
			s = s[len("△"):]
			continue
		case strings.HasPrefix(s, "-"):
			neg = true
			signs++
			s = s[1:]
			continue
		case strings.HasPrefix(s, "+"):
			signs++
			s = s[1:]
			continue
		case strings.HasPrefix(s, "¥"), strings.HasPrefix(s, "￥"):
			_, n := utf8.DecodeRuneInString(s)
			s = s[n:]
			continue
		case strings.HasPrefix(s, "\\"):
			s = s[1:]
			continue
		}
		break
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg = true
		signs++
		s = s[1 : len(s)-1]
	}
	if signs > 1 {
		return 0, errTwoSigns
	}
	s = strings.TrimSuffix(s, "円")
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errNotNumber
	}
	whole, _, _ := strings.Cut(s, ".")
	commas := strings.IndexByte(whole, ',') >= 0
	digits := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			digits = append(digits, c)
		case c == ',':
			if i == 0 || i == len(s)-1 {
				return 0, errNotNumber
			}
		case c == '.':
			rest := strings.TrimRight(s[i+1:], "0")
			if rest != "" || i == 0 {
				return 0, errDecimal
			}
			i = len(s)
		default:
			return 0, errNotNumber
		}
	}
	if len(digits) == 0 {
		return 0, errNotNumber
	}
	if commas && !groupedBy3(whole) {
		return 0, errComma
	}
	v, err := strconv.ParseInt(string(digits), 10, 64)
	if err != nil {
		return 0, errTooBig
	}
	if neg {
		v = -v
	}
	return v, nil
}

// groupedBy3 は「1,234,567」のように、「,」が3けたごとか。
func groupedBy3(s string) bool {
	parts := strings.Split(s, ",")
	for i, p := range parts {
		if len(p) != 3 && (i > 0 || len(p) == 0 || len(p) > 3) {
			return false
		}
	}
	return true
}

var eras = []struct {
	names []string
	start int // 元年の西暦
}{
	{[]string{"令和", "R", "r"}, 2019},
	{[]string{"平成", "H", "h"}, 1989},
}

// parseDate は「2026/1/5」「2026-01-05」「2026.1.5」「2026年1月5日」「20260105」「令和8年1月5日」「R8.1.5」
// と、Excel の日付の通し番号（45000 など）を読む。後ろに時刻があれば捨てる。
// 「R60401」や、和暦の年月日にも見える5けたの数（70401 など）は、まちがえて読むより、はじく。
func parseDate(s string) (time.Time, error) {
	s = toHalf(trimSpace(s))
	if i := strings.IndexAny(s, " T"); i > 0 {
		s = s[:i]
	}
	if s == "" {
		return time.Time{}, errNotDate
	}
	year := -1
	for _, e := range eras {
		for _, n := range e.names {
			if strings.HasPrefix(s, n) {
				rest := s[len(n):]
				if strings.HasPrefix(rest, "元") {
					rest = "1" + rest[len("元"):]
				}
				j := 0
				for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
					j++
				}
				// 年のあとに区切りがなければ、どこまでが年か決められない（「R60401」など）
				if j == 0 || j == len(rest) || !(strings.HasPrefix(rest[j:], "年") || strings.IndexByte("/.-", rest[j]) >= 0) {
					return time.Time{}, errNotDate
				}
				y, err := strconv.Atoi(rest[:j])
				if err != nil || y < 1 || y > 99 {
					return time.Time{}, errBadDate
				}
				year = e.start + y - 1
				s = strconv.Itoa(year) + rest[j:]
			}
		}
		if year >= 0 {
			break
		}
	}
	s = strings.NewReplacer("年", "/", "月", "/", "日", "", "-", "/", ".", "/").Replace(s)
	s = strings.TrimSuffix(s, "/")
	parts := strings.Split(s, "/")
	var y, m, d int
	switch {
	case len(parts) == 3:
		var e1, e2, e3 error
		y, e1 = atoiPlain(parts[0])
		m, e2 = atoiPlain(parts[1])
		d, e3 = atoiPlain(parts[2])
		if e1 != nil || e2 != nil || e3 != nil || len(parts[0]) != 4 {
			return time.Time{}, errNotDate
		}
	case len(parts) == 1 && len(s) == 8:
		v, err := atoiPlain(s)
		if err != nil {
			return time.Time{}, errNotDate
		}
		y, m, d = v/10000, v/100%100, v%100
	case len(parts) == 1 && len(s) == 5:
		v, err := atoiPlain(s)
		if err != nil || v < 20000 || v > 80000 {
			return time.Time{}, errNotDate
		}
		if mm, dd := v/100%100, v%100; mm >= 1 && mm <= 12 && dd >= 1 && dd <= 31 {
			return time.Time{}, errAmbiguousDate
		}
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, v), nil
	default:
		return time.Time{}, errNotDate
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if y < 1900 || y > 2200 || t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return time.Time{}, errBadDate
	}
	return t, nil
}

func atoiPlain(s string) (int, error) {
	if s == "" || len(s) > 9 {
		return 0, errNotNumber
	}
	v := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errNotNumber
		}
		v = v*10 + int(s[i]-'0')
	}
	return v, nil
}

// normalizeCode は商品コードなど。全角を半角にして前後の空白を取る。先頭の0は残す。
func normalizeCode(s string) string { return trimSpace(toHalf(s)) }

// normalizeText は前後の空白を取る。中の改行は空白1つにする。
func normalizeText(s string) string {
	s = trimSpace(s)
	if strings.ContainsAny(s, "\r\n") {
		s = strings.Join(strings.FieldsFunc(s, func(c rune) bool { return c == '\r' || c == '\n' }), " ")
	}
	return s
}

// formulaSafe は表計算ソフトで式として読まれる先頭（= + - @ タブ 改行）に「'」を付ける。
func formulaSafe(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + s
	}
	return s
}

// formulaSafeUnlessNumber は formulaSafe と同じだが、「-1.5」のような、ただの数には付けない（はじいた行の一覧用）。
func formulaSafeUnlessNumber(s string) string {
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return s
	}
	return formulaSafe(s)
}
