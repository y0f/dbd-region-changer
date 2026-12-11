package hosts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
)

func systemPath() string { return "/etc/hosts" }

// helperFlag makes the program edit the hosts file and exit.
const helperFlag = "--edit-hosts"

// change is what the helper reads from its standard input.
type change struct {
	Remove []string
	Add    []Entry
}

// EditSystem edits the system's hosts file. It runs this program again as
// root, through pkexec, to do only that.
func EditSystem(remove []string, add []Entry) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	input, err := json.Marshal(change{remove, add})
	if err != nil {
		return err
	}
	cmd := exec.Command("pkexec", self, helperFlag)
	cmd.Stdin = bytes.NewReader(input)
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		// 126 and 127 are pkexec's own; the helper exits with 1.
		if !errors.As(err, &exit) || exit.ExitCode() == 126 || exit.ExitCode() == 127 {
			return fmt.Errorf("hosts file: %w: %v", ErrNotRun, err)
		}
		return fmt.Errorf("hosts file: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// Helper does the helper's work if args, the program's arguments, ask for it.
func Helper(args []string) (handled bool, err error) {
	if len(args) != 1 || args[0] != helperFlag {
		return false, nil
	}
	var c change
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&c); err != nil {
		return true, err
	}
	if err := c.check(); err != nil {
		return true, err
	}
	return true, System().Edit(c.Remove, c.Add)
}

// gameLift matches the only names the helper may redirect.
var gameLift = regexp.MustCompile(`^gamelift(-ping\.[a-z0-9-]+\.api\.aws|\.[a-z0-9-]+\.amazonaws\.com)$`)

// check refuses what the app never asks for: the helper runs as root.
func (c change) check() error {
	names := c.Remove
	for _, e := range c.Add {
		names = append(names, e.Name)
		if ip, err := netip.ParseAddr(e.IP); err != nil || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return fmt.Errorf("hosts file: %q is not a public address", e.IP)
		}
	}
	for _, name := range names {
		if !gameLift.MatchString(name) {
			return fmt.Errorf("hosts file: %q is not a GameLift server", name)
		}
	}
	return nil
}
