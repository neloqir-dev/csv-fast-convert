// Package convert は、CSV を設定どおりに読みかえて書き出す。
// 1行ずつ読んで1行ずつ書くので、ファイルが大きくても使うメモリはほぼ変わらない（集計を除く）。
package convert

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"neloqir.dev/csvconv/internal/sjis"
)

// Options は実行ごとに変えるもの。
type Options struct {
	MaxErrors int // はじいた行がこれをこえたら止める（0 は止めない）
}

// Stats は1回の変換の結果。
type Stats struct {
	Encoding     string // 読んだ文字コード（auto のときは見分けた結果）
	BytesRead    int64
	Rows         int // 見出しを除いた行の数
	Written      int
	Skipped      int      // skip_rows_where に当てはまった行
	Rejected     int      // はじいた行
	InvalidBytes int      // Shift_JIS として読めなかったバイト
	Warnings     []string // 止めはしないが、知らせること
	Summary      []SummaryRow
}

// SummaryRow は集計の1行。
type SummaryRow struct {
	Keys  []string
	Sums  []int64
	Count int
}

// ErrTooManyErrors は、はじいた行が MaxErrors をこえたとき。
var ErrTooManyErrors = errors.New("はじいた行が多すぎるので止めました（設定か、元のファイルを確かめてください）")

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// Run は in を読み、out に書く。errOut には、はじいた行（行番号・列・値・理由）を書く（nil なら書かない）。
func Run(cfg *Config, in io.Reader, out io.Writer, errOut io.Writer, opt Options) (*Stats, error) {
	st := &Stats{}
	cr := &countingReader{r: in}
	br := bufio.NewReaderSize(cr, 1<<20)

	enc := cfg.Input.Encoding
	head, _ := br.Peek(64 * 1024)
	if bytes.HasPrefix(head, []byte("\xEF\xBB\xBF")) {
		if enc == "shift_jis" {
			return st, errors.New("UTF-8 の印（BOM）があります。input.encoding を utf-8 か auto にしてください")
		}
		enc = "utf-8"
		br.Discard(3)
	} else if enc == "auto" {
		enc = "utf-8"
		if !validPrefix(head) {
			enc = "shift_jis"
		}
	}
	st.Encoding = enc

	var src io.Reader = br
	var dec *sjis.Reader
	if enc == "shift_jis" {
		dec = sjis.NewReader(br)
		src = bufio.NewReaderSize(dec, 1<<20)
	}
	lines := bufio.NewReaderSize(src, 64*1024)
	for i := 0; i < cfg.Input.SkipLines; i++ {
		if _, err := lines.ReadString('\n'); err != nil {
			return st, fmt.Errorf("見出しの前の %d 行を飛ばす途中で、ファイルが終わりました", cfg.Input.SkipLines)
		}
	}

	r := &recordReader{br: lines, comma: cfg.Input.Delimiter[0], line: cfg.Input.SkipLines}
	headLine, header, err := r.read(0, func([]string) bool { return false })
	if err != nil {
		if err == io.EOF {
			return st, errors.New("ファイルが空です")
		}
		return st, fmt.Errorf("見出しの行が読めません: %w", err)
	}
	header = append([]string(nil), header...) // 入れ物は、次の行を読むと使い回される
	cols := len(header)
	if r.line > headLine && cols > 1 {
		for _, s := range r.ahead {
			if len(splitLoose(s, r.comma)) >= cols {
				return st, fmt.Errorf("見出しの行が読めません: %w", errQuote) // データの行を巻きこんでいる
			}
		}
	}
	index := map[string]int{}
	dups := map[string]bool{}
	for i, h := range header {
		h = trimSpace(strings.TrimPrefix(h, "\uFEFF"))
		if _, dup := index[h]; dup {
			dups[h] = true
		} else {
			index[h] = i
		}
	}
	plan, err := makePlan(cfg, index, header)
	if err != nil {
		return st, err
	}
	warn := func(name string) {
		if dups[name] {
			dups[name] = false // 1つの見出しにつき1回だけ
			st.Warnings = append(st.Warnings, fmt.Sprintf("見出し「%s」が2つ以上あります。いちばん左の列を使いました", name))
		}
	}
	for _, c := range cfg.Columns {
		warn(c.From)
	}
	for _, m := range cfg.Skip {
		warn(m.From)
	}

	// 書く側
	var sjw *sjis.Writer
	bw := bufio.NewWriterSize(out, 1<<20)
	var w io.Writer = bw
	switch cfg.Output.Encoding {
	case "utf-8-bom":
		bw.WriteString("\uFEFF")
	case "shift_jis":
		sjw = sjis.NewWriter(bw)
		w = sjw
	}
	cw := csv.NewWriter(w)
	cw.Comma = ','
	cw.UseCRLF = cfg.Output.Newline == "crlf"
	names := make([]string, len(cfg.Columns))
	for i, c := range cfg.Columns {
		names[i] = c.Name
	}
	if err := cw.Write(names); err != nil {
		return st, err
	}

	var ew *csv.Writer
	var ebw *bufio.Writer
	if errOut != nil {
		ebw = bufio.NewWriter(errOut)
		ebw.WriteString("\uFEFF")
		ew = csv.NewWriter(ebw)
		ew.UseCRLF = true
		ew.Write([]string{"行", "列", "値", "理由"})
	}
	reject := func(line int, col, val, reason string) error {
		st.Rejected++
		if ew != nil {
			ew.Write([]string{strconv.Itoa(line), col, formulaSafeUnlessNumber(clip(val, 100)), reason})
		}
		if opt.MaxErrors > 0 && st.Rejected > opt.MaxErrors {
			return ErrTooManyErrors
		}
		return nil
	}

	agg := newAggregator(cfg)
	row := make([]string, len(cfg.Columns))
	ints := make([]int64, len(cfg.Columns))
	looksLikeRow := func(rec []string) bool {
		if cols < 2 || len(rec) != cols || allEmpty(rec) {
			return false
		}
		if plan.skip(rec) {
			return true
		}
		for i, c := range cfg.Columns {
			if _, _, err := convertValue(c, rec[plan.from[i]], cfg); err != nil {
				return false
			}
		}
		return true
	}
	for {
		line, rec, err := r.read(cols, looksLikeRow)
		if err == io.EOF {
			break
		}
		if err == errBareQuote || err == errQuote {
			st.Rows++
			if e := reject(line, "", "", "CSV として読めません（"+err.Error()+"）"); e != nil {
				return finish(st, dec, cw, sjw, bw, ew, ebw, agg, e)
			}
			continue
		}
		if err != nil {
			return finish(st, dec, cw, sjw, bw, ew, ebw, agg, err)
		}
		if len(rec) != cols && allEmpty(rec) {
			continue // 空の行は数えない
		}
		st.Rows++

		// 列の数が見出しとちがう行は、値が横にずれているかもしれないので、書かない
		if len(rec) != cols {
			why := fmt.Sprintf("列が足りません（%d列。%d列いります）", len(rec), cols)
			if len(rec) > cols {
				why = fmt.Sprintf("列が多すぎます（%d列。見出しは%d列。「,」などの区切りの文字が入った値は「\"」で囲みます）", len(rec), cols)
			}
			if e := reject(line, "", strings.Join(rec, cfg.Input.Delimiter), why); e != nil {
				return finish(st, dec, cw, sjw, bw, ew, ebw, agg, e)
			}
			continue
		}
		if plan.skip(rec) {
			st.Skipped++
			continue
		}
		ok := true
		for i, c := range cfg.Columns {
			raw := rec[plan.from[i]]
			v, n, rerr := convertValue(c, raw, cfg)
			if rerr == nil && strings.ContainsRune(raw, utf8.RuneError) {
				rerr = errBadChar
			}
			if rerr == nil && sjw != nil {
				if bad, fine := sjis.FirstUnencodable(v); !fine {
					rerr = fmt.Errorf("Shift_JIS にできない文字「%c」（U+%04X）があります", bad, bad)
				}
			}
			if rerr != nil {
				ok = false
				if e := reject(line, c.Name, raw, rerr.Error()); e != nil {
					return finish(st, dec, cw, sjw, bw, ew, ebw, agg, e)
				}
				break
			}
			row[i] = v
			ints[i] = n
		}
		if !ok {
			continue
		}
		if err := cw.Write(row); err != nil {
			return finish(st, dec, cw, sjw, bw, ew, ebw, agg, err)
		}
		st.Written++
		agg.add(row, ints)
	}
	return finish(st, dec, cw, sjw, bw, ew, ebw, agg, nil)
}

