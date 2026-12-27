// csvconv は、レジや会計ソフトの CSV を、決まった形に読みかえるコマンド。
//
//	csvconv convert -config 設定.json -in 元.csv -out 出力.csv [-errors はじいた行.csv] [-summary 集計.csv] [-max-errors 1000] [-overwrite]
//	csvconv gen -rows 1000000 -out 見本.csv [-encoding shift_jis] [-seed 1] [-broken 0.001]
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"neloqir.dev/csvconv/internal/convert"
	"neloqir.dev/csvconv/internal/gen"
	"neloqir.dev/csvconv/internal/sjis"
)

func main() {
	removeTempsOnStop()
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "convert":
		err = runConvert(os.Args[2:])
	case "gen":
		err = runGen(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		var ue usageError
		if errors.As(err, &ue) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "止めました:", err)
		os.Exit(1)
	}
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usage() {
	fmt.Fprint(os.Stderr, `使い方:
  csvconv convert -config 設定.json -in 元.csv -out 出力.csv [-errors はじいた行.csv] [-summary 集計.csv] [-max-errors 1000] [-overwrite]
  csvconv gen -rows 1000000 -out 見本.csv [-encoding shift_jis|utf-8] [-seed 1] [-broken 0.001]
`)
}

func runConvert(args []string) error {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "設定の JSON")
	inPath := fs.String("in", "", "元の CSV")
	outPath := fs.String("out", "", "出力する CSV")
	errPath := fs.String("errors", "", "はじいた行を書く CSV（初めは <出力>.errors.csv）")
	sumPath := fs.String("summary", "", "集計を書く CSV（設定に summary があるとき。初めは <出力>.summary.csv）")
	maxErr := fs.Int("max-errors", 1000, "はじいた行がこれをこえたら止める（0 で止めない）")
	overwrite := fs.Bool("overwrite", false, "出力先がすでにあるとき、上書きする")
	if err := fs.Parse(args); err != nil {
		return usageError{err.Error()}
	}
	if *cfgPath == "" || *inPath == "" || *outPath == "" {
		return usageError{"-config・-in・-out は必ず書きます"}
	}
	if *errPath == "" {
		*errPath = trimExt(*outPath) + ".errors.csv"
	}
	cf, err := os.Open(*cfgPath)
	if err != nil {
		return err
	}
	cfg, err := convert.LoadConfig(cf)
	cf.Close()
	if err != nil {
		return err
	}
	if cfg.Summary != nil && *sumPath == "" {
		*sumPath = trimExt(*outPath) + ".summary.csv"
	}
	outs := []string{*outPath, *errPath}
	if cfg.Summary != nil {
		outs = append(outs, *sumPath)
	}
	if err := checkPaths(*inPath, outs, *overwrite); err != nil {
		return err
	}

	in, err := os.Open(*inPath)
	if err != nil {
		return err
	}
	defer in.Close()
	info, _ := in.Stat()

	// 書き終わるまでは仮の名前で書き、うまくいったときだけ本当の名前にする（途中で止まっても、半分のファイルを残さない）
	out, err := tempNear(*outPath)
	if err != nil {
		return err
	}
	ef, err := tempNear(*errPath)
	if err != nil {
		cleanup(out)
		return err
	}

	start := time.Now()
	st, runErr := convert.Run(cfg, in, out, ef, convert.Options{MaxErrors: *maxErr})
	elapsed := time.Since(start)
	if e := out.Close(); runErr == nil {
		runErr = e
	}
	if e := ef.Close(); runErr == nil {
		runErr = e
	}
	if runErr != nil {
		os.Remove(out.Name())
		if st != nil && st.Rejected > 0 {
			// 止めたときも、はじいた行の一覧は理由を調べるのに要るので残す
			os.Rename(ef.Name(), *errPath)
			fmt.Fprintf(os.Stderr, "はじいた行の一覧: %s\n", *errPath)
		} else {
			os.Remove(ef.Name())
		}
		return runErr
	}
	if err := os.Rename(out.Name(), *outPath); err != nil {
		return err
	}
	if st.Rejected > 0 {
		if err := os.Rename(ef.Name(), *errPath); err != nil {
			return err
		}
	} else {
		os.Remove(ef.Name())
		// 前の回の一覧が残っていると、まだはじいた行があるように見える（ここに来るのは -overwrite のときだけ）
		if err := os.Remove(*errPath); err == nil {
			fmt.Fprintf(os.Stderr, "前の回のはじいた行の一覧を消しました: %s\n", *errPath)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if cfg.Summary != nil {
		sf, err := tempNear(*sumPath)
		if err != nil {
			return err
		}
		if err := convert.WriteSummary(sf, cfg, st); err != nil {
			cleanup(sf)
			return err
		}
		if err := sf.Close(); err != nil {
			return err
		}
		if err := os.Rename(sf.Name(), *sumPath); err != nil {
			return err
		}
	}

	mb := float64(info.Size()) / 1e6
	fmt.Fprintf(os.Stderr, "読んだ文字コード: %s\n", st.Encoding)
	fmt.Fprintf(os.Stderr, "行: %d（書いた %d・飛ばした %d・はじいた %d）\n", st.Rows, st.Written, st.Skipped, st.Rejected)
	for _, w := range st.Warnings {
		fmt.Fprintf(os.Stderr, "注意: %s\n", w)
	}
	if st.InvalidBytes > 0 {
		fmt.Fprintf(os.Stderr, "Shift_JIS として読めなかったバイト: %d（出す列にある行は、はじきました。使わない列や、飛ばした行にあるものは、はじいていません）\n", st.InvalidBytes)
	}
	fmt.Fprintf(os.Stderr, "かかった時間: %.2f 秒（%.1f MB、1秒あたり %.0f 行）\n", elapsed.Seconds(), mb, float64(st.Rows)/elapsed.Seconds())
	fmt.Fprintf(os.Stderr, "出力: %s\n", *outPath)
	if st.Rejected > 0 {
		fmt.Fprintf(os.Stderr, "はじいた行の一覧: %s\n", *errPath)
	}
	if cfg.Summary != nil {
		fmt.Fprintf(os.Stderr, "集計: %s（%d 行）\n", *sumPath, len(st.Summary))
	}
	return nil
}

func runGen(args []string) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	rows := fs.Int("rows", 100000, "行の数")
	outPath := fs.String("out", "", "出力する CSV")
	encName := fs.String("encoding", "shift_jis", "shift_jis か utf-8")
	seed := fs.Uint64("seed", 1, "乱数のたね")
	broken := fs.Float64("broken", 0.001, "わざと壊す行の割合")
	overwrite := fs.Bool("overwrite", false, "出力先がすでにあるとき、上書きする")
	if err := fs.Parse(args); err != nil {
		return usageError{err.Error()}
	}
	if *outPath == "" || *rows < 1 {
		return usageError{"-out と 1 以上の -rows を書きます"}
	}
	if *encName != "shift_jis" && *encName != "utf-8" {
		return usageError{"-encoding は shift_jis か utf-8 です"}
	}
	if err := checkPaths("", []string{*outPath}, *overwrite); err != nil {
		return err
	}
	f, err := tempNear(*outPath)
	if err != nil {
		return err
	}
	var w io.Writer = f
	var sw *sjis.Writer
	if *encName == "shift_jis" {
		sw = sjis.NewWriter(f)
		w = sw
	}
	err = gen.Write(w, gen.Options{Rows: *rows, Seed: *seed, Broken: *broken, Spacing: true})
	if err == nil && sw != nil {
		err = sw.Close()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), *outPath)
}

