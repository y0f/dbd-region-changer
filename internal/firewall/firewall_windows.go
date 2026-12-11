//go:build windows

package firewall

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Supported reports that firewall blocking is available.
func Supported() bool { return true }

// NeedsProgram reports that rules are scoped to the game (so its path is required).
func NeedsProgram() bool { return true }

// Silent reports that changing rules asks the user nothing: the app already
// runs as administrator.
func Silent() bool { return true }

// pendingRuleName holds a new rule set while it is being added, so the old
// rules stay in force until the replacement is complete.
const pendingRuleName = ruleName + " (pending)"

// maxAddrsPerRule keeps each rule's address list to a size the firewall accepts.
const maxAddrsPerRule = 200

// retryDelay separates tries to add a rule. Tests shorten it.
var retryDelay = 300 * time.Millisecond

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

// Apply replaces the current rules with ones that block programs from ips. The new rules are added
// under a staging name first; the old rules are only deleted once every add
// succeeded, so a failed Apply leaves the previous block in place. Requires admin.
func Apply(programs, ips []string) error {
	if len(ips) == 0 {
		return Clear()
	}
	programs, err := prepare(programs, ips)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotRun, err)
	}
	// Rules still pending are from a swap that was cut short, and may be all
	// there is of the current block.
	if err := store.rename(pendingRuleName, ruleName); err != nil {
		return fmt.Errorf("%w: %v", ErrNotRun, err)
	}
	if err := addAll(pendingRuleName, programs, ips); err != nil {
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
func Add(programs, ips []string) error {
	programs, err := prepare(programs, ips)
	if err != nil {
		return err
	}
	return addAll(ruleName, programs, ips)
}

// Clear removes all rules this tool created.
func Clear() error {
	return errors.Join(store.remove(ruleName), store.remove(pendingRuleName))
}

// prepare checks everything a rule needs before the firewall is touched, and
// returns the programs that exist in the form the firewall matches.
func prepare(programs, ips []string) ([]string, error) {
	var found, missing []string
	for _, p := range programs {
		// A path from the file picker uses forward slashes, which the
		// firewall does not match against the running exe.
		p = filepath.Clean(p)
		if fi, err := os.Stat(p); err != nil || fi.IsDir() || !filepath.IsAbs(p) {
			missing = append(missing, p)
			continue
		}
		found = append(found, p)
	}
	if len(found) == 0 {
		if len(missing) > 0 {
			return nil, fmt.Errorf("game executable not found at %s: set the DBD path again", strings.Join(missing, ", "))
		}
		return nil, errors.New("the game executable's path is required")
	}
	// An empty address list means every address to the firewall, so each
	// entry must be a real one.
	for _, ip := range ips {
		if _, err := netip.ParseAddr(ip); err != nil {
			return nil, fmt.Errorf("not an IP address: %q", ip)
		}
	}
	if err := store.ready(); err != nil {
		return nil, err
	}
	return found, nil
}

func addAll(name string, programs, ips []string) error {
	for _, program := range programs {
		for addrs := range slices.Chunk(ips, maxAddrsPerRule) {
			if err := add(name, program, addrs); err != nil {
				return err
			}
		}
	}
	return nil
}

// add creates one rule, trying again if the firewall's refusal can pass.
func add(name, program string, addrs []string) (err error) {
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(retryDelay)
		}
		if err = store.add(name, program, addrs); err == nil || !transient(err) {
			break
		}
	}
	return err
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
