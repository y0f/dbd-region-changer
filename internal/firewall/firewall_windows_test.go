//go:build windows

package firewall

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// call is one recorded firewall change.
type call struct {
	op  string // add, remove or rename
	env map[string]string
}

// fakeFirewall records every change instead of running it, failing adds when
// failAdd is set, so no real firewall rule is touched.
func fakeFirewall(t *testing.T, failAdd bool) *[]call {
	t.Helper()
	var calls []call
	oldRun, oldDelete := runScript, deleteRules
	runScript = func(script string, env ...string) error {
		c := call{env: map[string]string{}}
		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			c.env[k] = v
		}
		switch script {
		case addScript:
			c.op = "add"
		case renameScript:
			c.op = "rename"
		case removeScript:
			c.op = "remove"
		}
		calls = append(calls, c)
		if failAdd && c.op == "add" {
			return errors.New("add refused")
		}
		return nil
	}
	deleteRules = func(names ...string) error {
		calls = append(calls, call{op: "remove", env: map[string]string{"DBD_FW_NAMES": strings.Join(names, ";")}})
		return nil
	}
	t.Cleanup(func() { runScript, deleteRules = oldRun, oldDelete })
	return &calls
}

func removesLive(c call) bool {
	if c.op != "remove" {
		return false
	}
	for _, n := range strings.Split(c.env["DBD_FW_NAMES"], ";") {
		if n == ruleName {
			return true
		}
	}
	return false
}

// The elevated process must run the system PowerShell, never one found on PATH.
func TestPowerShellIgnoresPath(t *testing.T) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe"); !strings.EqualFold(powershellPath, want) {
		t.Fatalf("powershellPath = %q, want %q", powershellPath, want)
	}
}

// Every script must parse, or each change fails on every machine.
func TestScriptsParse(t *testing.T) {
	for name, script := range map[string]string{"add": addScript, "remove": removeScript, "rename": renameScript} {
		check := "$e = $null; [void][System.Management.Automation.Language.Parser]::ParseInput($env:DBD_FW_SCRIPT, [ref]$null, [ref]$e); if ($e) { $e; exit 1 }"
		cmd := exec.Command(powershellPath, "-NoProfile", "-NonInteractive", "-Command", check)
		cmd.Env = append(cmd.Environ(), "DBD_FW_SCRIPT="+script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s script does not parse: %v: %s", name, err, out)
		}
	}
}

// A failure must carry what the firewall said, not only an exit code.
func TestRunScriptReportsOutput(t *testing.T) {
	err := runScript("[Console]::Error.WriteLine('rule refused'); exit 1")
	if err == nil || !strings.Contains(err.Error(), "rule refused") {
		t.Fatalf("runScript = %v", err)
	}
}

func TestRemoveReportsUnavailablePowerShell(t *testing.T) {
	old := powershellPath
	powershellPath = filepath.Join(t.TempDir(), "missing.exe")
	t.Cleanup(func() { powershellPath = old })
	if err := deleteRules(ruleName); err == nil {
		t.Fatal("missing removal tool reported success")
	}
}

// A failed add must leave the previous block in place.
func TestApplyKeepsOldRulesWhenAddFails(t *testing.T) {
	calls := fakeFirewall(t, true)
	if err := Apply(`C:\fake\DeadByDaylight.exe`, []string{"192.0.2.1", "192.0.2.2"}); !errors.Is(err, ErrNotRun) {
		t.Fatalf("want unchanged block, got %v", err)
	}
	for _, c := range *calls {
		if removesLive(c) {
			t.Fatalf("old rules removed although the replacement failed: %v", c)
		}
		if c.op == "add" && c.env["DBD_FW_NAME"] != pendingRuleName {
			t.Fatalf("added directly to the live rule name: %v", c)
		}
	}
}

func TestClearReportsDeleteFailure(t *testing.T) {
	fakeFirewall(t, false)
	want := errors.New("access denied")
	deleteRules = func(...string) error { return want }
	if err := Clear(); !errors.Is(err, want) {
		t.Fatalf("Clear = %v", err)
	}
	if err := Apply(`C:\fake\game.exe`, []string{"192.0.2.1"}); !errors.Is(err, want) {
		t.Fatalf("Apply = %v", err)
	}
}

func TestAddRequiresProgram(t *testing.T) {
	fakeFirewall(t, false)
	for _, program := range []string{"", "game.exe"} {
		if err := Add(program, []string{"192.0.2.1"}); err == nil {
			t.Fatalf("accepted unscoped rule: %q", program)
		}
	}
}

// The file picker returns forward slashes; rules need the Windows form.
func TestAddUsesWindowsPath(t *testing.T) {
	calls := fakeFirewall(t, false)
	if err := Add("D:/Program Files/Epic Games/DeadByDaylight-EGS-Shipping.exe", []string{"192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	if got := (*calls)[0].env["DBD_FW_PROGRAM"]; got != `D:\Program Files\Epic Games\DeadByDaylight-EGS-Shipping.exe` {
		t.Fatalf("program = %q", got)
	}
}

func TestAddChunksAddresses(t *testing.T) {
	calls := fakeFirewall(t, false)
	ips := make([]string, maxCIDRsPerRule+1)
	for i := range ips {
		ips[i] = "192.0.2.1"
	}
	ips[len(ips)-1] = "2001:db8::1"
	if err := Add(`C:\fake\game.exe`, ips); err != nil {
		t.Fatal(err)
	}
	groups := strings.Split((*calls)[0].env["DBD_FW_ADDRS"], ";")
	if len(groups) != 2 || groups[1] != "2001:db8::1" || strings.Count(groups[0], ",") != maxCIDRsPerRule-1 {
		t.Fatalf("groups = %d, last %q", len(groups), groups[len(groups)-1])
	}
}

func TestApplyStagesThenSwaps(t *testing.T) {
	calls := fakeFirewall(t, false)
	if err := Apply(`C:\fake\DeadByDaylight.exe`, []string{"192.0.2.1", "2001:db8::1"}); err != nil {
		t.Fatal(err)
	}
	addAt, delAt, renameAt := -1, -1, -1
	for i, c := range *calls {
		switch {
		case c.op == "add":
			addAt = i
			if c.env["DBD_FW_ADDRS"] != "192.0.2.1,2001:db8::1" {
				t.Errorf("add addresses = %q", c.env["DBD_FW_ADDRS"])
			}
		case removesLive(c):
			delAt = i
		case c.op == "rename":
			renameAt = i
			if c.env["DBD_FW_FROM"] != pendingRuleName || c.env["DBD_FW_TO"] != ruleName {
				t.Errorf("rename = %v", c.env)
			}
		}
	}
	if addAt < 0 || delAt < addAt || renameAt < delAt {
		t.Fatalf("want add, remove old, rename in order; calls: %v", *calls)
	}
}
