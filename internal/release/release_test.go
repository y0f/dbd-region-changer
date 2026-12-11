package release

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for s, want := range map[string]Version{
		"1.2":       {1, 2, 0, "", 0},
		"v1.2.3":    {1, 2, 3, "", 0},
		"1.2rc4":    {1, 2, 0, "rc", 4},
		"1.2.0.rc1": {1, 2, 0, "rc", 1},
		"1.2.0-b2":  {1, 2, 0, "b", 2},
		"1.2.dev0":  {1, 2, 0, "dev", 0},
		"1.2.0a":    {1, 2, 0, "a", 0},
	} {
		got, err := Parse(s)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %+v, %v", s, got, err)
		}
		if again, err := Parse(got.String()); err != nil || again != got {
			t.Errorf("%q does not survive String: %+v, %v", s, again, err)
		}
	}
}

// Each is older than the next.
func TestCompare(t *testing.T) {
	order := []string{"1.0.9", "1.1.0dev1", "1.1.0a2", "1.1.0b1", "1.1.0rc1", "1.1.0rc2", "1.1.0", "1.1.1", "1.10.0", "2.0"}
	for i, a := range order {
		for j, b := range order {
			va, _ := Parse(a)
			vb, _ := Parse(b)
			if got := va.Compare(vb); (got < 0) != (i < j) || (got > 0) != (i > j) {
				t.Errorf("%s compared to %s = %d", a, b, got)
			}
		}
	}
}

// The build scripts must refuse exactly the tags Parse would: a release built
// from one would carry the wrong version and never be offered as an update.
func TestBuildScriptsCheckTags(t *testing.T) {
	tags := []string{
		"1.2", "1.2.3", "v1.2.3", "1.2rc4", "1.2.0.rc1", "1.2.0-b2", "1.2.dev0", "1.2.0rc", "999999999.2",
		"", "1", "1.2.3.4", "garbage", "1.2.0rc1x", "V1.2", "1.2.0-RC1", "1.2.3-", "1.2.0-rc.4", "1.2.0beta2",
		"1234567890.2", "1.2.0rc1234567890", "１.2.3",
	}
	for path, find := range map[string]string{
		"../../scripts/build-linux.sh":    `\[\[ \$tag =~ (\S+) \]\]`,
		"../../scripts/build-windows.ps1": `\$tag -cmatch '([^']+)'`,
	} {
		script, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(find).FindSubmatch(script)
		if m == nil {
			t.Fatalf("%s: no tag check found", path)
		}
		check := string(m[1])
		if strings.Contains(check, `\d`) {
			t.Errorf(`%s: use [0-9], as \d matches more than ASCII in .NET`, path)
		}
		for _, tag := range tags {
			_, err := Parse(tag)
			if got := regexp.MustCompile(check).MatchString(tag); got != (err == nil) {
				t.Errorf("%s accepts %q = %v, Parse says %v", path, tag, got, err)
			}
		}
	}
}

func TestLatest(t *testing.T) {
	old := latestAPI
	t.Cleanup(func() { latestAPI = old })
	for name, c := range map[string]struct {
		h       http.HandlerFunc
		want    Version
		wantErr string
	}{
		"release": {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"tag_name":"v1.5.0"}`)) }, Version{Major: 1, Minor: 5}, ""},
		"rate limit": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		}, Version{}, "rate limit"},
		"error":    {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }, Version{}, "502"},
		"not json": {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }, Version{}, "unreadable"},
		"odd tag":  {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"tag_name":"nightly"}`)) }, Version{}, "nightly"},
	} {
		srv := httptest.NewServer(c.h)
		latestAPI = srv.URL
		got, err := Latest(context.Background())
		srv.Close()
		if got != c.want || (err == nil) != (c.wantErr == "") || err != nil && !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	latestAPI = "http://127.0.0.1:1"
	if _, err := Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "reach GitHub") {
		t.Errorf("offline: %v", err)
	}
}
