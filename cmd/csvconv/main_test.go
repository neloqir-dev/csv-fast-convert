package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"neloqir.dev/csvconv/internal/sjis"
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

const headPos = "日付,店舗,伝票番号,区分,商品コード,商品名,数量,金額,税率,支払方法\n"

// stderrOf は f を動かし、画面（標準エラー）に出た文字を返す。
func stderrOf(t *testing.T, f func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	ferr := f()
	os.Stderr = old
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b), ferr
}

func TestRefusesSameFileByAnotherName(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "pos.csv")
	src := headPos + "2026/4/1,本店,1,通常,1,パン,1,100,8%,現金\n"
	write(t, in, src)
	// 大文字と小文字を区別しない機械では POS.csv が同じファイル。どの機械でも試せるよう、同じファイルの別の名前（ハードリンク）でも見る
	link := filepath.Join(d, "link.csv")
	if err := os.Link(in, link); err != nil {
		t.Skip(err)
	}
	outs := [][]string{{"-out", link}, {"-out", filepath.Join(d, "o.csv"), "-errors", link}}
	upper := filepath.Join(d, "POS.csv")
	if _, err := os.Stat(upper); err == nil {
		outs = append(outs, []string{"-out", upper})
	}
	for _, o := range outs {
		err := runConvert(append([]string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-overwrite"}, o...))
		if err == nil || !strings.Contains(err.Error(), "元のファイルと同じ") {
			t.Errorf("%v: %v", o, err)
		}
	}
	if b, _ := os.ReadFile(in); string(b) != src {
		t.Fatal("元のファイルが変わった")
	}
}

func TestOldErrorListIsRemoved(t *testing.T) {
	d := t.TempDir()
	in, out := filepath.Join(d, "pos.csv"), filepath.Join(d, "out.csv")
	args := []string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", out, "-overwrite"}
	write(t, in, headPos+"2026/02/30,本店,1,通常,1,パン,1,100,8%,現金\n")
	if err := runConvert(args); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files(t, d), " "); got != "out.csv out.errors.csv out.summary.csv pos.csv" {
		t.Fatal(got)
	}
	write(t, in, headPos+"2026/02/28,本店,1,通常,1,パン,1,100,8%,現金\n")
	msg, err := stderrOf(t, func() error { return runConvert(args) })
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files(t, d), " "); got != "out.csv out.summary.csv pos.csv" {
		t.Fatal(got)
	}
	if !strings.Contains(msg, "前の回のはじいた行の一覧を消しました") {
		t.Error(msg)
	}
}

func TestInvalidByteMessageIsTrue(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "pos.csv")
	// 使わない列（備考）だけに、Shift_JIS として読めないバイト
	head, _ := sjis.Encode(strings.Replace(headPos, "\n", ",備考\n", 1) + "2026/4/1,本店,1,通常,1,パン,1,100,8%,現金,")
	write(t, in, string(head)+"\x85\x40\n")
	msg, err := stderrOf(t, func() error {
		return runConvert([]string{"-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", filepath.Join(d, "o.csv")})
	})
	if err != nil || !strings.Contains(msg, "書いた 1・") || !strings.Contains(msg, "読めなかったバイト: 1") {
		t.Fatal(err, msg)
	}
	if strings.Contains(msg, "その行ははじきました") || !strings.Contains(msg, "使わない列") {
		t.Error(msg)
	}
}
