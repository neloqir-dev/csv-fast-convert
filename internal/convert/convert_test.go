package convert

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"neloqir.dev/csvconv/internal/sjis"
)

const cfgJSON = `{
  "input": {"encoding": "auto"},
  "output": {"encoding": "utf-8", "newline": "lf"},
  "columns": [
    {"name": "売上日", "from": "日付", "type": "date", "required": true},
    {"name": "店舗", "from": "店舗", "type": "text", "required": true},
    {"name": "商品コード", "from": "商品コード", "type": "code", "required": true},
    {"name": "商品名", "from": "商品名", "type": "text"},
    {"name": "金額", "from": "金額", "type": "int", "required": true}
  ],
  "skip_rows_where": [{"from": "区分", "equals": ["取消"]}],
  "summary": {"by": ["店舗"], "sum": ["金額"]}
}`

const src = "日付,店舗,区分,商品コード,商品名,金額\r\n" +
	"2026/4/1,駅前店,通常,000101,食パン（1斤）,\"1,140\"\r\n" +
	"令和8年4月2日,駅前店,返品,０００１０２,クロワッサン,△220\r\n" +
	"2026/4/2,本店,取消,000103,あんパン,180\r\n" +
	"2026/02/30,本店,通常,000104,メロンパン,200\r\n" +
	"2026/4/3,本店,通常,000105,\"カレー\r\nパン\",￥240\r\n" +
	"2026/4/3,本店,通常,,バゲット,320\r\n" +
	"2026/4/3,本店,通常,000107,=HYPERLINK(\"x\"),要確認\r\n" +
	"\r\n" +
	"2026/4/4,本店\r\n"

const wantOut = "売上日,店舗,商品コード,商品名,金額\n" +
	"2026-04-01,駅前店,000101,食パン（1斤）,1140\n" +
	"2026-04-02,駅前店,000102,クロワッサン,-220\n" +
	"2026-04-03,本店,000105,カレー パン,240\n"

