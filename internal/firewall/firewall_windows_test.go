//go:build windows

package firewall

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// op is one recorded rule change.
type op struct {
	kind, name, to, program string
	addrs                   []string
}

// fakeStore records every change instead of making it, so no real firewall
// rule is touched.
type fakeStore struct {
	ops      []op
	readyErr error
	addErr   error
	removeFn func(name string) error
}

func (f *fakeStore) ready() error { return f.readyErr }
func (f *fakeStore) add(name, program string, addrs []string) error {
	f.ops = append(f.ops, op{kind: "add", name: name, program: program, addrs: addrs})
	return f.addErr
}
func (f *fakeStore) remove(name string) error {
	f.ops = append(f.ops, op{kind: "remove", name: name})
	if f.removeFn != nil {
		return f.removeFn(name)
	}
	return nil
}
func (f *fakeStore) rename(from, to string) error {
	f.ops = append(f.ops, op{kind: "rename", name: from, to: to})
	return nil
}

func useFake(t *testing.T) *fakeStore {
	t.Helper()
	f := &fakeStore{}
	old := store
	store, retryDelay = f, 0
	t.Cleanup(func() { store = old })
	return f
}

// game returns an existing file standing in for the game exe.
func game(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "DeadByDaylight-EGS-Shipping.exe")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A failed add must leave the previous block in place.
func TestApplyKeepsOldRulesWhenAddFails(t *testing.T) {
	f := useFake(t)
	f.addErr = describe("add firewall rule", 0x80004005, "refused")
	if err := Apply([]string{game(t)}, []string{"192.0.2.1", "192.0.2.2"}); !errors.Is(err, ErrNotRun) {
		t.Fatalf("want unchanged block, got %v", err)
	}
	for _, o := range f.ops {
		if o.kind == "remove" && o.name == ruleName {
			t.Fatalf("old rules removed although the replacement failed: %v", f.ops)
		}
		if o.kind == "add" && o.name != pendingRuleName {
			t.Fatalf("added directly to the live rule name: %v", o)
		}
	}
}

func TestApplyStagesThenSwaps(t *testing.T) {
	f := useFake(t)
	if err := Apply([]string{game(t)}, []string{"192.0.2.1", "2001:db8::1"}); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, o := range f.ops {
		kinds = append(kinds, o.kind+" "+o.name)
	}
	want := []string{"rename " + pendingRuleName, "add " + pendingRuleName, "remove " + ruleName, "rename " + pendingRuleName}
	if strings.Join(kinds, "|") != strings.Join(want, "|") {
		t.Fatalf("ops = %q, want %q", kinds, want)
	}
	if got := strings.Join(f.ops[1].addrs, ","); got != "192.0.2.1,2001:db8::1" {
		t.Errorf("addresses = %q", got)
	}
	if f.ops[3].to != ruleName {
		t.Errorf("renamed to %q", f.ops[3].to)
	}
}

// Nothing may change when the firewall could not enforce the block anyway.
func TestApplyChecksFirewallFirst(t *testing.T) {
	f := useFake(t)
	f.readyErr = errors.New("Windows Firewall is turned off for the public network")
	if err := Apply([]string{game(t)}, []string{"192.0.2.1"}); !errors.Is(err, ErrNotRun) || !strings.Contains(err.Error(), "turned off") {
		t.Fatalf("Apply = %v", err)
	}
	if len(f.ops) != 0 {
		t.Fatalf("changed the firewall: %v", f.ops)
	}
}

func TestClearReportsRemoveFailure(t *testing.T) {
	f := useFake(t)
	want := errors.New("access denied")
	f.removeFn = func(string) error { return want }
	if err := Clear(); !errors.Is(err, want) {
		t.Fatalf("Clear = %v", err)
	}
	if err := Apply([]string{game(t)}, []string{"192.0.2.1"}); !errors.Is(err, want) {
		t.Fatalf("Apply = %v", err)
	}
}

