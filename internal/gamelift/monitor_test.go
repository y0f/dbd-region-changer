package gamelift

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

var hongKong = NewRegion("ap-east-1")

// testMonitor measures regions on a network where live maps each answering
// beacon address to its round trip.
func testMonitor(live map[string]time.Duration, regions ...Region) *Monitor {
	return &Monitor{
		regions: regions,
		results: make([]Latency, len(regions)),
		changed: make(chan struct{}, 1),
		lookup:  func(context.Context, string) ([]string, error) { return nil, errors.New("no address") },
		ping: func(_ context.Context, ip string) Latency {
			if rtt, ok := live[ip]; ok {
				return Latency{Live, rtt, 0}
			}
			return Latency{Status: Down}
		},
		estimate: func(context.Context, Region) Latency { return Latency{Status: Down} },
	}
}

func lookupOf(ips ...string) func(context.Context, string) ([]string, error) {
	return func(context.Context, string) ([]string, error) { return ips, nil }
}

func TestMeasureFollowsBeacon(t *testing.T) {
	ctx := context.Background()
	live := map[string]time.Duration{"192.0.2.2": 90, "2001:db8::1": 70}
	m := testMonitor(live, hongKong)
	m.lookup = lookupOf("192.0.2.1", "192.0.2.2", "2001:db8::1", "2001:db8::2")
	var b beacon
	if l := m.measure(ctx, hongKong, &b); l.RTT != 70 || !slices.Equal(b.ips, []string{"2001:db8::1"}) {
		t.Fatalf("got %+v, kept %v", l, b.ips)
	}
	m.lookup = func(context.Context, string) ([]string, error) { t.Error("looked up again"); return nil, nil }
	m.measure(ctx, hongKong, &b)

	delete(live, "2001:db8::1") // rotated out of the pool
	m.measure(ctx, hongKong, &b)
	m.lookup = lookupOf("192.0.2.1", "192.0.2.2")
	b.nextLookup = time.Time{}
	if l := m.measure(ctx, hongKong, &b); l.Status != Down {
		t.Fatalf("dead address: %+v", l)
	}
	if l := m.measure(ctx, hongKong, &b); l.RTT != 90 {
		t.Fatalf("the other address: %+v", l)
	}
}

func TestMeasureEstimates(t *testing.T) {
	m := testMonitor(nil, hongKong)
	m.estimate = func(context.Context, Region) Latency { return Latency{Estimated, 50, 0} }
	if l := m.measure(context.Background(), hongKong, &beacon{}); l.Status != Estimated {
		t.Fatalf("got %+v", l)
	}
}

// A dead beacon is looked up now and then, not with every measurement.
func TestLookupsForDeadBeaconAreSpaced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := testMonitor(nil, hongKong)
		lookups := 0
		m.lookup = func(context.Context, string) ([]string, error) { lookups++; return []string{"dead"}, nil }
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()
		m.Run(ctx)
		if lookups < 8 || lookups > 11 {
			t.Errorf("%d lookups in 5 minutes", lookups)
		}
	})
}

// A region that hangs must not hold up the others.
func TestRunMeasuresRegionsIndependently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stuck := NewRegion("us-east-1")
		m := testMonitor(map[string]time.Duration{"a": 70}, stuck, hongKong)
		m.lookup = func(ctx context.Context, host string) ([]string, error) {
			if host == stuck.Beacon() {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []string{"a"}, nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); m.Run(ctx) }()
		<-m.Changed()
		if got := m.Results(); got[0].Status != Pending || got[1].Status != Live {
			t.Errorf("results = %+v", got)
		}
		if r, l := m.Fastest(); r != hongKong || l.RTT != 70 {
			t.Errorf("fastest = %+v, %+v", r, l)
		}
		if got := m.Of(hongKong.Code); got.RTT != 70 {
			t.Errorf("Hong Kong = %+v", got)
		}
		if got := m.Of("nowhere"); got.Status != Pending {
			t.Errorf("unknown region = %+v", got)
		}
		cancel()
		<-done
		if got := m.Results(); got[0].Status != Pending {
			t.Errorf("a cancelled measurement became a result: %+v", got[0])
		}
	})
}
