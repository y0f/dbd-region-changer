package game

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// install puts a file at the path the elements make.
func install(t *testing.T, elem ...string) string {
	t.Helper()
	path := filepath.Join(elem...)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFindIn(t *testing.T) {
	dir := t.TempDir()
	want := []string{
		// Where the player in issue #3 has it.
		install(t, dir, "DeadByDaylight", "Binaries", "EGS", "DeadByDaylight-EGS-Shipping.exe"),
		install(t, dir, "DeadByDaylight", "Binaries", "Win64", "DeadByDaylight-Win64-Shipping.exe"),
		install(t, dir, "Content", "DeadByDaylight", "Binaries", "WinGDK", "DeadByDaylight-WinGDK-Shipping.exe"),
	}
	install(t, dir, "DeadByDaylight.exe")
	install(t, dir, "DeadByDaylight", "Binaries", "Win64", "other.exe")
	if got := findIn(dir); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := findIn(filepath.Join(dir, "none")); got != nil {
		t.Errorf("found %v in a missing folder", got)
	}
}

func TestSave(t *testing.T) {
	config := t.TempDir()
	t.Setenv("AppData", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	if got := saved(); got != "" {
		t.Fatalf("saved = %q before Save", got)
	}
	dir := t.TempDir()
	exe := install(t, dir, "deadbydaylight-egs-shipping.exe") // Windows ignores case
	// The file picker's form of a path.
	if err := Save(filepath.ToSlash(exe)); err != nil {
		t.Fatal(err)
	}
	if got := Find(); len(got) == 0 || got[0] != exe {
		t.Errorf("Find = %v, want %s first", got, exe)
	}
	for _, bad := range []string{
		"", dir, install(t, dir, "DeadByDaylight.exe"),
		"DeadByDaylight-EGS-Shipping.exe",
		filepath.Join(dir, "none", "DeadByDaylight-EGS-Shipping.exe"),
	} {
		if err := Save(bad); err == nil {
			t.Errorf("saved %q", bad)
		}
	}
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if got := saved(); got != "" {
		t.Errorf("saved = %q after the game is gone", got)
	}
}
