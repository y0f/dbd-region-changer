package gamelift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const ipRangesURL = "https://ip-ranges.amazonaws.com/ip-ranges.json"

// regionCode matches codes such as "us-east-1". They become host names that
// an elevated process writes to the hosts file, so nothing else from the
// network or the cache, which any program can write, may pass.
var regionCode = regexp.MustCompile(`^[a-z]{2,}(-[a-z]+)+-[0-9]+$`)

// otherPartitions are the prefixes of AWS's separate clouds (China, GovCloud,
// the European sovereign one), which the game cannot use.
var otherPartitions = []string{"cn-", "us-gov-", "us-iso", "eusc-"}

// Catalog remembers the regions AWS publishes, so ones opened after this
// version was built show up too. The list is a download of several MB, so it
// never delays a start: Regions returns the last one, Update fetches the next.
type Catalog struct {
	path   string
	url    string
	client *http.Client
}

// NewCatalog returns a Catalog in the user's cache folder.
func NewCatalog() *Catalog {
	c := &Catalog{url: ipRangesURL, client: http.DefaultClient}
	if dir, err := os.UserCacheDir(); err == nil {
		c.path = filepath.Join(dir, "dbd-region-changer", "ip-ranges-regions.json")
	}
	return c
}

// catalogFile is the cache's format.
type catalogFile struct {
	ETag  string   `json:"etag,omitempty"`
	Codes []string `json:"codes"`
}

// Regions returns the region codes of the last Update, if any.
func (c *Catalog) Regions() []string { return c.read().Codes }

// Update downloads the list, if it changed.
func (c *Catalog) Update(ctx context.Context) error {
	if c.path == "" {
		return errors.New("no cache folder")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return err
	}
	if etag := c.read().ETag; etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil
	case http.StatusOK:
	default:
		return fmt.Errorf("AWS region list: %s", resp.Status)
	}
	var ranges struct {
		Prefixes []struct {
			Region string `json:"region"`
		} `json:"prefixes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ranges); err != nil {
		return fmt.Errorf("AWS region list: %w", err)
	}
	f := catalogFile{ETag: resp.Header.Get("ETag")}
	for _, p := range ranges.Prefixes {
		f.Codes = append(f.Codes, p.Region)
	}
	slices.Sort(f.Codes)
	f.Codes = slices.DeleteFunc(slices.Compact(f.Codes), func(code string) bool { return !validRegion(code) })
	if len(f.Codes) == 0 {
		return errors.New("AWS region list: no regions in it")
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(c.path, data, 0o644)
}

// read returns the cache, or nothing if it is absent, corrupt or tampered
// with, so that the next Update replaces it.
func (c *Catalog) read() catalogFile {
	data, err := os.ReadFile(c.path)
	if err != nil {
		return catalogFile{}
	}
	var f catalogFile
	if json.Unmarshal(data, &f) != nil || !allValid(f.Codes) {
		return catalogFile{}
	}
	return f
}

func allValid(codes []string) bool {
	return len(codes) > 0 && !slices.ContainsFunc(codes, func(c string) bool { return !validRegion(c) })
}

func validRegion(code string) bool {
	return regionCode.MatchString(code) &&
		!slices.ContainsFunc(otherPartitions, func(p string) bool { return strings.HasPrefix(code, p) })
}
