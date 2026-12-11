package gamelift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// doh looks names up over DNS-over-HTTPS. Its providers speak the JSON API,
// which Quad9's, for one, does not.
type doh struct {
	client    *http.Client
	providers []string
}

func newDoH() *doh {
	return &doh{http.DefaultClient, []string{"https://cloudflare-dns.com/dns-query", "https://dns.google/resolve"}}
}

// DNS record types.
const (
	typeA    = 1
	typeAAAA = 28
)

// lookup returns the answers of every provider. Their caches differ, so
// together they can know more of a pool.
func (d *doh) lookup(ctx context.Context, host string, _ int) ([]string, error) {
	type answer struct {
		ips []string
		err error
	}
	answers := make(chan answer)
	queries := 0
	for _, provider := range d.providers {
		for _, qtype := range []int{typeA, typeAAAA} {
			queries++
			go func() {
				ips, err := d.query(ctx, provider, host, qtype)
				answers <- answer{ips, err}
			}()
		}
	}
	var ips []string
	var errs []error
	for range queries {
		a := <-answers
		ips = append(ips, a.ips...)
		errs = append(errs, a.err)
	}
	if len(ips) == 0 {
		return nil, errors.Join(errs...)
	}
	return ips, nil
}

func (d *doh) query(ctx context.Context, provider, host string, qtype int) ([]string, error) {
	q := url.Values{"name": {host}, "type": {fmt.Sprint(qtype)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, provider+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", req.URL.Host, resp.Status)
	}
	var body struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("%s: %w", req.URL.Host, err)
	}
	var ips []string
	for _, a := range body.Answer {
		if a.Type == qtype { // skips the CNAMEs on the way
			ips = append(ips, a.Data)
		}
	}
	return ips, nil
}
