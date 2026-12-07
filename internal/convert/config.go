package convert

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Config は変換の決まり（JSON で書く）。
type Config struct {
	Input struct {
		Encoding  string `json:"encoding"`   // auto（初め）/ utf-8 / shift_jis
		Delimiter string `json:"delimiter"`  // 初めは ","。タブは "\t"
		SkipLines int    `json:"skip_lines"` // 見出しの前にある行（タイトルなど）の数
	} `json:"input"`
	Output struct {
		Encoding    string `json:"encoding"`     // utf-8（初め）/ utf-8-bom / shift_jis
		Newline     string `json:"newline"`      // crlf（初め）/ lf
		DateFormat  string `json:"date_format"`  // yyyy-mm-dd（初め）/ yyyy/mm/dd / yyyymmdd
		FormulaSafe *bool  `json:"formula_safe"` // 文字の列の先頭の = + - @ に「'」を付ける（初めは true）
	} `json:"output"`
	Columns []Column `json:"columns"`
	Skip    []Match  `json:"skip_rows_where"` // 当てはまる行は、書かずに数だけ数える（取消の伝票など）
	Summary *Summary `json:"summary"`
}

// Column は出す列1つ。
type Column struct {
	Name     string `json:"name"`     // 出す見出し
	From     string `json:"from"`     // 元の見出し
	Type     string `json:"type"`     // text / code / int / date
	Required bool   `json:"required"` // 空ならはじく
}

// Match は「列 From の値（前後の空白を取ったもの）が Equals のどれか」。
type Match struct {
	From   string   `json:"from"`
	Equals []string `json:"equals"`
}

// Summary は集計。By の列ごとに、Sum の列（int の列）を足す。どちらも出す側の見出しで書く。
type Summary struct {
	By  []string `json:"by"`
	Sum []string `json:"sum"`
}

// LoadConfig は JSON を読み、足りないところを初めの値にして、おかしなところがあればまとめて返す。
func LoadConfig(r io.Reader) (*Config, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("設定の JSON が読めません: %w", err)
	}
	return &c, c.normalize()
}

func (c *Config) normalize() error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }

	c.Input.Encoding = strings.ToLower(c.Input.Encoding)
	switch c.Input.Encoding {
	case "":
		c.Input.Encoding = "auto"
	case "auto", "utf-8", "shift_jis":
	case "utf8":
		c.Input.Encoding = "utf-8"
	case "sjis", "cp932", "shift-jis":
		c.Input.Encoding = "shift_jis"
	default:
		add("input.encoding は auto・utf-8・shift_jis のどれかです（%q）", c.Input.Encoding)
	}
	switch c.Input.Delimiter {
	case "":
		c.Input.Delimiter = ","
	case ",", "\t", ";", "|":
	default:
		add("input.delimiter は「,」「\\t」「;」「|」のどれかです")
	}
	if c.Input.SkipLines < 0 || c.Input.SkipLines > 100 {
		add("input.skip_lines は 0〜100 です")
	}

	c.Output.Encoding = strings.ToLower(c.Output.Encoding)
	switch c.Output.Encoding {
	case "":
		c.Output.Encoding = "utf-8"
	case "utf-8", "utf-8-bom", "shift_jis":
	case "sjis", "cp932", "shift-jis":
		c.Output.Encoding = "shift_jis"
	default:
		add("output.encoding は utf-8・utf-8-bom・shift_jis のどれかです（%q）", c.Output.Encoding)
	}
	switch c.Output.Newline {
	case "":
		c.Output.Newline = "crlf"
	case "crlf", "lf":
	default:
		add("output.newline は crlf か lf です")
	}
	switch c.Output.DateFormat {
	case "":
		c.Output.DateFormat = "yyyy-mm-dd"
	case "yyyy-mm-dd", "yyyy/mm/dd", "yyyymmdd":
	default:
		add("output.date_format は yyyy-mm-dd・yyyy/mm/dd・yyyymmdd のどれかです")
	}
	if c.Output.FormulaSafe == nil {
		t := true
		c.Output.FormulaSafe = &t
	}

	if len(c.Columns) == 0 {
		add("columns が空です")
	}
	names := map[string]string{}
	for i := range c.Columns {
		col := &c.Columns[i]
		if col.Name == "" {
			add("columns の %d 番目に name がありません", i+1)
		}
		if col.From == "" {
			col.From = col.Name
		}
		if col.Type == "" {
			col.Type = "text"
		}
		switch col.Type {
		case "text", "code", "int", "date":
		default:
			add("列「%s」の type は text・code・int・date のどれかです（%q）", col.Name, col.Type)
		}
		if _, dup := names[col.Name]; dup {
			add("出す見出し「%s」が2つあります", col.Name)
		}
		names[col.Name] = col.Type
	}
	for _, m := range c.Skip {
		if m.From == "" || len(m.Equals) == 0 {
			add("skip_rows_where には from と equals を書きます")
		}
	}
	if s := c.Summary; s != nil {
		if len(s.By) == 0 || len(s.Sum) == 0 {
			add("summary には by と sum を書きます")
		}
		for _, n := range s.By {
			if _, ok := names[n]; !ok {
				add("summary.by の「%s」が columns にありません", n)
			}
		}
		for _, n := range s.Sum {
			if t, ok := names[n]; !ok {
				add("summary.sum の「%s」が columns にありません", n)
			} else if t != "int" {
				add("summary.sum の「%s」は int の列ではありません", n)
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("設定に直すところがあります:\n- %s", strings.Join(errs, "\n- "))
	}
	return nil
}
