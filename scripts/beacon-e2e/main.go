//go:build linux

// Command beacon-e2e checks the Linux region lock against the real beacons,
// with real iptables rules. It runs as root in a throwaway container, see
// build/Dockerfile.arch-e2e, and changes only that container's firewall.
//
// It blocks every region but one, as the app does, then pings every address
// any beacon has. Only those of the one region may answer. After the lock is
// removed, all that did before must again.
package main

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"slices"
	"sync"

	"github.com/y0f/dbd-region-changer/internal/firewall"
	"github.com/y0f/dbd-region-changer/internal/gamelift"
)

func main() {
	open := flag.String("open", "us-east-1", "region left open")
	flag.Parse()
	if err := check(context.Background(), *open); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("PASS")
}

func check(ctx context.Context, open string) error {
	resolver := gamelift.NewResolver()
	addrs := map[string][]string{}
	var block []string
	for _, r := range gamelift.Discover(ctx, resolver.Lookup, nil) {
		ips, err := resolver.Pool(ctx, r.Beacon())
		if err != nil {
			return err
		}
		addrs[r.Code] = ips
		if r.Code != open {
			block = append(block, ips...)
		}
	}
	fmt.Printf("%d regions, blocking %d addresses\n", len(addrs), len(block))

	// A beacon can be down, or out of reach from here.
	before := answering(ctx, addrs)
	if !slices.Contains(before, open) {
		return fmt.Errorf("%s does not answer, pick another", open)
	}
	fmt.Printf("%d regions answer\n", len(before))

	if err := firewall.Apply(nil, block); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	if got := answering(ctx, addrs); len(got) != 1 || got[0] != open {
		return fmt.Errorf("locked to %s, but these answer: %v", open, got)
	}
	if err := firewall.Clear(); err != nil {
		return fmt.Errorf("unlock: %w", err)
	}
	if got := answering(ctx, addrs); !slices.Equal(got, before) {
		return fmt.Errorf("unlocked, but these answer: %v, not %v", got, before)
	}
	return nil
}

// answering returns the regions with any beacon address that answers. It
// skips IPv6, which containers do not route.
func answering(ctx context.Context, addrs map[string][]string) []string {
	var mu sync.Mutex
	var wg sync.WaitGroup
	up := map[string]bool{}
	for code, ips := range addrs {
		for _, ip := range ips {
			if !netip.MustParseAddr(ip).Is4() {
				continue
			}
			wg.Go(func() {
				if gamelift.Ping(ctx, ip).Status == gamelift.Live {
					mu.Lock()
					defer mu.Unlock()
					up[code] = true
				}
			})
		}
	}
	wg.Wait()
	return slices.Sorted(maps.Keys(up))
}