func finish(st *Stats, dec *sjis.Reader, cw *csv.Writer, sjw *sjis.Writer, bw *bufio.Writer, ew *csv.Writer, ebw *bufio.Writer, agg *aggregator, runErr error) (*Stats, error) {
	if dec != nil {
		st.InvalidBytes = dec.Invalid
	}
	cw.Flush()
	err := cw.Error()
	if err == nil && sjw != nil {
		err = sjw.Close()
	}
	if err == nil {
		err = bw.Flush()
	}
	if ew != nil {
		ew.Flush()
		if e := ebw.Flush(); err == nil {
			err = e
		}
	}
	if runErr == nil && agg != nil {
		st.Summary, runErr = agg.rows()
	}
	if runErr != nil {
		return st, runErr
	}
	return st, err
}

type plan struct {
	from  []int
	skipI []int
	skipV []map[string]bool
}

func (p *plan) skip(rec []string) bool {
	for k, i := range p.skipI {
		if p.skipV[k][trimSpace(rec[i])] {
			return true
		}
	}
	return false
}

func makePlan(cfg *Config, index map[string]int, header []string) (*plan, error) {
	p := &plan{from: make([]int, len(cfg.Columns))}
	var missing []string
	look := func(name string) int {
		i, ok := index[name]
		if !ok {
			missing = append(missing, name)
			return 0
		}
		return i
	}
	for i, c := range cfg.Columns {
		p.from[i] = look(c.From)
	}
	for _, m := range cfg.Skip {
		p.skipI = append(p.skipI, look(m.From))
		set := map[string]bool{}
		for _, v := range m.Equals {
			set[trimSpace(v)] = true
		}
		p.skipV = append(p.skipV, set)
	}
	if len(missing) > 0 {
		have := make([]string, len(header))
		for i, h := range header {
			have[i] = "「" + trimSpace(strings.TrimPrefix(h, "\uFEFF")) + "」"
		}
		return nil, fmt.Errorf("元のファイルに見出し「%s」がありません。あるのは %s です",
			strings.Join(missing, "」「"), strings.Join(have, ""))
	}
	return p, nil
}

