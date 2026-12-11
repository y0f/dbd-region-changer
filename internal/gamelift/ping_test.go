package gamelift

import (
	"context"
	"net"
	"testing"
	"time"
)

// echo answers each datagram with the ones reply returns.
func echo(t *testing.T, reply func(i int, msg []byte) [][]byte) string {
	t.Helper()
	pc := udpServer(t)
	go func() {
		buf := make([]byte, 64)
		for i := 0; ; i++ {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			for _, out := range reply(i, buf[:n]) {
				_, _ = pc.WriteTo(out, from)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func TestPing(t *testing.T) {
	silent := func(int, []byte) [][]byte { return nil }
	for name, c := range map[string]struct {
		reply func(i int, msg []byte) [][]byte
		want  Status
		loss  float64
	}{
		"all echoed":  {func(_ int, m []byte) [][]byte { return [][]byte{m} }, Live, 0},
		"half echoed": {func(i int, m []byte) [][]byte { return [][]byte{m}[i%2:] }, Live, 0.5},
		"duplicates and junk": {func(i int, m []byte) [][]byte {
			if i > 0 {
				return nil
			}
			return [][]byte{[]byte("x"), m, m, make([]byte, 64), {0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}
		}, Live, 0.75},
		"silent": {silent, Down, 0},
	} {
		t.Run(name, func(t *testing.T) {
			l := ping(context.Background(), echo(t, c.reply), 4, 10*time.Millisecond, 150*time.Millisecond)
			if l.Status != c.want || l.Loss != c.loss {
				t.Errorf("got %+v", l)
			}
		})
	}
}

func TestPingMeasuresRoundTrip(t *testing.T) {
	addr := echo(t, func(_ int, m []byte) [][]byte {
		time.Sleep(20 * time.Millisecond)
		return [][]byte{m}
	})
	if l := ping(context.Background(), addr, 3, 60*time.Millisecond, time.Second); l.RTT < 18*time.Millisecond || l.RTT > 200*time.Millisecond {
		t.Errorf("got %+v", l)
	}
}

// Windows reports a closed port as a read error, over and over.
func TestPingClosedPort(t *testing.T) {
	pc := udpServer(t)
	addr := pc.LocalAddr().String()
	pc.Close()
	start := time.Now()
	for _, a := range []string{addr, "not an address"} {
		if l := ping(context.Background(), a, 3, 5*time.Millisecond, 100*time.Millisecond); l.Status != Down {
			t.Errorf("%s: %+v", a, l)
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestPingStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	ping(ctx, udpServer(t).LocalAddr().String(), 5, 10*time.Millisecond, time.Minute)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestPingAllPicksBest(t *testing.T) {
	results := map[string]Latency{
		"lossy": {Live, 10 * time.Millisecond, 0.2},
		"slow":  {Live, 90 * time.Millisecond, 0},
		"best":  {Live, 70 * time.Millisecond, 0},
		"down":  {Status: Down},
	}
	fake := func(_ context.Context, ip string) Latency { return results[ip] }
	if ip, l := pingAll(context.Background(), []string{"lossy", "slow", "down", "best"}, fake); ip != "best" || l != results["best"] {
		t.Errorf("got %s %+v", ip, l)
	}
	if _, l := pingAll(context.Background(), nil, fake); l.Status != Down {
		t.Errorf("no addresses: %+v", l)
	}
}

func TestEstimate(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if l := estimate(context.Background(), ln.Addr().String()); l.Status != Estimated {
		t.Errorf("got %+v", l)
	}
	ln.Close()
	if l := estimate(context.Background(), ln.Addr().String()); l.Status != Down {
		t.Errorf("closed: %+v", l)
	}
}

func TestBetter(t *testing.T) {
	ms := time.Millisecond
	order := []Latency{{Live, 20 * ms, 0}, {Live, 90 * ms, 0}, {Estimated, 1 * ms, 0}, {Estimated, 5 * ms, 0}, {Status: Down}}
	for i, a := range order {
		for j, b := range order {
			if got, want := a.Better(b), i < j; got != want {
				t.Errorf("%+v better than %+v = %v", a, b, got)
			}
		}
	}
	if (Latency{}).Better(Latency{Status: Down}) {
		t.Error("pending beats down")
	}
}
