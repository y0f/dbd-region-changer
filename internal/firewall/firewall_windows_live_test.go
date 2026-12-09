//go:build windows

package firewall

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// liveRules lists this tool's rules as "name|program|addresses|profiles".
func liveRules(t *testing.T) []string {
	t.Helper()
	script := "(New-Object -ComObject HNetCfg.FwPolicy2).Rules | Where-Object { $_.Name -like 'DBD Region Changer*' } | " +
		"ForEach-Object { $_.Name + '|' + $_.ApplicationName + '|' + $_.RemoteAddresses + '|' + $_.Profiles }"
	out, err := exec.Command(powershellPath, "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		t.Fatalf("list rules: %v: %s", err, out)
	}
	var rules []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			rules = append(rules, l)
		}
	}
	return rules
}

// TestLiveFirewall changes the real firewall, so it runs only elevated with
// DBD_FW_LIVE=1, and only when no rules of this tool exist yet.
func TestLiveFirewall(t *testing.T) {
	if os.Getenv("DBD_FW_LIVE") != "1" {
		t.Skip("set DBD_FW_LIVE=1 in an elevated shell")
	}
	if r := liveRules(t); len(r) > 0 {
		t.Skipf("rules already present, leaving them alone: %v", r)
	}
	t.Cleanup(func() { _ = Clear() })
	program := "D:/Program Files/Epic Games/DeadByDaylight/DeadByDaylight/Binaries/EGS/DeadByDaylight-EGS-Shipping.exe"
	ips := []string{"192.0.2.1", "2001:db8::1"}
	for i := 0; i < maxCIDRsPerRule; i++ {
		ips = append(ips, "198.51.100.7")
	}
	if err := Apply(program, ips); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if err := Apply(program, []string{"203.0.113.9", "2001:db8::2"}); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if err := Add(program, []string{"203.0.113.10"}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	rules := liveRules(t)
	if len(rules) != 2 {
		t.Fatalf("want the swapped rule plus the added one, got %v", rules)
	}
	for _, r := range rules {
		f := strings.Split(r, "|")
		if f[0] != ruleName || f[1] != `D:\Program Files\Epic Games\DeadByDaylight\DeadByDaylight\Binaries\EGS\DeadByDaylight-EGS-Shipping.exe` || f[3] != "2147483647" {
			t.Errorf("rule = %q", r)
		}
	}
	if !strings.Contains(rules[0]+rules[1], "2001:db8::2") {
		t.Errorf("IPv6 address missing: %v", rules)
	}
	if err := Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if r := liveRules(t); len(r) != 0 {
		t.Fatalf("Clear left %v", r)
	}
}
