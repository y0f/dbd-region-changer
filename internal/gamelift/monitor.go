package gamelift

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	measureInterval = 3 * time.Second
	// retryLookup spaces the lookups for a beacon that does not answer.
	retryLookup = 30 * time.Second
)

// Monitor keeps measuring the latency of a list of regions.
type Monitor struct {
	regions  []Region
	lookup   func(ctx context.Context, host string) ([]string, error)
	ping     func(ctx context.Context, ip string) Latency
	estimate func(ctx context.Context, r Region) Latency
	changed  chan struct{}

	mu      sync.Mutex
	results []Latency
}

// NewMonitor returns a Monitor of regions, idle until Run.
func NewMonitor(regions []Region, resolver *Resolver) *Monitor {
	return &Monitor{
		regions:  regions,
		lookup:   resolver.Lookup,
		ping:     Ping,
		estimate: Estimate,
		changed:  make(chan struct{}, 1),
		results:  make([]Latency, len(regions)),
	}
}

// Results returns the latest measurements, in the order of the regions.
func (m *Monitor) Results() []Latency {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.results)
}

// Of returns the latest measurement of the region called code.
func (m *Monitor) Of(code string) Latency {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.regions, func(r Region) bool { return r.Code == code })
	if i < 0 {
		return Latency{}
	}
	return m.results[i]
}

// Fastest returns the region with the best measurement, which is not Known
// if there is none.
func (m *Monitor) Fastest() (Region, Latency) {
	var region Region
	var best Latency
	for i, l := range m.Results() {
		if l.Better(best) {
			region, best = m.regions[i], l
		}
	}
	return region, best
}

// Changed receives after results change. Changes in quick succession can
// arrive as one.
func (m *Monitor) Changed() <-chan struct{} { return m.changed }

// Run measures until ctx ends. Every region has its own loop, so one that
// does not answer never holds up the rest.
func (m *Monitor) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for i, r := range m.regions {
		wg.Go(func() {
			var b beacon
			for ctx.Err() == nil {
				l := m.measure(ctx, r, &b)
				if ctx.Err() != nil {
					return // cut short, so not a result
				}
				m.mu.Lock()
				m.results[i] = l
				m.mu.Unlock()
				select {
				case m.changed <- struct{}{}:
				default: // already pending
				}
				select {
				case <-ctx.Done():
				case <-time.After(measureInterval):
				}
			}
		})
	}
	wg.Wait()
}

// beacon is what a region's loop knows of its beacon.
type beacon struct {
	ips        []string // to try; once one answered, only that
	nextLookup time.Time
}

// measure pings the region's beacon. Addresses that do not answer are
// dropped, as pools rotate, and new ones looked up when none are left. Where
// that fails, which a lock on Linux makes it do, it estimates.
func (m *Monitor) measure(ctx context.Context, r Region, b *beacon) Latency {
	if len(b.ips) == 0 && time.Now().After(b.nextLookup) {
		b.ips, _ = m.lookup(ctx, r.Beacon())
		b.nextLookup = time.Now().Add(retryLookup)
	}
	try := onePerFamily(b.ips)
	ip, l := pingAll(ctx, try, m.ping)
	if l.Status == Live {
		b.ips = []string{ip}
		return l
	}
	b.ips = slices.DeleteFunc(b.ips, func(ip string) bool { return slices.Contains(try, ip) })
	return m.estimate(ctx, r)
}

// onePerFamily returns the first IPv4 and the first IPv6 address of ips:
// either can be unrouted, but more only cost traffic.
func onePerFamily(ips []string) []string {
	var v4, v6 []string
	for _, ip := range ips {
		if strings.Contains(ip, ":") {
			v6 = append(v6, ip)
		} else {
			v4 = append(v4, ip)
		}
	}
	return slices.Concat(v4[:min(1, len(v4))], v6[:min(1, len(v6))])
}