func convertValue(c Column, raw string, cfg *Config) (string, int64, error) {
	if trimSpace(raw) == "" {
		if c.Required {
			return "", 0, errors.New("空です（必ず入る列です）")
		}
		return "", 0, nil
	}
	switch c.Type {
	case "int":
		n, err := parseInt(raw)
		if err != nil {
			return "", 0, err
		}
		return strconv.FormatInt(n, 10), n, nil
	case "date":
		t, err := parseDate(raw)
		if err != nil {
			return "", 0, err
		}
		return formatDate(t, cfg.Output.DateFormat), 0, nil
	case "code":
		v := normalizeCode(raw)
		if *cfg.Output.FormulaSafe {
			v = formulaSafe(v)
		}
		return v, 0, nil
	default:
		v := normalizeText(raw)
		if *cfg.Output.FormulaSafe {
			v = formulaSafe(v)
		}
		return v, 0, nil
	}
}

func formatDate(t time.Time, f string) string {
	b := make([]byte, 0, 10)
	b = appendPad(b, t.Year(), 4)
	if f != "yyyymmdd" {
		b = append(b, f[4])
	}
	b = appendPad(b, int(t.Month()), 2)
	if f != "yyyymmdd" {
		b = append(b, f[4])
	}
	b = appendPad(b, t.Day(), 2)
	return string(b)
}

