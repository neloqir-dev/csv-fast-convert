//go:build js && wasm

// ブラウザのデモ用。コマンドと同じ変換（internal/convert）を、ブラウザの中で動かす。ファイルはどこにも送らない。
package main

import (
	"bytes"
	"strings"
	"syscall/js"
	"time"

	"neloqir.dev/csvconv/internal/convert"
	"neloqir.dev/csvconv/internal/gen"
	"neloqir.dev/csvconv/internal/sjis"
)

func bytesToJS(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}

// csvconvConvert(input: Uint8Array, configJSON: string)
func convertJS(_ js.Value, args []js.Value) any {
	res := map[string]any{}
	in := make([]byte, args[0].Get("length").Int())
	js.CopyBytesToGo(in, args[0])
	cfg, err := convert.LoadConfig(strings.NewReader(args[1].String()))
	if err != nil {
		res["error"] = err.Error()
		return res
	}
	var out, errs, sum bytes.Buffer
	start := time.Now()
	st, err := convert.Run(cfg, bytes.NewReader(in), &out, &errs, convert.Options{MaxErrors: 0})
	ms := float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		res["error"] = err.Error()
		return res
	}
	if cfg.Summary != nil {
		convert.WriteSummary(&sum, cfg, st)
	}
	res["output"] = bytesToJS(out.Bytes())
	res["outputEncoding"] = cfg.Output.Encoding
	res["errors"] = bytesToJS(errs.Bytes()) // 文字列にすると、JS 側で先頭の BOM が落ちる
	res["summary"] = bytesToJS(sum.Bytes())
	res["ms"] = ms
	res["warnings"] = strings.Join(st.Warnings, "。")
	res["stats"] = map[string]any{
		"encoding": st.Encoding, "rows": st.Rows, "written": st.Written, "skipped": st.Skipped,
		"rejected": st.Rejected, "invalidBytes": st.InvalidBytes, "bytes": len(in),
	}
	return res
}

// csvconvGen(rows: number, seed: number) → Uint8Array（Shift_JIS）
func genJS(_ js.Value, args []js.Value) any {
	var buf bytes.Buffer
	w := sjis.NewWriter(&buf)
	gen.Write(w, gen.Options{Rows: args[0].Int(), Seed: uint64(args[1].Int()), Broken: 0.001, Spacing: true})
	return bytesToJS(buf.Bytes())
}

// csvconvDecode(bytes: Uint8Array) → string（Shift_JIS の出力を画面に出すため）
func decodeJS(_ js.Value, args []js.Value) any {
	in := make([]byte, args[0].Get("length").Int())
	js.CopyBytesToGo(in, args[0])
	var out bytes.Buffer
	out.ReadFrom(sjis.NewReader(bytes.NewReader(in)))
	return out.String()
}

func main() {
	js.Global().Set("csvconvConvert", js.FuncOf(convertJS))
	js.Global().Set("csvconvGen", js.FuncOf(genJS))
	js.Global().Set("csvconvDecode", js.FuncOf(decodeJS))
	if g := js.Global(); g.Get("dispatchEvent").Type() == js.TypeFunction { // テスト（Node）には無い
		g.Call("dispatchEvent", g.Get("Event").New("csvconv-ready"))
	}
	select {}
}
