package convert

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

const head6 = "日付,店舗,区分,商品コード,商品名,金額\n"

// rowsCSV は n 行のデータ。edit で、行の番号（1から）ごとに商品名を変える。
func rowsCSV(n int, edit map[int]string) string {
	var b strings.Builder
	b.WriteString(head6)
	for i := 1; i <= n; i++ {
		name := "食パン"
		if s, ok := edit[i]; ok {
			name = s
		}
		fmt.Fprintf(&b, "2026/4/1,本店,通常,%d,%s,380\n", i, name)
	}
	return b.String()
}

func TestUnquotedCommaIsRejected(t *testing.T) {
	in := head6 + "2026/4/1,本店,通常,1,パン,1,200\n2026/4/1,本店,通常,2,パン,\"1,200\"\n2026/4/1,本店,通常,3,パン,380,\n"
	out, errs, st, err := run(t, load(t, cfgJSON), []byte(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Rows != 3 || st.Written != 1 || st.Rejected != 2 || st.Summary[0].Sums[0] != 1200 || strings.Contains(out, "パン,1\n") {
		t.Fatalf("%+v\n%s", st, out)
	}
	for _, want := range []string{"\n2,,\"2026/4/1,本店,通常,1,パン,1,200\",\"列が多すぎます（7列。見出しは6列", "\n4,,"} {
		if !strings.Contains(errs, want) {
			t.Errorf("%q がない:\n%s", want, errs)
		}
	}
}

func TestMissingLastColumnIsRejected(t *testing.T) {
	// 使わない列が欠けた行も、値がずれているかもしれないのではじく
	in := "日付,店舗,区分,商品コード,商品名,金額,備考\n2026/4/1,本店,通常,1,パン,100\n2026/4/1,本店,通常,2,パン,100,\n"
	_, errs, st, err := run(t, load(t, cfgJSON), []byte(in), Options{})
	if err != nil || st.Written != 1 || st.Rejected != 1 || !strings.Contains(errs, "列が足りません（6列。7列いります）") {
		t.Fatal(err, st, errs)
	}
}

func TestStrayQuoteLosesOnlyThatRow(t *testing.T) {
	cases := map[string]struct {
		edit map[int]string
		bad  []int // はじかれる行の番号（見出しを1行目と数える）
	}{
		"閉じない":      {map[int]string{10: `"食パン`}, []int{11}},
		"離れた所で閉じる":  {map[int]string{10: `"食パン`, 500: `食パン"`}, []int{11, 501}},
		"次の行で閉じる":   {map[int]string{10: `"食パン`, 11: `食パン"`}, []int{11, 12}},
		"正しい引用符が続く": {map[int]string{10: `"食パン`, 11: `"食パン"`}, []int{11}},
		"2つとも開く":    {map[int]string{10: `"食パン`, 20: `"食パン`}, []int{11, 21}},
		"最後の行":      {map[int]string{1000: `"食パン`}, []int{1001}},
		"閉じた後に文字":   {map[int]string{10: `"食"パン`}, []int{11}},
	}
	for name, c := range cases {
		out, errs, st, err := run(t, load(t, cfgJSON), []byte(rowsCSV(1000, c.edit)), Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if st.Rows != 1000 || st.Rejected != len(c.bad) || st.Written != 1000-len(c.bad) || strings.Count(out, "\n") != 1+st.Written {
			t.Errorf("%s: %+v", name, st)
		}
		for _, n := range c.bad {
			if !strings.Contains(errs, fmt.Sprintf("\n%d,,,\"CSV として読めません", n)) {
				t.Errorf("%s: %d 行目がない:\n%s", name, n, errs)
			}
		}
	}
}

func TestNewlineInsideValueStillWorks(t *testing.T) {
	js := strings.Replace(cfgJSON, `"columns": [`, `"columns": [{"name": "メモ", "from": "メモ"},`, 1)
	in := "メモ,日付,店舗,区分,商品コード,商品名,金額\n" +
		"\"1行目\n\n3行目, \"\"続き\"\"\",2026/4/1,本店,通常,1,\"カレー\nパン\",100\n" +
		"なし,2026/4/2,本店,通常,2,パン,200\n"
	out, errs, st, err := run(t, load(t, js), []byte(in), Options{})
	if err != nil || st.Rows != 2 || st.Written != 2 {
		t.Fatal(err, st, errs)
	}
	if !strings.Contains(out, "\"1行目 3行目, \"\"続き\"\"\",2026-04-01,本店,1,カレー パン,100\n") {
		t.Fatal(out)
	}
}

func TestStrayQuoteInHeaderStops(t *testing.T) {
	in := strings.Replace(rowsCSV(5, map[int]string{}), "金額\n", "\"金額\n", 1) + "2026/4/1,本店,通常,9,パン,380\"\n"
	if _, _, _, err := run(t, load(t, cfgJSON), []byte(in), Options{}); err == nil || !strings.Contains(err.Error(), "見出しの行が読めません") {
		t.Fatal(err)
	}
	in = "日付,店舗,区分,商品コード,商品名,\"金額\"\n2026/4/1,本店,通常,1,パン,100\n"
	if _, _, st, err := run(t, load(t, cfgJSON), []byte(in), Options{}); err != nil || st.Written != 1 {
		t.Fatal(err)
	}
}

// 決まりどおりの CSV は、標準の encoding/csv と同じに読む。
func TestSameAsStandardReader(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	parts := []string{"あ", "a", " ", "\"", "\n", "7"}
	for n := 0; n < 3000; n++ {
		cols := 2 + rnd.IntN(4)
		var b strings.Builder
		w := csv.NewWriter(&b)
		w.UseCRLF = rnd.IntN(2) == 0
		for i := 0; i < 6; i++ {
			rec := make([]string, cols)
			for j := range rec {
				for k := rnd.IntN(5); k > 0; k-- {
					rec[j] += parts[rnd.IntN(len(parts))]
				}
				if rnd.IntN(6) == 0 {
					rec[j] += ",z"
				}
			}
			w.Write(rec)
		}
		w.Flush()
		want, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		r := &recordReader{br: bufio.NewReaderSize(strings.NewReader(b.String()), 16), comma: ','}
		var got [][]string
		for {
			_, rec, err := r.read(cols, func([]string) bool { return false })
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%v: %q", err, b.String())
			}
			got = append(got, append([]string{}, rec...))
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q\ngot  %q\nwant %q", b.String(), got, want)
		}
	}
}