func appendPad(b []byte, v, width int) []byte {
	s := strconv.Itoa(v)
	for i := len(s); i < width; i++ {
		b = append(b, '0')
	}
	return append(b, s...)
}

func validPrefix(b []byte) bool {
	// 途中で切れた最後の文字は見ない
	for i := 0; i < 3 && len(b) > 0; i++ {
		if utf8.Valid(b) {
			return true
		}
		b = b[:len(b)-1]
	}
	return utf8.Valid(b)
}

func allEmpty(rec []string) bool {
	for _, v := range rec {
		if trimSpace(v) != "" {
			return false
		}
	}
	return true
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// ---- 集計 ----

type aggregator struct {
	by, sum []int
	groups  map[string]*SummaryRow
	over    bool
}

func newAggregator(cfg *Config) *aggregator {
	if cfg.Summary == nil {
		return nil
	}
	pos := map[string]int{}
	for i, c := range cfg.Columns {
		pos[c.Name] = i
	}
	a := &aggregator{groups: map[string]*SummaryRow{}}
	for _, n := range cfg.Summary.By {
		a.by = append(a.by, pos[n])
	}
	for _, n := range cfg.Summary.Sum {
		a.sum = append(a.sum, pos[n])
	}
	return a
}

func (a *aggregator) add(row []string, ints []int64) {
	if a == nil {
		return
	}
	var kb strings.Builder
	for _, i := range a.by {
		kb.WriteString(row[i])
		kb.WriteByte(0)
	}
	k := kb.String()
	g := a.groups[k]
	if g == nil {
		keys := make([]string, len(a.by))
		for j, i := range a.by {
			keys[j] = row[i]
		}
		g = &SummaryRow{Keys: keys, Sums: make([]int64, len(a.sum))}
		a.groups[k] = g
	}
	g.Count++
	for j, i := range a.sum {
		v := ints[i]
		s := g.Sums[j]
		if (v > 0 && s > math.MaxInt64-v) || (v < 0 && s < math.MinInt64-v) {
			a.over = true
		}
		g.Sums[j] = s + v
	}
}

func (a *aggregator) rows() ([]SummaryRow, error) {
	if a == nil {
		return nil, nil
	}
	if a.over {
		return nil, errors.New("集計の合計が大きすぎて、計算できませんでした")
	}
	out := make([]SummaryRow, 0, len(a.groups))
	for _, g := range a.groups {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		for k := range out[i].Keys {
			if out[i].Keys[k] != out[j].Keys[k] {
				return out[i].Keys[k] < out[j].Keys[k]
			}
		}
		return false
	})
	return out, nil
}

// WriteSummary は集計を CSV で書く（UTF-8・BOM 付き。表計算ソフトでそのまま開けるように）。
func WriteSummary(w io.Writer, cfg *Config, st *Stats) error {
	bw := bufio.NewWriter(w)
	bw.WriteString("\uFEFF")
	cw := csv.NewWriter(bw)
	cw.UseCRLF = true
	head := append(append([]string{}, cfg.Summary.By...), cfg.Summary.Sum...)
	head = append(head, "行数")
	cw.Write(head)
	for _, g := range st.Summary {
		rec := append([]string{}, g.Keys...)
		for _, s := range g.Sums {
			rec = append(rec, strconv.FormatInt(s, 10))
		}
		rec = append(rec, strconv.Itoa(g.Count))
		cw.Write(rec)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	return bw.Flush()
}
