package hosts

import (
	"cmp"
	"os"
	"path/filepath"
)

func systemPath() string {
	root := cmp.Or(os.Getenv("SystemRoot"), `C:\Windows`)
	return filepath.Join(root, "System32", "drivers", "etc", "hosts")
}

// EditSystem edits the system's hosts file. The app runs as administrator.
func EditSystem(remove []string, add []Entry) error { return System().Edit(remove, add) }

// Helper reports that this is not a run of the elevated helper, which Windows
// does not need.
func Helper([]string) (handled bool, err error) { return false, nil }
