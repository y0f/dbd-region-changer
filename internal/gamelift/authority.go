package gamelift

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	dnsTimeout = 2 * time.Second
	// dnsIdle is how long after one answer to wait for another.
	dnsIdle = 500 * time.Millisecond
	// maxSockets caps the lookups in flight. Opening hundreds of UDP flows
	// at once makes Windows and home routers delay and drop datagrams for
	// seconds after, the pings that follow among them.
	maxSockets = 16
	// maxWaiting caps the unanswered queries of one. Bursts get dropped.
	maxWaiting = 4
	// dnsAttempts is how often an unanswered query is tried.
	dnsAttempts = 3
	// maxSilent is how many nameservers in a row may not answer before the
	// others are taken for blocked as well, which saves waiting for each.
	maxSilent = 2 * maxSockets
	// silentFor is how long until they are tried again.
	silentFor = 30 * time.Second
)

// authority asks a name's authoritative nameservers. Unlike a resolver they
// cache nothing, so each query draws from the address pool afresh, and enough
// of them see all of it.
type authority struct {
	nameservers func(ctx context.Context, host string) ([]string, error)
	timeout     time.Duration
	slots       chan struct{}
	silent      atomic.Int32 // nameservers in a row that did not answer
	silentAt    atomic.Int64 // when the last did not, in Unix seconds
}

// errBlocked means that no nameserver at all answers.
var errBlocked = errors.New("DNS to nameservers seems blocked")

func newAuthority() *authority {
	return &authority{
		nameservers: (&zoneCache{}).nameservers,
		timeout:     dnsTimeout,
		slots:       make(chan struct{}, maxSockets),
	}
}

// lookup queries the nameservers rounds times for each address family, in
// turn. What one does not answer, another is asked. It fails only if none
// answered anything.
func (a *authority) lookup(ctx context.Context, host string, rounds int) ([]string, error) {
	name, err := dnsmessage.NewName(host + ".")
	if err != nil {
		return nil, err
	}
	servers, err := a.nameservers(ctx, host)
	if err != nil {
		return nil, err
	}
	// Random servers first, as a few rounds do not reach every one, and the
	// first may be dead.
	servers = slices.Clone(servers)
	rand.Shuffle(len(servers), func(i, j int) { servers[i], servers[j] = servers[j], servers[i] })
	var questions []dnsmessage.Question
	for range rounds {
		for _, qtype := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
			questions = append(questions, dnsmessage.Question{Name: name, Type: qtype, Class: dnsmessage.ClassINET})
		}
	}

	var ips []string
	var errs []error
	asked := len(questions)
	for attempt := 0; attempt < dnsAttempts && len(questions) > 0; attempt++ {
		type reply struct {
			ips        []string
			unanswered []dnsmessage.Question
			err        error
		}
		replies := make([]reply, len(servers))
		var wg sync.WaitGroup
		for i := range servers {
			var share []dnsmessage.Question
			for q := i; q < len(questions); q += len(servers) {
				share = append(share, questions[q])
			}
			if len(share) == 0 {
				continue
			}
			// Each attempt moves the questions on to the next server.
			server := servers[(i+attempt)%len(servers)]
			wg.Go(func() {
				var r reply
				r.ips, r.unanswered, r.err = a.ask(ctx, server, share)
				replies[i] = r
			})
		}
		wg.Wait()
		questions = nil
		for _, r := range replies {
			ips = append(ips, r.ips...)
			questions = append(questions, r.unanswered...)
			if r.err != nil {
				errs = append(errs, r.err)
			}
		}
		if ctx.Err() != nil {
			break
		}
	}
	if len(questions) == asked {
		return nil, errors.Join(errs...)
	}
	return ips, nil
}

