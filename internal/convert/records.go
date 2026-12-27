package convert

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// CSV を1件ずつ読む。標準の encoding/csv は、閉じていない「"」があると、次の「"」かファイルの終わりまでを
// 1つの値として読むので、後ろの行がだまって消える。ここでは、おかしな行だけをはじけるように、行の単位に戻って読み直す。

var (
	errBareQuote = errors.New("引用符で囲まれていない値の中に「\"」があります")
	errQuote     = errors.New("「\"」の数が合いません")
	errOpen      = errors.New("引用符が閉じていません") // splitStrict だけが返す。次の行に続くかもしれない
)

// 1つの値の中の改行は、ここまでたどる。これをこえたら、引用符の閉じ忘れとみなす。
const (
	maxValueLines = 1000
	maxValueBytes = 1 << 20
)

type recordReader struct {
	br    *bufio.Reader
	comma byte
	line  int // 最後に読んだ行の番号

	ahead []string // 先読みした行。pos から先がまだ使っていない行
	pos   int

	buf []string // 値の入れ物（使い回す）
}

// nextLine は1行を、終わりの改行を取って返す。
func (r *recordReader) nextLine() (string, error) {
	if r.pos < len(r.ahead) {
		s := r.ahead[r.pos]
		r.pos++
		r.line++
		return s, nil
	}
	b, err := r.br.ReadSlice('\n')
	var s string
	if err == bufio.ErrBufferFull {
		long := append([]byte(nil), b...)
		for err == bufio.ErrBufferFull {
			b, err = r.br.ReadSlice('\n')
			long = append(long, b...)
		}
		b = long
	}
	if err != nil && (err != io.EOF || len(b) == 0) {
		return "", err
	}
	if n := len(b); n > 0 && b[n-1] == '\n' {
		b = b[:n-1]
	}
	if n := len(b); n > 0 && b[n-1] == '\r' {
		b = b[:n-1]
	}
	s = string(b)
	r.line++
	return s, nil
}

// peekLine は nextLine と同じだが、読んだ行をとっておき、back で戻れるようにする。
func (r *recordReader) peekLine() (string, error) {
	kept := r.pos < len(r.ahead)
	s, err := r.nextLine()
	if err == nil && !kept {
		r.ahead = append(r.ahead, s)
		r.pos = len(r.ahead)
	}
	return s, err
}

// read は1件を読み、始まりの行の番号と値を返す。空の行は飛ばす。
// cols は1件の列の数（0 なら決まっていない）。looksLikeRow は、その行だけで1件のデータに見えるか。
// errBareQuote・errQuote のときは、始まりの1行だけを使い、次は、その次の行から読む。
func (r *recordReader) read(cols int, looksLikeRow func([]string) bool) (int, []string, error) {
	first := ""
	for first == "" {
		if r.pos == len(r.ahead) {
			r.ahead, r.pos = r.ahead[:0], 0
		}
		var err error
		if first, err = r.nextLine(); err != nil {
			return r.line, nil, err
		}
	}
	start, mark := r.line, r.pos
	rec, err := splitStrict(r.buf[:0], first, r.comma)
	r.buf = rec
	if err != errOpen {
		return start, rec, err
	}

	// 引用符が開いたまま行が終わった。値の中の改行か、余分な「"」かを、次の行から見分ける
	back := func() (int, []string, error) {
		r.pos, r.line = mark, start
		return start, nil, errQuote
	}
	var all strings.Builder
	all.WriteString(first)
	for n := 0; n < maxValueLines && all.Len() < maxValueBytes; n++ {
		s, err := r.peekLine()
		if err == io.EOF {
			return back()
		}
		if err != nil {
			return start, nil, err
		}
		all.WriteByte('\n')
		all.WriteString(s)
		end := closingQuote(s)
		// 値の途中のはずの行が、それだけで1件のデータに見えるなら、余分な「"」が後ろの行を巻きこんでいる。
		// ただし、行のはじめの値の中で閉じる行（はじめの列に改行があるとき）は、見た目では分けられないので除く
		comma := strings.IndexByte(s, r.comma)
		if (end < 0 || (comma >= 0 && comma < end)) && looksLikeRow(splitLoose(s, r.comma)) {
			return back()
		}
		if end < 0 {
			continue
		}
		rec, err := splitStrict(r.buf[:0], all.String(), r.comma)
		r.buf = rec
		if err == errOpen {
			continue // 閉じたあと、同じ行で別の値がまた開いた
		}
		if err != nil || (cols > 0 && len(rec) != cols) {
			return back()
		}
		return start, rec, nil
	}
	return back()
}

// closingQuote は、引用符の中から始まる行で、はじめに閉じる「"」の場所（なければ -1）。「""」は文字の「"」。
func closingQuote(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] != '"' {
			continue
		}
		if i+1 < len(s) && s[i+1] == '"' {
			i++
			continue
		}
		return i
	}
	return -1
}

// splitStrict は1件を値に分ける。引用符の決まりに合わなければエラー。
func splitStrict(dst []string, s string, comma byte) ([]string, error) {
	for {
		if s == "" || s[0] != '"' {
			i := strings.IndexByte(s, comma)
			v := s
			if i >= 0 {
				v = s[:i]
			}
			if strings.IndexByte(v, '"') >= 0 {
				return dst, errBareQuote
			}
			dst = append(dst, v)
			if i < 0 {
				return dst, nil
			}
			s = s[i+1:]
			continue
		}
		s = s[1:]
		end := closingQuote(s)
		if end < 0 {
			return dst, errOpen
		}
		v := s[:end]
		if strings.IndexByte(v, '"') >= 0 {
			v = strings.ReplaceAll(v, `""`, `"`)
		}
		dst = append(dst, v)
		s = s[end+1:]
		if s == "" {
			return dst, nil
		}
		if s[0] != comma {
			return dst, errQuote
		}
		s = s[1:]
	}
}

// splitLoose は、決まりに合わない「"」をただの文字とみなして、1行を値に分ける（行の見分けだけに使う）。
func splitLoose(s string, comma byte) []string {
	var out []string
	for {
		if s != "" && s[0] == '"' {
			if end := closingQuote(s[1:]); end >= 0 {
				rest := s[end+2:]
				if rest == "" || rest[0] == comma {
					out = append(out, strings.ReplaceAll(s[1:end+1], `""`, `"`))
					if rest == "" {
						return out
					}
					s = rest[1:]
					continue
				}
			}
		}
		i := strings.IndexByte(s, comma)
		if i < 0 {
			return append(out, s)
		}
		out = append(out, s[:i])
		s = s[i+1:]
	}
}
