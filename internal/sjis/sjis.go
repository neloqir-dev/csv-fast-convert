// Package sjis は CP932（Windows の Shift_JIS）と UTF-8 の読みかえ。
// 標準ライブラリだけで動かすため、対応表は scripts/gen_cp932.py で Python の cp932 から作って埋めこんでいる。
package sjis

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf8"
)

//go:embed cp932_decode.bin
var decodeBin []byte

//go:embed cp932_encode.bin
var encodeBin []byte

var (
	single [256]rune     // 0x80〜0xFF の1バイト文字（0 は「1バイト文字ではない」）
	double [65536]uint16 // 2バイト文字（0 は「対応なし」）
	encode = map[rune]uint16{}
)

func init() {
	for i := 0; i+4 <= len(decodeBin); i += 4 {
		code := binary.BigEndian.Uint16(decodeBin[i:])
		r := binary.BigEndian.Uint16(decodeBin[i+2:])
		if code < 0x100 {
			single[code] = rune(r)
		} else {
			double[code] = r
		}
	}
	for i := 0; i+4 <= len(encodeBin); i += 4 {
		encode[rune(binary.BigEndian.Uint16(encodeBin[i:]))] = binary.BigEndian.Uint16(encodeBin[i+2:])
	}
}

// IsLead は2バイト文字の1バイト目になりうるか。
func IsLead(b byte) bool { return (b >= 0x81 && b <= 0x9F) || (b >= 0xE0 && b <= 0xFC) }

func isTrail(b byte) bool { return b >= 0x40 && b <= 0xFC && b != 0x7F }

// Reader は CP932 のバイト列を読み、UTF-8 にして返す。
// 読めないバイトは U+FFFD にして Invalid に数える。CSV の区切り（「,」「"」改行・タブ。どれも 0x40 より小さい）と
// 「|」は2バイト目にならないので、巻きこまずに残る。
type Reader struct {
	src     io.Reader
	in      []byte
	pending int
	out     []byte
	pos     int
	err     error
	Invalid int
}

func NewReader(src io.Reader) *Reader {
	return &Reader{src: src, in: make([]byte, 64*1024), out: make([]byte, 0, 3*64*1024+8)}
}

func (r *Reader) Read(p []byte) (int, error) {
	for r.pos >= len(r.out) {
		if r.err != nil {
			return 0, r.err
		}
		n, err := r.src.Read(r.in[r.pending:])
		if err != nil {
			r.err = err
		}
		data := r.in[:r.pending+n]
		r.out = r.out[:0]
		r.pos = 0
		used := r.decode(data, r.err != nil)
		r.pending = copy(r.in, data[used:])
		if n == 0 && err == nil && r.pending == 0 {
			continue
		}
	}
	n := copy(p, r.out[r.pos:])
	r.pos += n
	return n, nil
}

// decode は data を r.out に足し、使ったバイト数を返す。final でなければ、最後の1バイト目は次に回す。
func (r *Reader) decode(data []byte, final bool) int {
	i := 0
	for i < len(data) {
		b := data[i]
		if b < 0x80 {
			r.out = append(r.out, b)
			i++
			continue
		}
		if IsLead(b) {
			if i+1 >= len(data) {
				if !final {
					return i
				}
				r.bad()
				i++
				continue
			}
			t := data[i+1]
			if v := double[uint16(b)<<8|uint16(t)]; v != 0 {
				r.out = utf8.AppendRune(r.out, rune(v))
				i += 2
				continue
			}
			r.bad()
			if isTrail(t) && t != '|' {
				i += 2 // 2バイト目になりうる値なら、2つで1文字として捨てる（Windows と同じ）。区切りの「|」は残す
			} else {
				i++
			}
			continue
		}
		if v := single[b]; v != 0 {
			r.out = utf8.AppendRune(r.out, v)
		} else {
			r.bad()
		}
		i++
	}
	return i
}

func (r *Reader) bad() {
	r.Invalid++
	r.out = utf8.AppendRune(r.out, utf8.RuneError)
}

// FirstUnencodable は CP932 にできない最初の文字を返す（全部できれば ok=true）。
func FirstUnencodable(s string) (rune, bool) {
	for _, c := range s {
		if c < 0x80 {
			continue
		}
		if _, ok := encode[c]; !ok {
			return c, false
		}
	}
	return 0, true
}

// ErrUnencodable は CP932 にできない文字を書こうとしたとき。
var ErrUnencodable = errors.New("Shift_JIS にできない文字があります")

// Writer は UTF-8 を受けとり、CP932 にして書く。途中で切れた UTF-8 は次の Write までとっておく。
// CP932 にできない文字が来たら ErrUnencodable を返す（呼ぶ側で、書く前に FirstUnencodable で確かめる）。
type Writer struct {
	dst  io.Writer
	rest []byte
	buf  []byte
}

func NewWriter(dst io.Writer) *Writer { return &Writer{dst: dst} }

func (w *Writer) Write(p []byte) (int, error) {
	data := p
	if len(w.rest) > 0 {
		data = append(w.rest, p...)
		w.rest = nil
	}
	w.buf = w.buf[:0]
	i := 0
	for i < len(data) {
		b := data[i]
		if b < 0x80 {
			w.buf = append(w.buf, b)
			i++
			continue
		}
		if !utf8.FullRune(data[i:]) {
			w.rest = append([]byte(nil), data[i:]...)
			break
		}
		c, size := utf8.DecodeRune(data[i:])
		code, ok := encode[c]
		if c == utf8.RuneError || !ok {
			return 0, ErrUnencodable
		}
		if code < 0x100 {
			w.buf = append(w.buf, byte(code))
		} else {
			w.buf = append(w.buf, byte(code>>8), byte(code))
		}
		i += size
	}
	if _, err := w.dst.Write(w.buf); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Encode は文字列を CP932 のバイト列にする（テストとデータづくり用）。
func Encode(s string) ([]byte, error) {
	var out []byte
	for _, c := range s {
		if c < 0x80 {
			out = append(out, byte(c))
			continue
		}
		code, ok := encode[c]
		if !ok {
			return nil, ErrUnencodable
		}
		if code < 0x100 {
			out = append(out, byte(code))
		} else {
			out = append(out, byte(code>>8), byte(code))
		}
	}
	return out, nil
}

// Close は、途中で切れた UTF-8 が残っていないかを確かめる（dst は閉じない）。
func (w *Writer) Close() error {
	if len(w.rest) > 0 {
		return ErrUnencodable
	}
	return nil
}