func checkPaths(in string, outs []string, overwrite bool) error {
	var inAbs string
	var inInfo os.FileInfo
	if in != "" {
		inAbs, _ = filepath.Abs(in)
		inInfo, _ = os.Stat(in)
	}
	seen := map[string]bool{}
	for _, o := range outs {
		abs, _ := filepath.Abs(o)
		info, statErr := os.Stat(o)
		// 名前がちがっても同じファイルのことがある（大文字と小文字を区別しない機械の pos.csv と POS.csv、リンク）
		if abs == inAbs || (inInfo != nil && statErr == nil && os.SameFile(inInfo, info)) {
			return fmt.Errorf("出力先 %s が、元のファイルと同じです（元のファイルは書きかえません）", o)
		}
		if seen[abs] {
			return fmt.Errorf("出力先 %s が2回出てきます", o)
		}
		seen[abs] = true
		if statErr == nil && !overwrite {
			return fmt.Errorf("出力先 %s がすでにあります（上書きするなら -overwrite）", o)
		}
	}
	return nil
}

// temps は、作った仮のファイル。途中で止められたときに消す（名前を変えたあとのものは、もう無いので何も起きない）。
var (
	tempsMu sync.Mutex
	temps   []*os.File
)

// removeTempsOnStop は、Ctrl+C などで止められたとき、書きかけの仮のファイルを消してから終わるようにする。
// 強制終了（kill -9）や停電では動かない。
func removeTempsOnStop() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		sig := <-c
		tempsMu.Lock() // このあと新しい仮のファイルは作られない
		for _, f := range temps {
			if os.Remove(f.Name()) != nil {
				f.Close() // Windows では、開いているファイルを消せない
				os.Remove(f.Name())
			}
		}
		fmt.Fprintln(os.Stderr, "途中で止めました（書きかけのファイルは消しました）")
		code := 1
		if s, ok := sig.(syscall.Signal); ok {
			code = 128 + int(s)
		}
		os.Exit(code)
	}()
}

func tempNear(path string) (*os.File, error) {
	tempsMu.Lock()
	defer tempsMu.Unlock()
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return nil, err
	}
	temps = append(temps, f)
	// 仮のファイルは本人だけが読める形で作られるので、ふつうのファイルと同じにする
	if err := f.Chmod(0o644); err != nil {
		cleanup(f)
		return nil, err
	}
	return f, nil
}

func cleanup(f *os.File) {
	f.Close()
	os.Remove(f.Name())
}

func trimExt(p string) string { return p[:len(p)-len(filepath.Ext(p))] }
