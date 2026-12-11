// Package hosts reads and edits the system's hosts file.
package hosts

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"strings"
	"unicode"
)

// ErrNotRun means the edit was never made, as the password prompt for it was
// dismissed or could not be shown.
var ErrNotRun = errors.New("nothing was changed")

// Entry maps a host name to an address.
type Entry struct {
	IP   string
	Name string
}

// File is a hosts file.
type File struct{ Path string }

// System returns the system's hosts file.
func System() File { return File{systemPath()} }

// Entries lists every name in the file, in order, lower case.
func (f File) Entries() ([]Entry, error) {
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for line := range strings.Lines(string(data)) {
		ip, names, _, ok := parse(line)
		if !ok {
			continue
		}
		for _, name := range names {
			entries = append(entries, Entry{ip, normalize(name)})
		}
	}
	return entries, nil
}

// Edit removes every mention of the names in remove, then appends add. All
// else stays byte for byte. The file is written in place, since a rename
// would lose its ACLs or SELinux label, and only if it changes.
func (f File) Edit(remove []string, add []Entry) error {
	for _, e := range add {
		if err := e.validate(); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(f.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	edited := edit(data, remove, add)
	if bytes.Equal(edited, data) {
		return nil
	}
	if err := os.WriteFile(f.Path, edited, 0o644); err != nil {
		return errors.Join(err, os.WriteFile(f.Path, data, 0o644)) // the disk may be full
	}
	return nil
}

// validate refuses an entry that would not be exactly one name on one line.
func (e Entry) validate() error {
	if _, err := netip.ParseAddr(e.IP); err != nil {
		return fmt.Errorf("hosts file: %q is not an IP address", e.IP)
	}
	bad := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '#' }
	if e.Name == "" || strings.ContainsFunc(e.Name, bad) {
		return fmt.Errorf("hosts file: %q is not a host name", e.Name)
	}
	return nil
}

// parse splits a line. It is not ok if it maps no name.
func parse(line string) (ip string, names []string, comment string, ok bool) {
	body, comment := strings.TrimRight(line, "\r\n"), ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		body, comment = body[:i], body[i:]
	}
	fields := strings.Fields(strings.TrimPrefix(body, "\ufeff"))
	if len(fields) < 2 {
		return "", nil, "", false
	}
	if _, err := netip.ParseAddr(fields[0]); err != nil {
		return "", nil, "", false
	}
	return fields[0], fields[1:], comment, true
}

func normalize(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

func edit(data []byte, remove []string, add []Entry) []byte {
	drop := map[string]bool{}
	for _, name := range remove {
		drop[normalize(name)] = true
	}
	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}
	var out strings.Builder
	for line := range strings.Lines(string(data)) {
		ip, names, comment, ok := parse(line)
		var kept []string
		for _, name := range names {
			if !drop[normalize(name)] {
				kept = append(kept, name)
			}
		}
		switch {
		case !ok || len(kept) == len(names):
			out.WriteString(line)
			continue
		case len(kept) > 0:
			out.WriteString(strings.TrimRight(ip+" "+strings.Join(kept, " ")+" "+comment, " "))
		case comment != "":
			out.WriteString(comment)
		default:
			continue
		}
		if strings.HasSuffix(line, "\n") {
			out.WriteString(eol)
		}
	}
	if len(add) > 0 && out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
		out.WriteString(eol)
	}
	for _, e := range add {
		out.WriteString(e.IP + " " + e.Name + eol)
	}
	return []byte(out.String())
}
