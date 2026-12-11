package applog

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	for _, msg := range []string{"first", "second"} {
		l, err := Open(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		l.Info(msg, "key", "value")
		out := t.TempDir()
		path, err := l.Export(out)
		if err != nil || filepath.Dir(path) != out {
			t.Fatalf("exported to %s, %v", path, err)
		}
		if got := read(t, path); !strings.Contains(got, msg) || !strings.Contains(got, "key=value") {
			t.Errorf("export = %q", got)
		}
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	}
	if got := read(t, filepath.Join(dir, "log.txt")); strings.Contains(got, "first") {
		t.Errorf("the log still has the last run: %q", got)
	}
	if got := read(t, filepath.Join(dir, "log.old.txt")); !strings.Contains(got, "first") {
		t.Errorf("the last run's log = %q", got)
	}
}

// A second instance must be able to start while the first has the log open.
func TestSecondInstance(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		l, err := Open(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
	}
}

// Runs itself with CRASH set, to crash or not, and looks for the trace.
func TestCatchCrash(t *testing.T) {
	if mode := os.Getenv("CRASH"); mode != "" {
		ended, err := CatchCrash()
		if err != nil {
			t.Fatal(err)
		}
		if mode == "yes" {
			go panic("the crash")
			select {}
		}
		ended()
		return
	}
	for mode, want := range map[string]int{"yes": 1, "no": 0} {
		tmp := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestCatchCrash$")
		cmd.Env = append(os.Environ(), "CRASH="+mode, "TMP="+tmp, "TEMP="+tmp, "TMPDIR="+tmp)
		if err := cmd.Run(); (err != nil) != (mode == "yes") {
			t.Errorf("crash %s: %v", mode, err)
		}
		traces, _ := filepath.Glob(filepath.Join(tmp, "dbdregion-crash-*.log"))
		if len(traces) != want {
			t.Errorf("crash %s: traces %v", mode, traces)
		} else if want == 1 && !strings.Contains(read(t, traces[0]), "the crash") {
			t.Error("the trace does not name the crash")
		}
	}
}
