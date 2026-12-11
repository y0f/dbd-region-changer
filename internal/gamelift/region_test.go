package gamelift

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func codes(regions []Region) []string {
	var out []string
	for _, r := range regions {
		out = append(out, r.Code)
	}
	slices.Sort(out)
	return out
}

func TestRegionHosts(t *testing.T) {
	r := NewRegion("ap-east-1")
	if r.Name != "Asia Pacific (Hong Kong)" || r.Beacon() != "gamelift-ping.ap-east-1.api.aws" {
		t.Errorf("region = %+v, beacon %q", r, r.Beacon())
	}
	if got := NewRegion("xx-new-1").Name; got != "xx-new-1" {
		t.Errorf("unknown region's label = %q", got)
	}
}

func TestEveryCoreRegionHasAName(t *testing.T) {
	for _, code := range core {
		if names[code] == "" {
			t.Errorf("%s has no name", code)
		}
	}
}

// A failed lookup hides a region that may have no GameLift, but never a core
// one: a lock would leave it open.
func TestDiscover(t *testing.T) {
	ctx := context.Background()
	down := func(context.Context, string) ([]string, error) { return nil, errors.New("offline") }
	if got := codes(Discover(ctx, down, nil)); len(got) != len(names)-len(withoutBeacon) || slices.Contains(got, "eu-central-2") || !slices.Contains(got, "eu-north-1") {
		t.Errorf("offline: %v", got)
	}
	some := func(_ context.Context, host string) ([]string, error) {
		switch host {
		case "gamelift-ping.eu-west-3.api.aws", "gamelift-ping.xx-new-1.api.aws":
			return []string{"192.0.2.1"}, nil
		}
		return nil, errors.New("no such host")
	}
	got := codes(Discover(ctx, some, []string{"xx-new-1", "xx-none-1", "us-east-1"}))
	want := slices.Sorted(slices.Values(append(slices.Clone(core), "eu-west-3", "xx-new-1")))
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
