// Package gamelift knows the AWS regions Dead by Daylight can be matched to
// and talks to their GameLift ping beacons, the servers the game measures to
// choose a region.
package gamelift

import (
	"cmp"
	"context"
	"iter"
	"maps"
	"slices"
	"sync"
)

// Region is an AWS region that runs GameLift.
type Region struct {
	Code string // "eu-west-1"
	Name string // "Europe (Ireland)"
}

// NewRegion returns the region called code. A code this version does not know
// is its own name.
func NewRegion(code string) Region {
	return Region{Code: code, Name: cmp.Or(names[code], code)}
}

// Beacon is the host of the region's ping beacon.
func (r Region) Beacon() string { return "gamelift-ping." + r.Code + ".api.aws" }

// Hostnames are the names a hosts file redirect of the region can use: the
// beacon, and the API host that versions before 2.0 redirected as well.
func (r Region) Hostnames() []string {
	return []string{r.Beacon(), "gamelift." + r.Code + ".amazonaws.com"}
}

// endpoint is a TCP host in the region, for estimates. Unlike the GameLift
// API, DynamoDB has a public name in every region.
func (r Region) endpoint() string { return "dynamodb." + r.Code + ".amazonaws.com" }

// core are the regions Dead by Daylight runs servers in. They are always
// listed, so a failed lookup never hides one, or leaves it out of a lock.
var core = []string{
	"ap-east-1", "ap-northeast-1", "ap-northeast-2", "ap-south-1",
	"ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1",
	"eu-west-1", "eu-west-2", "sa-east-1", "us-east-1", "us-east-2",
	"us-west-1", "us-west-2",
}

var names = map[string]string{
	"af-south-1":     "Africa (Cape Town)",
	"ap-east-1":      "Asia Pacific (Hong Kong)",
	"ap-east-2":      "Asia Pacific (Taipei)",
	"ap-northeast-1": "Asia Pacific (Tokyo)",
	"ap-northeast-2": "Asia Pacific (Seoul)",
	"ap-northeast-3": "Asia Pacific (Osaka)",
	"ap-south-1":     "Asia Pacific (Mumbai)",
	"ap-south-2":     "Asia Pacific (Hyderabad)",
	"ap-southeast-1": "Asia Pacific (Singapore)",
	"ap-southeast-2": "Asia Pacific (Sydney)",
	"ap-southeast-3": "Asia Pacific (Jakarta)",
	"ap-southeast-4": "Asia Pacific (Melbourne)",
	"ap-southeast-5": "Asia Pacific (Malaysia)",
	"ap-southeast-6": "Asia Pacific (New Zealand)",
	"ap-southeast-7": "Asia Pacific (Thailand)",
	"ca-central-1":   "Canada (Central)",
	"ca-west-1":      "Canada West (Calgary)",
	"eu-central-1":   "Europe (Frankfurt)",
	"eu-central-2":   "Europe (Zurich)",
	"eu-north-1":     "Europe (Stockholm)",
	"eu-south-1":     "Europe (Milan)",
	"eu-south-2":     "Europe (Spain)",
	"eu-west-1":      "Europe (Ireland)",
	"eu-west-2":      "Europe (London)",
	"eu-west-3":      "Europe (Paris)",
	"il-central-1":   "Israel (Tel Aviv)",
	"me-central-1":   "Middle East (UAE)",
	"me-south-1":     "Middle East (Bahrain)",
	"mx-central-1":   "Mexico (Central)",
	"sa-east-1":      "South America (Sao Paulo)",
	"us-east-1":      "US East (N. Virginia)",
	"us-east-2":      "US East (Ohio)",
	"us-west-1":      "US West (N. California)",
	"us-west-2":      "US West (Oregon)",
}

// withoutBeacon are the regions in names that had no beacon when this version
// was built.
var withoutBeacon = []string{"ap-east-2", "ap-southeast-4", "ap-southeast-6", "ca-west-1", "eu-central-2", "me-central-1"}

// Discover lists the regions that have a ping beacon, sorted by name: the core
// ones, and every other known or AWS-published one whose beacon has an
// address. AWS names a beacon only where GameLift runs, and a name needs no
// answer, so a lock that drops this app's own pings hides no region. If it
// finds none, as when offline, it lists those known to have had one.
func Discover(ctx context.Context, lookup func(ctx context.Context, host string) ([]string, error), published []string) []Region {
	candidates := map[string]bool{}
	for code := range names {
		candidates[code] = true
	}
	for _, code := range published {
		candidates[code] = true
	}
	found := map[string]bool{}
	for _, code := range core {
		found[code] = true
		delete(candidates, code)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	for code := range candidates {
		wg.Go(func() {
			ips, err := lookup(ctx, NewRegion(code).Beacon())
			if err != nil || len(ips) == 0 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			found[code] = true
		})
	}
	wg.Wait()
	if len(found) == len(core) {
		for code := range names {
			if !slices.Contains(withoutBeacon, code) {
				found[code] = true
			}
		}
	}
	return sortedRegions(maps.Keys(found))
}

// Known is every region this version has a name for, with or without GameLift.
func Known() []Region {
	return sortedRegions(maps.Keys(names))
}

func sortedRegions(codes iter.Seq[string]) []Region {
	var regions []Region
	for code := range codes {
		regions = append(regions, NewRegion(code))
	}
	slices.SortFunc(regions, func(a, b Region) int { return cmp.Compare(a.Name, b.Name) })
	return regions
}
