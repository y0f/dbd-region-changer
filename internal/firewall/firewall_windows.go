//go:build windows

package firewall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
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

// Apply replaces the current rules with a block of ips. The new rules are added
// under a staging name first; the old rules are only deleted once every add
// succeeded, so a failed Apply leaves the previous block in place. Requires admin.
func Apply(program string, ips []string) error {
	if len(ips) == 0 {
		return Clear()
	}
	if err := deleteRules(pendingRuleName); err != nil {
		return err
	}
	if err := add(pendingRuleName, program, ips); err != nil {
		if cleanup := deleteRules(pendingRuleName); cleanup != nil {
			return errors.Join(err, cleanup)
		}
		return fmt.Errorf("%w: %v", ErrNotRun, err)
	}
	if err := deleteRules(ruleName); err != nil {
		return err
	}
	// If this fails the new block is active under the staging name; Clear
	// removes both.
	return runScript(renameScript, "DBD_FW_FROM="+pendingRuleName, "DBD_FW_TO="+ruleName)
}

// Add appends outbound block rules for ips WITHOUT clearing existing rules.
// Used by the periodic refresh so the block is never momentarily lifted.
func Add(program string, ips []string) error {
	return add(ruleName, program, ips)
}

func add(name, program string, ips []string) error {
	if program == "" {
		return errors.New("an absolute game executable path is required")
	}
	// A path from the file picker uses forward slashes, which the firewall
	// does not match against the running exe.
	program = filepath.Clean(program)
	if !filepath.IsAbs(program) {
		return errors.New("an absolute game executable path is required")
	}
	groups := make([]string, 0, len(ips)/maxCIDRsPerRule+1)
	for _, group := range chunk(ips, maxCIDRsPerRule) {
		groups = append(groups, strings.Join(group, ","))
	}
	env := []string{"DBD_FW_NAME=" + name, "DBD_FW_PROGRAM=" + program, "DBD_FW_ADDRS=" + strings.Join(groups, ";")}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(300 * time.Millisecond)
		}
		if err = runScript(addScript, env...); err == nil {
			return nil
		}
	}
	return err
}

// Clear removes all rules this tool created.
func Clear() error {
	return deleteRules(ruleName, pendingRuleName)
}

// Rules are changed through the firewall's COM API rather than netsh: netsh
// reports most failures as a bare exit code 1, and its argument parsing
// rejected valid rules on some systems. Values reach the scripts through the
// environment, never inside the script text, so no path or address can be
// read as code. Each rule covers every profile (domain, private and public).
const (
	scriptHead = "$ErrorActionPreference = 'Stop'; try { $rules = (New-Object -ComObject HNetCfg.FwPolicy2).Rules; "
	scriptTail = " } catch { [Console]::Error.WriteLine($_); exit 1 }"

	addScript = scriptHead +
		"foreach ($addrs in $env:DBD_FW_ADDRS.Split(';')) { " +
		"$r = New-Object -ComObject HNetCfg.FWRule; " +
		"$r.Name = $env:DBD_FW_NAME; $r.ApplicationName = $env:DBD_FW_PROGRAM; " +
		"$r.Direction = 2; $r.Action = 0; $r.Profiles = 2147483647; " +
		"$r.RemoteAddresses = $addrs; $r.Enabled = $true; $rules.Add($r) }" +
		scriptTail

	removeScript = scriptHead +
		"$names = $env:DBD_FW_NAMES.Split(';'); " +
		"@($rules | Where-Object { $names -contains $_.Name }) | ForEach-Object { $rules.Remove($_.Name) }" +
		scriptTail

	renameScript = scriptHead +
		"@($rules | Where-Object { $_.Name -eq $env:DBD_FW_FROM }) | ForEach-Object { $_.Name = $env:DBD_FW_TO }" +
		scriptTail
)

// COM distinguishes an absent rule from access denied. Remove each matching
// rule, including chunks that share a name, without swallowing permission or
// service failures. Tests replace it.
var deleteRules = func(names ...string) error {
	if err := runScript(removeScript, "DBD_FW_NAMES="+strings.Join(names, ";")); err != nil {
		return fmt.Errorf("remove firewall rules: %w", err)
	}
	return nil
}

// powershellPath is Windows PowerShell in the system directory. It is not
// looked up on PATH: this process runs elevated, so a user-writable PATH entry
// must not be able to supply the binary.
var powershellPath = func() string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		dir = `C:\Windows\System32`
	}
	return filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe")
}()

// runScript runs one firewall script with env added to the environment. Tests
// replace it.
var runScript = func(script string, env ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, powershellPath, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = "no output"
		}
		return fmt.Errorf("windows firewall: %v: %s", err, msg)
	}
	return nil
}
