package gamelift

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const beaconHost = "gamelift-ping.eu-central-1.api.aws"

// Beacons have three addresses per family.
var beaconPool = []string{"192.0.2.10", "192.0.2.20", "192.0.2.30", "2001:db8::10", "2001:db8::20", "2001:db8::30"}

func udpServer(t *testing.T) net.PacketConn {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}

// nameserver answers like AWS's: each query with a random address of the pool.
func nameserver(t *testing.T, rcode dnsmessage.RCode) string {
	t.Helper()
	pc := udpServer(t)
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var q dnsmessage.Message
			if q.Unpack(buf[:n]) != nil || len(q.Questions) != 1 {
				continue
			}
			resp := dnsmessage.Message{
				Header:    dnsmessage.Header{ID: q.ID, Response: true, Authoritative: true, RCode: rcode},
				Questions: q.Questions,
			}
			hdr := dnsmessage.ResourceHeader{Name: q.Questions[0].Name, Type: q.Questions[0].Type, Class: dnsmessage.ClassINET}
			i := rand.IntN(3)
			switch hdr.Type {
			case dnsmessage.TypeA:
				ip := netip.MustParseAddr(beaconPool[i])
				resp.Answers = []dnsmessage.Resource{{Header: hdr, Body: &dnsmessage.AResource{A: ip.As4()}}}
			case dnsmessage.TypeAAAA:
				ip := netip.MustParseAddr(beaconPool[3+i])
				resp.Answers = []dnsmessage.Resource{{Header: hdr, Body: &dnsmessage.AAAAResource{AAAA: ip.As16()}}}
			}
			out, err := resp.Pack()
			if err != nil {
				continue
			}
			stray := slices.Clone(out)
			stray[0] ^= 0xff // another ID: must be ignored
			_, _ = pc.WriteTo(stray, from)
			_, _ = pc.WriteTo(out, from)
		}
	}()
	return pc.LocalAddr().String()
}

func testAuthority(servers ...string) *authority {
	return &authority{
		nameservers: func(context.Context, string) ([]string, error) {
			if len(servers) == 0 {
				return nil, errors.New("no nameserver")
			}
			return servers, nil
		},
		timeout: 300 * time.Millisecond,
		slots:   make(chan struct{}, 16),
	}
}

func poolOf(ips []string) []string {
	slices.Sort(ips)
	return slices.Compact(ips)
}

// Issue #1: part of the pool unseen is a region left open. A dead nameserver
// must not hide any either.
func TestAuthorityFindsWholePool(t *testing.T) {
	dead := udpServer(t).LocalAddr().String()
	live := nameserver(t, dnsmessage.RCodeSuccess)
	for _, servers := range [][]string{{live}, {dead, live}} {
		got, err := testAuthority(servers...).lookup(context.Background(), beaconHost, poolRounds)
		if err != nil || !slices.Equal(poolOf(got), beaconPool) {
			t.Errorf("%d servers: got %v, %v", len(servers), poolOf(got), err)
		}
	}
}

func TestAuthorityFails(t *testing.T) {
	for name, a := range map[string]*authority{
		"dead server": testAuthority(udpServer(t).LocalAddr().String()),
		"NXDOMAIN":    testAuthority(nameserver(t, dnsmessage.RCodeNameError)),
		"no server":   testAuthority(),
	} {
		if got, err := a.lookup(context.Background(), beaconHost, 2); err == nil {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestAuthorityStopsWithContext(t *testing.T) {
	a := testAuthority(udpServer(t).LocalAddr().String())
	a.timeout = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := a.lookup(ctx, beaconHost, 4); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}

// Hundreds of sockets at once made Windows drop the pings that followed.
func TestAuthorityCapsSockets(t *testing.T) {
	a := testAuthority(udpServer(t).LocalAddr().String())
	a.timeout = 20 * time.Millisecond
	a.slots = make(chan struct{}, 1)
	start := time.Now()
	done := make(chan struct{})
	for range 5 {
		go func() { _, _ = a.lookup(context.Background(), beaconHost, 4); done <- struct{}{} }()
	}
	for range 5 {
		<-done
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Errorf("5 lookups in %v, so not one by one", d)
	}
}

// Where port 53 is blocked, waiting for every nameserver would take ages.
func TestAuthorityGivesUp(t *testing.T) {
	a := testAuthority(udpServer(t).LocalAddr().String())
	a.timeout = time.Minute
	a.silent.Store(maxSilent)
	a.silentAt.Store(time.Now().Unix())
	if _, err := a.lookup(context.Background(), beaconHost, 4); !errors.Is(err, errBlocked) {
		t.Errorf("err = %v", err)
	}
	a.silentAt.Store(time.Now().Add(-silentFor).Unix())
	a.timeout = 10 * time.Millisecond
	if _, err := a.lookup(context.Background(), beaconHost, 4); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("never tried again: %v", err)
	}
}

// Lookups cut short by their caller say nothing about the nameservers.
func TestAuthorityCancelledIsNotSilent(t *testing.T) {
	a := testAuthority(udpServer(t).LocalAddr().String())
	a.timeout = time.Minute
	for range maxSilent {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
		_, _ = a.lookup(ctx, beaconHost, 1)
		cancel()
	}
	if n := a.silent.Load(); n != 0 {
		t.Errorf("%d nameservers taken for silent", n)
	}
}
