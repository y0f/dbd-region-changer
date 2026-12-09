//go:build windows

package firewall

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Supported reports that firewall blocking is available.
func Supported() bool { return true }

// NeedsProgram reports that rules are scoped to the game exe (so its path is required).
func NeedsProgram() bool { return true }

// RefreshSupported reports that the block can be refreshed silently (no prompt).
func RefreshSupported() bool { return true }

// pendingRuleName holds a new rule set while it is being added, so the old
// rules stay in force until the replacement is complete.
const pendingRuleName = ruleName + " (pending)"

// ruleStore is the firewall's rule list. Tests replace it.
type ruleStore interface {
	// ready reports why a block could not take effect, before anything changes.
	ready() error
	// add creates one outbound block rule for program and addrs.
	add(name, program string, addrs []string) error
	// remove deletes every rule called name.
	remove(name string) error
	// rename gives every rule called from the name to.
	rename(from, to string) error
}

var store ruleStore = comStore{}

// Apply replaces the current rules with a block of ips. The new rules are added
// under a staging name first; the old rules are only deleted once every add
// succeeded, so a failed Apply leaves the previous block in place. Requires admin.
func Apply(program string, ips []string) error {
	if len(ips) == 0 {
		return Clear()
	}
	program, groups, err := prepare(program, ips)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotRun, err)
	}
	if err := store.remove(pendingRuleName); err != nil {
		return err
	}
	if err := addAll(pendingRuleName, program, groups); err != nil {
		if cleanup := store.remove(pendingRuleName); cleanup != nil {
			return errors.Join(err, cleanup)
		}
		return fmt.Errorf("%w: %v", ErrNotRun, err)
	}
	if err := store.remove(ruleName); err != nil {
		return err
	}
	// If this fails the new block is active under the staging name; Clear
	// removes both.
	return store.rename(pendingRuleName, ruleName)
}

// Add appends outbound block rules for ips WITHOUT clearing existing rules.
// Used by the periodic refresh so the block is never momentarily lifted.
func Add(program string, ips []string) error {
	program, groups, err := prepare(program, ips)
	if err != nil {
		return err
	}
	return addAll(ruleName, program, groups)
}

// Clear removes all rules this tool created.
func Clear() error {
	return errors.Join(store.remove(ruleName), store.remove(pendingRuleName))
}

// prepare checks everything a rule needs before the firewall is touched, and
// returns the program in the form the firewall matches and ips split into
// rules.
func prepare(program string, ips []string) (string, [][]string, error) {
	if program == "" {
		return "", nil, errors.New("an absolute game executable path is required")
	}
	// A path from the file picker uses forward slashes, which the firewall
	// does not match against the running exe.
	program = filepath.Clean(program)
	if !filepath.IsAbs(program) {
		return "", nil, errors.New("an absolute game executable path is required")
	}
	if fi, err := os.Stat(program); err != nil || fi.IsDir() {
		return "", nil, fmt.Errorf("game executable not found at %s: set the DBD path again", program)
	}
	// An empty address list means every address to the firewall, so each
	// entry must be a real address or prefix.
	for _, ip := range ips {
		if _, err := netip.ParseAddr(ip); err != nil {
			if _, err := netip.ParsePrefix(ip); err != nil {
				return "", nil, fmt.Errorf("not an IP address: %q", ip)
			}
		}
	}
	if err := store.ready(); err != nil {
		return "", nil, err
	}
	return program, chunk(ips, maxCIDRsPerRule), nil
}

func addAll(name, program string, groups [][]string) error {
	for _, group := range groups {
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				time.Sleep(300 * time.Millisecond)
			}
			if err = store.add(name, program, group); err == nil || !transient(err) {
				break
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// fwError is a refusal from the firewall, with its status code.
type fwError struct {
	code uint32
	msg  string
}

func (e *fwError) Error() string { return e.msg }

// describe names what went wrong in words a player can act on.
func describe(what string, code uint32, msg string) error {
	switch code {
	case eAccessDenied:
		msg = "access denied, run the app as administrator"
	case eNoEndpoints:
		msg = "the Windows Firewall service is not running (another firewall program may have replaced it)"
	default:
		if msg = strings.TrimSpace(msg); msg == "" || msg == "<nil>" {
			msg = "Windows Firewall refused the change"
		}
		msg = fmt.Sprintf("%s (0x%08X)", msg, code)
	}
	return &fwError{code: code, msg: what + ": " + msg}
}

// transient reports a failure worth another try: any refusal but one that
// will not change by itself.
func transient(err error) bool {
	var fe *fwError
	return errors.As(err, &fe) && fe.code != eAccessDenied && fe.code != eNoEndpoints
}