func load(t *testing.T, js string) *Config {
	t.Helper()
	c, err := LoadConfig(strings.NewReader(js))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func run(t *testing.T, cfg *Config, in []byte, opt Options) (string, string, *Stats, error) {
	t.Helper()
	var out, errs bytes.Buffer
	st, err := Run(cfg, bytes.NewReader(in), &out, &errs, opt)
	return out.String(), errs.String(), st, err
}

func TestShiftJISAndUTF8GiveSameResult(t *testing.T) {
	sj, err := sjis.Encode(src)
	if err != nil {
		t.Fatal(err)
	}
	inputs := map[string][]byte{"shift_jis": sj, "utf-8": []byte(src), "utf-8-bom": append([]byte("\xEF\xBB\xBF"), src...)}
	for name, in := range inputs {
		out, errs, st, err := run(t, load(t, cfgJSON), in, Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if out != wantOut {
			t.Errorf("%s: 出力がちがう:\n%s", name, out)
		}
		wantEnc := "shift_jis"
		if name != "shift_jis" {
			wantEnc = "utf-8"
		}
		if st.Encoding != wantEnc || st.Rows != 8 || st.Written != 3 || st.Skipped != 1 || st.Rejected != 4 {
			t.Errorf("%s: %+v", name, st)
		}
		for _, want := range []string{
			"5,売上日,2026/02/30,ない日付です",
			"8,商品コード,,空です（必ず入る列です）", // 6〜7行目は1つの値の中の改行なので、1行ずれる
			"9,,,\"CSV として読めません（引用符で囲まれていない値の中に",
			"11,,\"2026/4/4,本店\",列が足りません（2列。6列いります）",
		} {
			if !strings.Contains(errs, want) {
				t.Errorf("%s: はじいた行に %q がない:\n%s", name, want, errs)
			}
		}
		if len(st.Summary) != 2 || st.Summary[0].Keys[0] != "本店" || st.Summary[0].Sums[0] != 240 || st.Summary[1].Sums[0] != 920 {
			t.Errorf("%s: 集計 %+v", name, st.Summary)
		}
	}
}

func TestShiftJISOutputAndUnencodable(t *testing.T) {
	js := strings.Replace(cfgJSON, `"encoding": "utf-8"`, `"encoding": "shift_jis"`, 1)
	in := "日付,店舗,区分,商品コード,商品名,金額\n2026/4/1,𠮷田店,通常,1,パン,100\n2026/4/1,髙橋店,通常,2,パン①,100\n"
	out, errs, st, err := run(t, load(t, js), []byte(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Written != 1 || st.Rejected != 1 || !strings.Contains(errs, "Shift_JIS にできない文字「𠮷」") {
		t.Fatalf("%+v\n%s", st, errs)
	}
	want, _ := sjis.Encode("売上日,店舗,商品コード,商品名,金額\n2026-04-01,髙橋店,2,パン①,100\n")
	if out != string(want) {
		t.Fatalf("% X", out)
	}
}

func TestBrokenShiftJISIsRejectedNotGarbled(t *testing.T) {
	in, _ := sjis.Encode("日付,店舗,区分,商品コード,商品名,金額\n2026/4/1,本店,通常,1,パン,100\n")
	tail, _ := sjis.Encode("店,通常,2,パン,100\n")
	in = append(append(in, "2026/4/1,\x85\x40"...), tail...)
	_, errs, st, err := run(t, load(t, cfgJSON), in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Written != 1 || st.Rejected != 1 || st.InvalidBytes != 1 || !strings.Contains(errs, "文字コードが読めない") {
		t.Fatalf("%+v\n%s", st, errs)
	}
}

func TestFormulaSafe(t *testing.T) {
	in := "日付,店舗,区分,商品コード,商品名,金額\n2026/4/1,=cmd|' /C calc'!A0,通常,1,@SUM(A1),-100\n"
	out, _, _, err := run(t, load(t, cfgJSON), []byte(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "'=cmd|' /C calc'!A0") || !strings.Contains(out, "'@SUM(A1),-100") {
		t.Fatal(out)
	}
	js := strings.Replace(cfgJSON, `"newline": "lf"`, `"newline": "lf", "formula_safe": false`, 1)
	out, _, _, _ = run(t, load(t, js), []byte(in), Options{})
	if !strings.Contains(out, ",=cmd") {
		t.Fatal(out)
	}
}

func TestSkipLinesAndTab(t *testing.T) {
	js := strings.Replace(cfgJSON, `"encoding": "auto"`, `"encoding": "utf-8", "delimiter": "\t", "skip_lines": 2`, 1)
	in := "売上一覧\n出力日 2026/4/5\n日付\t店舗\t区分\t商品コード\t商品名\t金額\n2026/4/1\t本店\t通常\t1\tパン\t100\n2026/4/1\t本店\t通常\t2\tパン\tx\n"
	out, errs, st, err := run(t, load(t, js), []byte(in), Options{})
	if err != nil || st.Written != 1 {
		t.Fatal(err, st)
	}
	if !strings.HasSuffix(out, "2026-04-01,本店,1,パン,100\n") || !strings.Contains(errs, "\n5,金額,x,") {
		t.Fatal(out, errs)
	}
}

func TestMissingHeader(t *testing.T) {
	_, _, _, err := run(t, load(t, cfgJSON), []byte("日付,店名,金額\n"), Options{})
	if err == nil || !strings.Contains(err.Error(), "「店舗」「商品コード」「商品名」「区分」がありません。あるのは 「日付」「店名」「金額」") {
		t.Fatal(err)
	}
}

func TestMaxErrorsStops(t *testing.T) {
	var b strings.Builder
	b.WriteString("日付,店舗,区分,商品コード,商品名,金額\n")
	for i := 0; i < 20; i++ {
		b.WriteString("だめ,本店,通常,1,パン,100\n")
	}
	_, _, st, err := run(t, load(t, cfgJSON), []byte(b.String()), Options{MaxErrors: 5})
	if !errors.Is(err, ErrTooManyErrors) || st.Rejected != 6 {
		t.Fatal(err, st)
	}
}

func TestBadQuoteIsRejectedAndContinues(t *testing.T) {
	in := "日付,店舗,区分,商品コード,商品名,金額\n2026/4/1,本店,通常,1,パ\"ン,100\n2026/4/2,本店,通常,2,パン,200\n"
	out, errs, st, err := run(t, load(t, cfgJSON), []byte(in), Options{})
	if err != nil || st.Written != 1 || st.Rejected != 1 || !strings.Contains(errs, "CSV として読めません") || !strings.Contains(out, "2026-04-02") {
		t.Fatal(err, st, out, errs)
	}
}

func TestConfigErrors(t *testing.T) {
	_, err := LoadConfig(strings.NewReader(`{"columns":[{"name":"a","type":"money"},{"name":"a"}],"output":{"encoding":"euc-jp"},"summary":{"by":["b"],"sum":["a"]}}`))
	if err == nil {
		t.Fatal("通ってしまった")
	}
	for _, want := range []string{"output.encoding", "type は text", "「a」が2つ", "summary.by の「b」", "「a」は int の列ではありません"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q がない: %v", want, err)
		}
	}
	if _, err := LoadConfig(strings.NewReader(`{"columns":[{"name":"a"}],"typo":1}`)); err == nil {
		t.Error("知らない項目を通した")
	}
}

func TestExampleConfigLoads(t *testing.T) {
	f, err := os.Open("../../examples/pos-to-uriage.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := LoadConfig(f); err != nil {
		t.Fatal(err)
	}
}

func TestFormulaInErrorListIsSafe(t *testing.T) {
	in := head6 + "2026/4/1,本店,通常,1,パン,=1+1\n2026/4/1,本店,通常,2,パン,@SUM(A1)\n2026/4/1,本店,通常,3,パン,\"\t=1\"\n" +
		"2026/4/1,本店,通常,4,パン,-1.5\n=1+1,本店\n2026/4/1,本店,通常,5,パン,要確認\n"
	_, errs, st, err := run(t, load(t, cfgJSON), []byte(in), Options{})
	if err != nil || st.Rejected != 6 {
		t.Fatal(err, st, errs)
	}
	for _, want := range []string{"2,金額,'=1+1,", "3,金額,'@SUM(A1),", "4,金額,'\t=1,", "5,金額,-1.5,", "6,,\"'=1+1,本店\",", "7,金額,要確認,"} {
		if !strings.Contains(errs, "\n"+want) {
			t.Errorf("%q がない:\n%q", want, errs)
		}
	}
}

func TestDuplicateHeaderWarns(t *testing.T) {
	in := "日付,店舗,区分,商品コード,商品名,金額,金額,備考,備考\n2026/4/1,本店,通常,1,パン,100,999,,\n"
	out, _, st, err := run(t, load(t, cfgJSON), []byte(in), Options{})
	if err != nil || !strings.HasSuffix(out, ",100\n") {
		t.Fatal(err, out)
	}
	// 使わない列（備考）が2つあっても、知らせない
	if len(st.Warnings) != 1 || !strings.Contains(st.Warnings[0], "「金額」が2つ以上あります") {
		t.Fatalf("%q", st.Warnings)
	}
}