// An empty or malformed entry would become "every address" or a refused rule.
func TestPrepareRejectsBadInput(t *testing.T) {
	useFake(t)
	exe := game(t)
	for name, c := range map[string]struct {
		programs, ips []string
	}{
		"no program":       {nil, []string{"192.0.2.1"}},
		"relative program": {[]string{"game.exe"}, []string{"192.0.2.1"}},
		"missing program":  {[]string{filepath.Join(t.TempDir(), "gone.exe")}, []string{"192.0.2.1"}},
		"folder program":   {[]string{t.TempDir()}, []string{"192.0.2.1"}},
		"empty address":    {[]string{exe}, []string{"192.0.2.1", ""}},
		"bad address":      {[]string{exe}, []string{"192.0.2.1,192.0.2.2"}},
	} {
		if err := Add(c.programs, c.ips); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if err := Apply(c.programs, c.ips); !errors.Is(err, ErrNotRun) {
			t.Errorf("%s: Apply = %v, want ErrNotRun", name, err)
		}
	}
}

// Every installed copy of the game is blocked, and one that was uninstalled
// does not get in the way.
func TestApplyBlocksEveryProgram(t *testing.T) {
	f := useFake(t)
	a, b := game(t), game(t)
	if err := Apply([]string{a, filepath.Join(t.TempDir(), "gone.exe"), b}, []string{"192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	var blocked []string
	for _, o := range f.ops {
		if o.kind == "add" {
			blocked = append(blocked, o.program)
		}
	}
	if !slices.Equal(blocked, []string{a, b}) {
		t.Errorf("blocked %v, want %v", blocked, []string{a, b})
	}
}

// The file picker returns forward slashes; rules need the Windows form.
func TestAddUsesWindowsPath(t *testing.T) {
	f := useFake(t)
	exe := game(t)
	if err := Add([]string{filepath.ToSlash(exe)}, []string{"192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	if got := f.ops[0].program; got != exe || strings.Contains(got, "/") {
		t.Fatalf("program = %q, want %q", got, exe)
	}
}

func TestAddChunksAddresses(t *testing.T) {
	f := useFake(t)
	ips := make([]string, maxAddrsPerRule+1)
	for i := range ips {
		ips[i] = "192.0.2.1"
	}
	ips[len(ips)-1] = "2001:db8::1"
	if err := Add([]string{game(t)}, ips); err != nil {
		t.Fatal(err)
	}
	if len(f.ops) != 2 || len(f.ops[0].addrs) != maxAddrsPerRule || f.ops[1].addrs[0] != "2001:db8::1" {
		t.Fatalf("ops = %d", len(f.ops))
	}
}

// A refusal that will not change is reported at once, not retried.
func TestAddRetriesOnlyTransientFailures(t *testing.T) {
	f := useFake(t)
	f.addErr = describe("add firewall rule", eAccessDenied, "")
	err := Add([]string{game(t)}, []string{"192.0.2.1"})
	if len(f.ops) != 1 || err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Fatalf("ops = %d, err = %v", len(f.ops), err)
	}
	f.ops, f.addErr = nil, describe("add firewall rule", 0x80004005, "")
	if err := Add([]string{game(t)}, []string{"192.0.2.1"}); err == nil || len(f.ops) != 3 {
		t.Fatalf("ops = %d, err = %v", len(f.ops), err)
	}
}

func TestDescribe(t *testing.T) {
	for code, want := range map[uint32]string{
		eAccessDenied: "run the app as administrator",
		eNoEndpoints:  "service is not running",
		0x80070057:    "bad value (0x80070057)",
	} {
		if got := describe("x", code, "bad value").Error(); !strings.Contains(got, want) {
			t.Errorf("describe(%#x) = %q, want %q", code, got, want)
		}
	}
	if got := describe("x", 0x80004005, "<nil>").Error(); !strings.Contains(got, "Windows Firewall refused") {
		t.Errorf("empty description: %q", got)
	}
}

// The real COM API, read only: works unelevated, and an absent rule is not an
// error.
func TestComReadsUnelevated(t *testing.T) {
	if err := (comStore{}).remove("DBD Region Changer test rule that does not exist"); err != nil {
		t.Fatalf("remove of an absent rule: %v", err)
	}
	if err := (comStore{}).rename("DBD Region Changer test rule that does not exist", "x"); err != nil {
		t.Fatalf("rename of an absent rule: %v", err)
	}
	if err := (comStore{}).ready(); err != nil {
		t.Logf("firewall not ready on this machine: %v", err)
	}
}

// Without elevation the firewall refuses the add; the message must say why.
func TestComAddUnelevated(t *testing.T) {
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("elevated: this would add a real rule")
	}
	err := (comStore{}).add("DBD Region Changer test", `C:\Windows\notepad.exe`, []string{"192.0.2.1"})
	if err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Fatalf("add = %v", err)
	}
}
