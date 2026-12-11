// Package applog keeps a log of the app's run, and of its crashes.
package applog

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
)

const oldName = "log.old.txt"

// Log writes to a file that the next run replaces.
type Log struct {
	*slog.Logger
	file *os.File
}

// Open starts the log in dir, and keeps the last run's as log.old.txt. With
// console it also shows up in a console window.
func Open(dir string, console bool) (*Log, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "log.txt")
	// Fails on the first run, and in a second instance on Windows, whose
	// log is then added to the first's.
	_ = os.Rename(path, filepath.Join(dir, oldName))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	var w io.Writer = file
	if console {
		w = io.MultiWriter(file, openConsole())
	}
	return &Log{slog.New(slog.NewTextHandler(w, nil)), file}, nil
}

// Dir is the folder the log belongs in.
func Dir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "dbd-region-changer")
}

// Export copies the logs of the last run, which may have crashed, and of this
// one to a file in dir, and returns its path.
func (l *Log) Export(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(l.file.Name()), oldName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	current, err := os.ReadFile(l.file.Name())
	if err != nil {
		return "", err
	}
	data = append(data, current...)
	path := filepath.Join(dir, "dbd-region-changer-log.txt")
	return path, os.WriteFile(path, data, 0o644)
}

// Close ends the log.
func (l *Log) Close() error { return l.file.Close() }

// CatchCrash sends the trace of a crash to a file in the temp folder, as a
// windowed program has no console to print it to. Each run has its own, so
// the next does not overwrite it. A run that ends well calls the returned
// function, which removes the file.
func CatchCrash() (ended func(), err error) {
	// A run that Windows ended, at shutdown say, left its file empty.
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), "dbdregion-crash-*.log"))
	for _, path := range old {
		if fi, err := os.Stat(path); err == nil && fi.Size() == 0 {
			_ = os.Remove(path)
		}
	}
	f, err := os.CreateTemp("", "dbdregion-crash-*.log")
	if err != nil {
		return func() {}, err
	}
	defer f.Close() // SetCrashOutput duplicates it
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		_ = os.Remove(f.Name())
		return func() {}, err
	}
	return func() {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		_ = os.Remove(f.Name())
	}, nil
}