// ask puts questions to server, all over one socket, and collects the
// addresses in its answers. It also returns the questions not answered, and
// why.
func (a *authority) ask(ctx context.Context, server string, questions []dnsmessage.Question) (ips []string, unanswered []dnsmessage.Question, err error) {
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	case <-ctx.Done():
		return nil, questions, ctx.Err()
	}
	if a.silent.Load() >= maxSilent && time.Since(time.Unix(a.silentAt.Load(), 0)) < silentFor {
		return nil, questions, errBlocked
	}
	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", server)
	if err != nil {
		return nil, questions, err
	}
	defer conn.Close()
	// Ends the reads below.
	defer context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })()

	waiting := map[uint16]dnsmessage.Question{}
	left := func() []dnsmessage.Question {
		return slices.AppendSeq(slices.Clone(questions), maps.Values(waiting))
	}
	buf := make([]byte, 1232)
	for len(questions) > 0 || len(waiting) > 0 {
		for len(questions) > 0 && len(waiting) < maxWaiting {
			id := uint16(rand.Uint32())
			if _, taken := waiting[id]; taken {
				continue
			}
			msg := dnsmessage.Message{Header: dnsmessage.Header{ID: id}, Questions: questions[:1]}
			packed, err := msg.Pack()
			if err != nil {
				return ips, left(), err
			}
			if _, err := conn.Write(packed); err != nil {
				return ips, left(), err
			}
			waiting[id] = questions[0]
			questions = questions[1:]
		}

		n, err := conn.Read(buf)
		if err != nil {
			if caller.Err() == nil { // else it was not given the time
				a.silent.Add(1)
				a.silentAt.Store(time.Now().Unix())
			}
			return ips, left(), err
		}
		var resp dnsmessage.Message
		if resp.Unpack(buf[:n]) != nil || !resp.Response {
			continue // not an answer
		}
		if _, ok := waiting[resp.ID]; !ok {
			continue
		}
		a.silent.Store(0)
		if resp.RCode != dnsmessage.RCodeSuccess || !resp.Authoritative {
			return ips, left(), fmt.Errorf("%s answered %s, authoritative: %v", server, resp.RCode, resp.Authoritative)
		}
		delete(waiting, resp.ID)
		for _, rr := range resp.Answers {
			switch body := rr.Body.(type) {
			case *dnsmessage.AResource:
				ips = append(ips, netip.AddrFrom4(body.A).String())
			case *dnsmessage.AAAAResource:
				ips = append(ips, netip.AddrFrom16(body.AAAA).String())
			}
		}
		// Whatever is still on its way now will be here soon.
		_ = conn.SetReadDeadline(time.Now().Add(dnsIdle))
		if ctx.Err() != nil {
			return ips, left(), ctx.Err()
		}
	}
	return ips, nil, nil
}

// zoneCache remembers the nameservers of zones, so that only the first
// lookup of a name has to find them.
type zoneCache struct {
	mu    sync.Mutex
	zones map[string][]string
}

// nameservers returns the "ip:53" servers of the closest zone above host.
func (c *zoneCache) nameservers(ctx context.Context, host string) ([]string, error) {
	errs := []error{errors.New("no nameserver found for " + host)}
	for zone := host; strings.Contains(zone, "."); _, zone, _ = strings.Cut(zone, ".") {
		c.mu.Lock()
		servers := c.zones[zone]
		c.mu.Unlock()
		if len(servers) > 0 {
			return servers, nil
		}
		records, err := net.DefaultResolver.LookupNS(ctx, zone)
		if err != nil {
			errs = append(errs, err)
			var dnsErr *net.DNSError
			if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
				continue // host is in a zone further up
			}
			break
		}
		for _, ns := range records {
			// IPv6 to the nameserver may not be routed.
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", ns.Host)
			if err != nil {
				errs = append(errs, err)
			}
			for _, ip := range ips {
				servers = append(servers, netip.AddrPortFrom(ip.Unmap(), 53).String())
			}
		}
		if len(servers) == 0 {
			continue
		}
		c.mu.Lock()
		if c.zones == nil {
			c.zones = map[string][]string{}
		}
		c.zones[zone] = servers
		c.mu.Unlock()
		return servers, nil
	}
	return nil, errors.Join(errs...)
}
