package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	RepoURL   = "https://github.com/y0f/dbd-region-changer"
	LatestURL = RepoURL + "/releases/latest"
)

var latestAPI = "https://api.github.com/repos/y0f/dbd-region-changer/releases/latest"

// Latest asks GitHub for the version of the latest release.
func Latest(ctx context.Context) (Version, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestAPI, nil)
	if err != nil {
		return Version{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Version{}, fmt.Errorf("cannot reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.Header.Get("X-RateLimit-Remaining") == "0":
		return Version{}, errors.New("GitHub's rate limit is reached, try again later")
	default:
		return Version{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return Version{}, fmt.Errorf("unreadable answer from GitHub: %w", err)
	}
	return Parse(body.TagName)
}
