package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestGenThenConvert(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "pos.csv")
	out := filepath.Join(d, "uriage.csv")
	if err := runGen([]string{"-rows", "3000", "-out", in, "-seed", "3"}); err != nil {
		t.Fatal(err)
	}
	if err := runConvert([]string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", out}); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(files(t, d), " ")
	for _, want := range []string{"uriage.csv", "uriage.summary.csv", "uriage.errors.csv"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s がない: %s", want, got)
		}
	}
	if strings.Contains(got, ".tmp") {
		t.Errorf("仮のファイルが残った: %s", got)
	}
	b, _ := os.ReadFile(out)
	if !strings.HasPrefix(string(b), "\uFEFF売上日,店舗,伝票番号") {
		t.Errorf("%.60s", b)
	}
	// 2回目は、上書きしない
	err := runConvert([]string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", out})
	if err == nil || !strings.Contains(err.Error(), "すでにあります") {
		t.Fatal(err)
	}
}

func TestRefusesToOverwriteInput(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "a.csv")
	write(t, in, "日付\n")
	err := runConvert([]string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", in, "-overwrite"})
	if err == nil || !strings.Contains(err.Error(), "元のファイルと同じ") {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(in)
	if string(b) != "日付\n" {
		t.Fatal("元のファイルが変わった")
	}
}

func TestNoHalfFileWhenStopped(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "pos.csv")
	out := filepath.Join(d, "out.csv")
	var b strings.Builder
	b.WriteString("日付,店舗,伝票番号,区分,商品コード,商品名,数量,金額,税率,支払方法\n")
	for i := 0; i < 50; i++ {
		b.WriteString("だめ,本店,1,通常,1,パン,1,100,8%,現金\n")
	}
	write(t, in, b.String())
	err := runConvert([]string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", out, "-max-errors", "10"})
	if err == nil {
		t.Fatal("止まらなかった")
	}
	got := strings.Join(files(t, d), " ")
	if got != "out.errors.csv pos.csv" {
		t.Fatalf("残ったファイル: %s", got)
	}
}

func TestMissingHeaderMessage(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "pos.csv")
	write(t, in, "日付,店名\n2026/4/1,本店\n")
	err := runConvert([]string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", filepath.Join(d, "o.csv")})
	if err == nil || !strings.Contains(err.Error(), "あるのは 「日付」「店名」") {
		t.Fatal(err)
	}
	if got := strings.Join(files(t, d), " "); got != "pos.csv" {
		t.Fatalf("残ったファイル: %s", got)
	}
}
