package hosts

import (
	"errors"
	"testing"
)

func TestHelperRefuses(t *testing.T) {
	const beacon = "gamelift-ping.eu-west-1.api.aws"
	for name, c := range map[string]struct {
		change
		ok bool
	}{
		"beacon":        {change{Remove: []string{beacon, "gamelift.eu-west-1.amazonaws.com"}, Add: []Entry{{"3.5.140.1", beacon}}}, true},
		"other name":    {change{Add: []Entry{{"3.5.140.1", "example.com"}}}, false},
		"hidden name":   {change{Add: []Entry{{"3.5.140.1", beacon + ".example.com"}}}, false},
		"removes other": {change{Remove: []string{"localhost"}}, false},
		"local address": {change{Add: []Entry{{"127.0.0.1", beacon}}}, false},
		"not address":   {change{Add: []Entry{{"x", beacon}}}, false},
		"hidden line":   {change{Add: []Entry{{"2600::1%x\n1.2.3.4 example.com", beacon}}}, false},
	} {
		if err := c.check(); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEditSystemNotRun(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no pkexec
	if err := EditSystem(nil, nil); !errors.Is(err, ErrNotRun) {
		t.Errorf("err = %v", err)
	}
}
