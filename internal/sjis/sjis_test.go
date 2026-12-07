package sjis

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"testing/iotest"
)

func decodeAll(t *testing.T, b []byte, oneByte bool) (string, int) {
	t.Helper()
	var src io.Reader = bytes.NewReader(b)
	if oneByte {
		src = iotest.OneByteReader(src)
	}
	r := NewReader(src)
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), r.Invalid
}

// 表の全部の文字が、表どおりに読める（Python の cp932 と同じ）
func TestDecodeWholeTable(t *testing.T) {
	var in []byte
	var want []rune
	for i := 0; i+4 <= len(decodeBin); i += 4 {
		code := binary.BigEndian.Uint16(decodeBin[i:])
		if code < 0x100 {
			in = append(in, byte(code))
		} else {
			in = append(in, byte(code>>8), byte(code))
		}
		want = append(want, rune(binary.BigEndian.Uint16(decodeBin[i+2:])))
	}
	for _, one := range []bool{false, true} {
		got, bad := decodeAll(t, in, one)
		if bad != 0 || got != string(want) {
			t.Fatalf("oneByte=%v: 表どおりに読めない（読めないバイト %d）", one, bad)
		}
	}
}

func TestDecodeJapanese(t *testing.T) {
	s := "日付,商品名,金額\r\n2026/04/01,食パン（1斤）,\"1,140\"\r\n①髙﨑～ｱｲｳ\r\n"
	b, err := Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []bool{false, true} {
		got, bad := decodeAll(t, b, one)
		if got != s || bad != 0 {
			t.Fatalf("oneByte=%v: %q", one, got)
		}
	}
}

// 壊れたバイトは U+FFFD にし、後ろの「,」を巻きこまない
func TestDecodeInvalid(t *testing.T) {
	cases := []struct {
		in   []byte
		want string
		bad  int
	}{
		{[]byte{0x81, ','}, "�,", 1},
		{[]byte{'a', 0x81}, "a�", 1},       // 最後で切れた1バイト目
		{[]byte{0x85, 0x40, ','}, "�,", 1}, // 表にない2バイト
		{[]byte{0xEB, 0x9F, 'x'}, "�x", 1}, // 2バイト目が漢字の側の値（2つで1文字として捨てる）
		{[]byte("ok"), "ok", 0},
	}
	for _, c := range cases {
		got, bad := decodeAll(t, c.in, false)
		if got != c.want || bad != c.bad {
			t.Errorf("% X: got %q (%d), want %q (%d)", c.in, got, bad, c.want, c.bad)
		}
	}
}

func TestWriterSplitRune(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	s := []byte("金額①ｱ")
	for i := range s { // 1バイトずつ書いても、文字が切れない
		if _, err := w.Write(s[i : i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	want, _ := Encode("金額①ｱ")
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("% X", buf.Bytes())
	}
}

func TestUnencodable(t *testing.T) {
	if c, ok := FirstUnencodable("吉野家と𠮷野家"); ok || c != '𠮷' {
		t.Fatalf("%c %v", c, ok)
	}
	if _, ok := FirstUnencodable("髙島屋①"); !ok {
		t.Fatal("cp932 の文字なのに、できないと言った")
	}
	w := NewWriter(io.Discard)
	if _, err := w.Write([]byte("𠮷")); !errors.Is(err, ErrUnencodable) {
		t.Fatal(err)
	}
	w = NewWriter(io.Discard)
	w.Write([]byte("金")[:2])
	if w.Close() == nil {
		t.Fatal("切れた文字が残っているのに Close が通った")
	}
}
