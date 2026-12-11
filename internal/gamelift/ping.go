package gamelift

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"sync"
	"time"
)

// Status says how a Latency was measured.
type Status int

const (
	Pending   Status = iota // not measured yet
	Live                    // the beacon answered
	Estimated               // the beacon did not, another server in the region did
	Down                    // nothing answered
)

// Latency is one measurement of a region.
type Latency struct {
	Status Status
	RTT    time.Duration // average round trip, if Live or Estimated
	Loss   float64       // share of pings lost, 0 to 1, if Live
}

// Known reports whether l has a round trip.
func (l Latency) Known() bool { return l.Status == Live || l.Status == Estimated }

// Better reports whether l is worth more than o: measured rather than
// estimated, then faster.
func (l Latency) Better(o Latency) bool {
	if !l.Known() || !o.Known() {
		return l.Known()
	}
	if l.Status != o.Status {
		return l.Status == Live
	}
	return l.RTT < o.RTT
}

const (
	beaconPort = "7770"
	pings      = 5
	// pingInterval spaces the pings. A beacon answers three a second per
	// socket and drops the rest, which would look like packet loss.
	pingInterval = 400 * time.Millisecond
	// pingTimeout is how long the game waits for a beacon.
	pingTimeout = 2500 * time.Millisecond
)

// Ping measures the beacon at ip, as the game does. Beacons echo every
// non-empty datagram.
func Ping(ctx context.Context, ip string) Latency {
	return ping(ctx, net.JoinHostPort(ip, beaconPort), pings, pingInterval, pingTimeout)
}

// ping sends n datagrams to addr and averages the echoes that arrive within
// timeout of the last.
func ping(ctx context.Context, addr string, n int, interval, timeout time.Duration) Latency {
	conn, err := net.Dial("udp", addr)
	if err != nil {
		return Latency{Status: Down}
	}
	defer conn.Close()
	start := time.Now()
	deadline := start.Add(time.Duration(n-1)*interval + timeout)
	_ = conn.SetReadDeadline(deadline)
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	// Each datagram carries its number and its send time, so sender and
	// reader share nothing.
	go func() {
		for i := range n {
			if i > 0 {
				time.Sleep(interval)
			}
			msg := binary.BigEndian.AppendUint32(nil, uint32(i))
			msg = binary.BigEndian.AppendUint64(msg, uint64(time.Since(start)))
			if _, err := conn.Write(msg); errors.Is(err, net.ErrClosed) {
				return
			}
		}
	}()

	var total time.Duration
	seen := make([]bool, n)
	got := 0
	buf := make([]byte, 64)
	for got < n {
		size, err := conn.Read(buf)
		switch {
		case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, net.ErrClosed):
			return latency(total, got, n)
		case err != nil:
			// An ICMP error for one ping, which says nothing of the others.
			if time.Now().After(deadline) {
				return latency(total, got, n)
			}
			time.Sleep(10 * time.Millisecond)
			continue
		case size != 12:
			continue
		}
		i := binary.BigEndian.Uint32(buf)
		rtt := time.Since(start) - time.Duration(binary.BigEndian.Uint64(buf[4:]))
		if i >= uint32(n) || seen[i] || rtt < 0 {
			continue // a duplicate, or not an echo
		}
		seen[i] = true
		got++
		total += rtt
	}
	return latency(total, got, n)
}

func latency(total time.Duration, got, sent int) Latency {
	if got == 0 {
		return Latency{Status: Down}
	}
	return Latency{
		Status: Live,
		RTT:    total / time.Duration(got),
		Loss:   float64(sent-got) / float64(sent),
	}
}

// pingAll measures every address at once and returns the one with the least
// loss, then the lowest round trip.
func pingAll(ctx context.Context, ips []string, ping func(context.Context, string) Latency) (best string, l Latency) {
	results := make([]Latency, len(ips))
	var wg sync.WaitGroup
	for i, ip := range ips {
		wg.Go(func() { results[i] = ping(ctx, ip) })
	}
	wg.Wait()
	l = Latency{Status: Down}
	for i, r := range results {
		if r.Status != Live {
			continue
		}
		if l.Status != Live || r.Loss < l.Loss || r.Loss == l.Loss && r.RTT < l.RTT {
			best, l = ips[i], r
		}
	}
	return best, l
}

// proxyNet is where VPN programs point every name, to connect for it.
var proxyNet = netip.MustParsePrefix("198.18.0.0/15")

// Estimate times TCP connects to another AWS server in the region.
func Estimate(ctx context.Context, r Region) Latency {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", r.endpoint())
	if err != nil {
		return Latency{Status: Down}
	}
	for _, ip := range ips {
		// A DNS filter's address, or a proxy's, would measure this computer.
		if len(usable([]string{ip.String()})) > 0 && !proxyNet.Contains(ip.Unmap()) {
			return estimate(ctx, net.JoinHostPort(ip.String(), "443"))
		}
	}
	return Latency{Status: Down}
}

// estimate takes the fastest of three connects; a slow one measures the
// server's queue, not the distance.
func estimate(ctx context.Context, addr string) Latency {
	l := Latency{Status: Down}
	for range 3 {
		start := time.Now()
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		if err != nil {
			break
		}
		rtt := time.Since(start)
		conn.Close()
		if l.Status == Down || rtt < l.RTT {
			l = Latency{Status: Estimated, RTT: rtt}
		}
	}
	return l
}
