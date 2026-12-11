package gamelift

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func testCatalog(t *testing.T, h http.HandlerFunc) *Catalog {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Catalog{path: filepath.Join(t.TempDir(), "new", "regions.json"), url: srv.URL, client: srv.Client()}
}

func TestCatalogUpdate(t *testing.T) {
	downloads := 0
	c := testCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		downloads++
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(`{"prefixes":[{"region":"us-east-1"},{"region":"eu-west-1"},{"region":"us-east-1"},
			{"region":"GLOBAL"},{"region":"cn-north-1"},{"region":"us-gov-west-1"},{"region":"eusc-de-east-1"},
			{"region":"us-east-1 evil.example"},{"region":"eu-west-1\n1.2.3.4"},{"region":"../x-1"}]}`))
	})
	if got := c.Regions(); got != nil {
		t.Fatalf("before the first update: %v", got)
	}
	for range 2 {
		if err := c.Update(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := c.Regions(); !slices.Equal(got, []string{"eu-west-1", "us-east-1"}) {
			t.Fatalf("regions = %v", got)
		}
	}
	if downloads != 1 {
		t.Errorf("downloaded %d times", downloads)
	}
}

// A failed update keeps the regions known.
func TestCatalogUpdateFails(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"error status": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"not json":     func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"no regions":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"prefixes":[]}`)) },
	} {
		c := testCatalog(t, h)
		c.path = filepath.Join(t.TempDir(), "regions.json")
		if err := os.WriteFile(c.path, []byte(`{"codes":["us-east-1"]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := c.Update(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
		if got := c.Regions(); !slices.Equal(got, []string{"us-east-1"}) {
			t.Errorf("%s: regions = %v", name, got)
		}
	}
}

// Any program can write the cache, and its codes reach the hosts file.
func TestCatalogIgnoresTamperedCache(t *testing.T) {
	c := testCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" {
			t.Error("revalidated a tampered cache")
		}
		_, _ = w.Write([]byte(`{"prefixes":[{"region":"us-east-1"}]}`))
	})
	c.path = filepath.Join(t.TempDir(), "regions.json")
	if err := os.WriteFile(c.path, []byte(`{"etag":"x","codes":["us-east-1","eu-west-1\n6.6.6.6 evil"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := c.Regions(); got != nil {
		t.Errorf("regions = %v", got)
	}
	if err := c.Update(context.Background()); err != nil || len(c.Regions()) != 1 {
		t.Errorf("update = %v, regions %v", err, c.Regions())
	}
}
