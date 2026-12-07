package gen

import (
	"bytes"
	"strings"
	"testing"
)

func TestSameSeedSameData(t *testing.T) {
	var a, b, c bytes.Buffer
	Write(&a, Options{Rows: 500, Seed: 7, Broken: 0.01, Spacing: true})
	Write(&b, Options{Rows: 500, Seed: 7, Broken: 0.01, Spacing: true})
	Write(&c, Options{Rows: 500, Seed: 8, Broken: 0.01, Spacing: true})
	if !bytes.Equal(a.Bytes(), b.Bytes()) || bytes.Equal(a.Bytes(), c.Bytes()) {
		t.Fatal("seed どおりにならない")
	}
	lines := strings.Split(strings.TrimSuffix(a.String(), "\r\n"), "\r\n")
	if len(lines) != 501 || lines[0] != strings.Join(Header, ",") {
		t.Fatalf("%d 行", len(lines))
	}
}

func TestComma(t *testing.T) {
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -3000: "-3,000"} {
		if got := comma(in); got != want {
			t.Errorf("%d: %s", in, got)
		}
	}
}
