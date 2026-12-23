package gamelift

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"
)

const (
	// A beacon has three addresses per family and each authoritative answer is
	// a random one of them, so 24 draws miss one with a chance of 2e-4.
	poolRounds = 24
	// quickRounds finds an address of each family, if maybe not every one.
	// Two, so that one dead nameserver does not matter.
	quickRounds = 2

	// resolveTimeout bounds a lookup, also where a source never answers.
	resolveTimeout = 12 * time.Second
	// The grace is how long the other sources get once one has answered.
	poolGrace  = 8 * time.Second
	quickGrace = time.Second
	// lastCall is how long the sources get to hand over what they have after
	// that. Not all of them stop when told to.
	lastCall = 200 * time.Millisecond
)

// source looks up host's addresses. A source that samples draws rounds times.
type source func(ctx context.Context, host string, rounds int) ([]string, error)

// Resolver finds the addresses of ping beacons. It asks three sources at
// once and merges their answers, because any of them can be blocked (public
// DNS-over-HTTPS is in China) or incomplete:
//
//   - AWS's own nameservers, which hand out a beacon's whole address pool
//   - DNS-over-HTTPS, which works where port 53 does not
//   - the operating system, which is what the game itself asks
type Resolver struct {
	sources               []source
	timeout               time.Duration
	poolGrace, quickGrace time.Duration
}

// NewResolver returns a Resolver that uses every source.
func NewResolver() *Resolver {
	return &Resolver{
		sources:    []source{newAuthority().lookup, newDoH().lookup, systemLookup},
		timeout:    resolveTimeout,
		poolGrace:  poolGrace,
		quickGrace: quickGrace,
	}
}

// Pool returns every address of host it can find, for blocking them.
func (r *Resolver) Pool(ctx context.Context, host string) ([]string, error) {
	return r.resolve(ctx, host, poolRounds, r.poolGrace)
}

// Lookup returns addresses of host at less cost than Pool.
func (r *Resolver) Lookup(ctx context.Context, host string) ([]string, error) {
	return r.resolve(ctx, host, quickRounds, r.quickGrace)
}

// resolve merges the sources' answers, sorted. It fails if there are none.
func (r *Resolver) resolve(ctx context.Context, host string, rounds int, grace time.Duration) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	type answer struct {
		ips []string
		err error
	}
	answers := make(chan answer, len(r.sources))
	for _, lookup := range r.sources {
		go func() {
			ips, err := lookup(ctx, host, rounds)
			answers <- answer{ips, err}
		}()
	}

	var ips []string
	var errs []error
	var enough, late <-chan time.Time
	done := ctx.Done()
collect:
	for got := 0; got < len(r.sources); {
		select {
		case a := <-answers:
			got++
			if a.err != nil {
				errs = append(errs, a.err)
			}
			ips = append(ips, usable(a.ips)...)
			if len(ips) > 0 && enough == nil {
				enough = time.After(grace)
			}
		case <-enough:
			cancel()
		case <-done:
			errs = append(errs, ctx.Err())
			done, late = nil, time.After(lastCall)
		case <-late:
			break collect
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no address found for %s: %w", host, errors.Join(errs...))
	}
	slices.Sort(ips)
	return slices.Compact(ips), nil
}

// usable keeps the addresses a beacon can have. DNS filters and hosts files
// answer with 0.0.0.0, loopback or the local network, which must be neither
// measured nor blocked.
func usable(ips []string) []string {
	var out []string
	for _, s := range ips {
		ip, err := netip.ParseAddr(s)
		if err != nil {
			continue
		}
		if ip = ip.Unmap().WithZone(""); ip.IsGlobalUnicast() && !ip.IsPrivate() {
			out = append(out, ip.String())
		}
	}
	return out
}

func systemLookup(ctx context.Context, host string, _ int) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}
