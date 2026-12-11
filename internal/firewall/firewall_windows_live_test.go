//go:build windows

package firewall

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// liveRules lists this tool's rules as "name|program|addresses|profiles|enabled".
func liveRules(t *testing.T) []string {
	t.Helper()
	var out []string
	err := withPolicy(func(_, rules *ole.IDispatch) error {
		return oleutil.ForEach(rules, func(v *ole.VARIANT) error {
			defer v.Clear()
			r := v.ToIDispatch()
			var f []string
			for _, p := range []string{"Name", "ApplicationName", "RemoteAddresses", "Profiles", "Enabled"} {
				pv, err := oleutil.GetProperty(r, p)
				if err != nil {
					return err
				}
				f = append(f, fmt.Sprint(pv.Value()))
				pv.Clear()
			}
			if strings.HasPrefix(f[0], ruleName) {
				out = append(out, strings.Join(f, "|"))
			}
			return nil
		})
	})
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	return out
}

// TestLiveFirewall changes the real firewall, so it runs only elevated with
// DBD_FW_LIVE=1 and DBD_FW_LIVE_EXE set to an existing exe, and only when no
// rules of this tool exist yet.
func TestLiveFirewall(t *testing.T) {
	program := os.Getenv("DBD_FW_LIVE_EXE")
	if os.Getenv("DBD_FW_LIVE") != "1" || program == "" {
		t.Skip("set DBD_FW_LIVE=1 and DBD_FW_LIVE_EXE in an elevated shell")
	}
	if r := liveRules(t); len(r) > 0 {
		t.Skipf("rules already present, leaving them alone: %v", r)
	}
	t.Cleanup(func() { _ = Clear() })
	if err := store.ready(); err != nil {
		t.Fatalf("ready: %v", err)
	}
	ips := []string{"192.0.2.1", "2001:db8::1"}
	for i := 0; i < maxAddrsPerRule; i++ {
		ips = append(ips, fmt.Sprintf("198.51.100.%d", i%250))
	}
	if err := Apply([]string{program}, ips); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if r := liveRules(t); len(r) != 2 {
		t.Fatalf("want 2 rules for %d addresses, got %v", len(ips), r)
	}
	if err := Apply([]string{program}, []string{"203.0.113.9", "2001:db8::2"}); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if err := Add([]string{program}, []string{"203.0.113.10"}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	rules := liveRules(t)
	if len(rules) != 2 {
		t.Fatalf("want the swapped rule plus the added one, got %v", rules)
	}
	want := strings.ReplaceAll(program, "/", `\`)
	for _, r := range rules {
		f := strings.Split(r, "|")
		if f[0] != ruleName || !strings.EqualFold(f[1], want) || f[3] != "2147483647" || f[4] != "true" {
			t.Errorf("rule = %q", r)
		}
	}
	if !strings.Contains(strings.Join(rules, " "), "2001:db8::2") {
		t.Errorf("IPv6 address missing: %v", rules)
	}
	// A refused value must come back as a readable error, and change nothing.
	if err := store.add(ruleName, want, []string{"not-an-address"}); err == nil || !strings.Contains(err.Error(), "parameter is incorrect") {
		t.Errorf("bad address: %v", err)
	}
	if err := Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if r := liveRules(t); len(r) != 0 {
		t.Fatalf("Clear left %v", r)
	}
}
