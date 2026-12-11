package hosts

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func file(t *testing.T, content string) File {
	t.Helper()
	f := File{filepath.Join(t.TempDir(), "hosts")}
	if err := os.WriteFile(f.Path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func read(t *testing.T, f File) string {
	t.Helper()
	data, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEntries(t *testing.T) {
	f := file(t, "\ufeff127.0.0.1 localhost\r\n# 1.1.1.1 comment\n\t::1\tLocalHost  ip6. # both\nbad line\n1.2.3.4\n")
	got, err := f.Entries()
	want := []Entry{{"127.0.0.1", "localhost"}, {"::1", "localhost"}, {"::1", "ip6"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
	if _, err := (File{filepath.Join(t.TempDir(), "none")}).Entries(); err == nil {
		t.Error("no error for a missing file")
	}
}

func TestEdit(t *testing.T) {
	a := []Entry{{"192.0.2.1", "a"}}
	for name, c := range map[string]struct {
		before string
		remove []string
		add    []Entry
		after  string
	}{
		"append":                  {"1.1.1.1 x\n", nil, a, "1.1.1.1 x\n192.0.2.1 a\n"},
		"append after no newline": {"1.1.1.1 x", nil, a, "1.1.1.1 x\n192.0.2.1 a\n"},
		"append to empty":         {"", nil, a, "192.0.2.1 a\n"},
		"keep CRLF":               {"1.1.1.1 x\r\n", nil, a, "1.1.1.1 x\r\n192.0.2.1 a\r\n"},
		"replace":                 {"9.9.9.9 a\n1.1.1.1 x\n", []string{"a"}, a, "1.1.1.1 x\n192.0.2.1 a\n"},
		"every mention":           {"9.9.9.9 a\n8.8.8.8 A.\n", []string{"a"}, nil, ""},
		"keep other names":        {"9.9.9.9 x a y # why\r\n", []string{"a"}, nil, "9.9.9.9 x y # why\r\n"},
		"keep comment":            {"9.9.9.9 a # why\n", []string{"a"}, nil, "# why\n"},
		"only whole names":        {"9.9.9.9 aa a.b\n# 9.9.9.9 a\n", []string{"a"}, nil, "9.9.9.9 aa a.b\n# 9.9.9.9 a\n"},
		"keep odd lines":          {"\tjunk\n\n  1.1.1.1   x\t\n", []string{"a"}, nil, "\tjunk\n\n  1.1.1.1   x\t\n"},
		"last line":               {"1.1.1.1 x\n9.9.9.9 a b", []string{"a"}, nil, "1.1.1.1 x\n9.9.9.9 b"},
	} {
		f := file(t, c.before)
		if err := f.Edit(c.remove, c.add); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := read(t, f); got != c.after {
			t.Errorf("%s: got %q, want %q", name, got, c.after)
		}
	}
}

// Nothing to change must not need write access, which an antivirus can deny.
func TestEditWithoutChangeDoesNotWrite(t *testing.T) {
	f := file(t, "1.1.1.1 x\n")
	if err := os.Chmod(f.Path, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := f.Edit([]string{"a"}, nil); err != nil {
		t.Error(err)
	}
	none := File{filepath.Join(t.TempDir(), "none")}
	if err := none.Edit([]string{"a"}, nil); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(none.Path); err == nil {
		t.Error("created a file")
	}
}

func TestEditRefusesBadEntries(t *testing.T) {
	f := file(t, "1.1.1.1 x\n")
	for _, e := range []Entry{{"", "a"}, {"nope", "a"}, {"1.1.1.1", ""}, {"1.1.1.1", "a b"}, {"1.1.1.1", "a\n6.6.6.6 b"}, {"1.1.1.1", "a#b"}} {
		if err := f.Edit([]string{"x"}, []Entry{{"1.1.1.1", "ok"}, e}); err == nil {
			t.Errorf("accepted %q", e)
		}
	}
	if got := read(t, f); got != "1.1.1.1 x\n" {
		t.Errorf("file changed to %q", got)
	}
}
