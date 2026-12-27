//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 自分自身をコマンドとして動かすための入口（TestStopLeavesNoTempFile から使う）
func TestMain(m *testing.M) {
	if os.Getenv("CSVCONV_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestStopLeavesNoTempFile(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		d := t.TempDir()
		in := filepath.Join(d, "pos.csv")
		// 名前つきパイプから読ませると、書く側を閉じるまで、変換が途中のまま待つ
		if err := syscall.Mkfifo(in, 0o600); err != nil {
			t.Skip(err)
		}
		cmd := exec.Command(os.Args[0], "convert", "-config", "../../examples/pos-to-uriage.json", "-in", in, "-out", filepath.Join(d, "out.csv"))
		cmd.Env = append(os.Environ(), "CSVCONV_RUN_MAIN=1")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		w, err := os.OpenFile(in, os.O_RDWR, 0) // 読む側を待たずに開く
		if err != nil {
			t.Fatal(err)
		}
		w.WriteString(headPos)
		for i := 0; i < 200 && strings.Count(strings.Join(files(t, d), " "), ".tmp") < 2; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		if got := files(t, d); len(got) != 3 {
			t.Fatalf("変換の途中になっていない: %v", got)
		}
		cmd.Process.Signal(sig)
		err = cmd.Wait()
		w.Close()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 128+int(sig) {
			t.Errorf("%v: %v", sig, err)
		}
		if got := strings.Join(files(t, d), " "); got != "pos.csv" {
			t.Errorf("%v: 残ったファイル: %s", sig, got)
		}
	}
}
