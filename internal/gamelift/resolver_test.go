package gamelift

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func answers(ips ...string) source {
	return func(context.Context, string, int) ([]string, error) { return ips, nil }
}

func fails(context.Context, string, int) ([]string, error) { return nil, errors.New("blocked") }

// hangs is a source whose packets a firewall drops.
func hangs(ctx context.Context, _ string, _ int) ([]string, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func testResolver(sources ...source) *Resolver {
	return &Resolver{sources, 300 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond}
}

func TestResolverMergesSources(t *testing.T) {
	r := testResolver(answers("192.0.2.2", "192.0.2.1"), fails, answers("192.0.2.1", "2001:db8::1"))
	got, err := r.Pool(context.Background(), "host")
	if want := []string{"192.0.2.1", "192.0.2.2", "2001:db8::1"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
}

// Issue #3: DNS-over-HTTPS that never answers must cost neither the result
// nor more than the grace.
func TestResolverOutrunsHangingSource(t *testing.T) {
	start := time.Now()
	got, err := testResolver(hangs, answers("192.0.2.1")).Lookup(context.Background(), "host")
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Fatalf("took %v", d)
	}
}

func TestResolverFails(t *testing.T) {
	for name, r := range map[string]*Resolver{
		"all fail":  testResolver(fails, fails),
		"all hang":  testResolver(hangs, hangs),
		"all empty": testResolver(answers()),
		// What DNS filters and hosts-file blocks answer.
		"unusable": testResolver(answers("0.0.0.0", "::", "127.0.0.1", "::1", "192.168.1.1", "fe80::1%eth0", "224.0.0.1", "junk", "")),
	} {
		if got, err := r.Pool(context.Background(), "host"); err == nil || !strings.Contains(err.Error(), "host") {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

func TestDoH(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch q := r.URL.Query(); {
		case q.Get("name") != "beacon.example":
			t.Errorf("name = %q", q.Get("name"))
		case q.Get("type") == "1":
			_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"type":5,"TTL":60,"data":"x.example."},{"type":1,"TTL":60,"data":"192.0.2.1"}]}`))
		default:
			_, _ = w.Write([]byte(`{"Status":0}`)) // no IPv6
		}
	}))
	defer srv.Close()
	broken := httptest.NewServer(http.NotFoundHandler())
	defer broken.Close()

	d := &doh{srv.Client(), []string{broken.URL, srv.URL}}
	if got, err := d.lookup(context.Background(), "beacon.example", 1); err != nil || !slices.Equal(got, []string{"192.0.2.1"}) {
		t.Errorf("got %v, %v", got, err)
	}
	d.providers = []string{broken.URL}
	if got, err := d.lookup(context.Background(), "beacon.example", 1); err == nil {
		t.Errorf("got %v from a broken provider", got)
	}
}

// What a source found before it was stopped counts.
func TestResolverKeepsPartialAnswers(t *testing.T) {
	partial := func(ctx context.Context, _ string, _ int) ([]string, error) {
		<-ctx.Done() // like authority.lookup, returns what it has
		return []string{"192.0.2.2"}, nil
	}
	for name, r := range map[string]*Resolver{
		"grace over": testResolver(answers("192.0.2.1"), partial),
		"timeout":    testResolver(hangs, partial),
	} {
		got, err := r.Pool(context.Background(), "host")
		if err != nil || !slices.Contains(got, "192.0.2.2") {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
}

// Windows looks nameservers up with a call that no context ends.
func TestResolverOutrunsDeafSource(t *testing.T) {
	deaf := func(context.Context, string, int) ([]string, error) {
		time.Sleep(3 * time.Second)
		return nil, nil
	}
	start := time.Now()
	if got, err := testResolver(deaf, answers("192.0.2.1")).Pool(context.Background(), "host"); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}
