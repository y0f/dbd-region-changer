package singleinstance

import (
	"path/filepath"
	"testing"
)

func TestAcquire(t *testing.T) {
	const name = "dbd-region-changer-test"
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "new"))
	acquire := func(want bool) func() {
		t.Helper()
		release, only, err := Acquire(name)
		if err != nil || only != want {
			t.Fatalf("only = %v, %v, want %v", only, err, want)
		}
		return release
	}
	release := acquire(true)
	acquire(false)()
	acquire(false)() // releasing a lock it did not get changes nothing
	release()
	acquire(true)()
}
