// Package lock keeps Dead by Daylight on one region, by blocking the ping
// beacons of every other: matchmaking only considers regions the game could
// measure.
package lock

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/y0f/dbd-region-changer/internal/firewall"
	"github.com/y0f/dbd-region-changer/internal/gamelift"
	"github.com/y0f/dbd-region-changer/internal/hosts"
)

// ErrNoGame means the game was not found, and the firewall's rules need it.
var ErrNoGame = errors.New("Dead by Daylight was not found: pick it with the ... menu > Set DBD path")

// Resolver finds a beacon's addresses.
type Resolver interface {
	// Pool returns every address; Lookup returns some, at less cost.
	Pool(ctx context.Context, host string) ([]string, error)
	Lookup(ctx context.Context, host string) ([]string, error)
}

// Firewall blocks addresses. See package firewall.
type Firewall interface {
	Supported() bool
	NeedsProgram() bool
	Silent() bool
	Apply(programs, ips []string) error
	Add(programs, ips []string) error
	Clear() error
}

// Hosts edits the hosts file, the way to lock without a firewall.
type Hosts interface {
	Entries() ([]hosts.Entry, error)
	Edit(remove []string, add []hosts.Entry) error
}

// State is the lock in effect. The zero State is no lock.
type State struct {
	Region  string // the code of the region left open
	Unknown bool   // a change failed half way, so rules may be left
}

// Active reports whether there is a lock, or may be.
func (s State) Active() bool { return s.Unknown || s.Region != "" }

// Manager makes and removes the lock. Its methods can be used concurrently.
type Manager struct {
	regions  []gamelift.Region
	resolver Resolver
	games    func() []string
	log      *slog.Logger
	fw       Firewall
	hosts    Hosts
	file     string // remembers the state; "" if there is nowhere to

	change sync.Mutex // held for the whole of a change

	mu       sync.Mutex // guards the rest
	state    State
	blocked  map[string]map[string]bool // addresses by program, as far as known
	revision int                        // counts changes
}

// New returns a Manager for regions, with the lock of an earlier run: rules
// outlive the app. games finds the copies of the game.
func New(regions []gamelift.Region, resolver Resolver, games func() []string, log *slog.Logger) *Manager {
	m := &Manager{
		regions:  regions,
		resolver: resolver,
		games:    games,
		log:      log,
		fw:       systemFirewall{},
		hosts:    systemHosts{},
		file:     stateFile(),
	}
	m.setState(m.found())
	return m
}

// found returns the lock an earlier run left.
func (m *Manager) found() State {
	if !m.fw.Supported() {
		return m.redirected()
	}
	s := m.load()
	if !s.Active() && m.redirected().Active() {
		// From before there was a firewall, or by another tool.
		return State{Unknown: true}
	}
	return s
}

// State returns the lock in effect.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Set locks the game to the region called code. If it fails before the old
// lock was touched, that stays.
func (m *Manager) Set(ctx context.Context, code string) error {
	m.change.Lock()
	defer m.change.Unlock()
	if !m.fw.Supported() {
		return m.redirect(ctx, code)
	}
	if m.fw.NeedsProgram() && len(m.games()) == 0 {
		return ErrNoGame
	}
	// First, as the lookups would follow it.
	if err := m.clearRedirect(); err != nil {
		return fmt.Errorf("the redirect in the hosts file could not be removed, so nothing was changed: %w", err)
	}
	ips, err := m.blockList(ctx, code, m.resolver.Pool)
	if err != nil {
		// Without these addresses the regions would stay open in spite of
		// the lock.
		return fmt.Errorf("could not look up every region's servers, so the lock was not changed. Check your connection and try again: %w", err)
	}
	return m.apply(code, ips)
}

// apply replaces the firewall's block. The caller holds change.
func (m *Manager) apply(code string, ips []string) error {
	programs := m.games()
	err := m.fw.Apply(programs, ips)
	switch {
	case err == nil:
		m.update(State{Region: code})
		m.markBlocked(programs, ips)
		m.log.Info("locked", "region", code, "addresses", len(ips))
		return nil
	case errors.Is(err, firewall.ErrNotRun):
		return err // the old block is still there
	case errors.Is(err, firewall.ErrStateUnknown):
		return m.unknown(err)
	case m.fw.Silent():
		// Some of the old or the new block can be left. Better none.
		if clearErr := m.fw.Clear(); clearErr != nil {
			return m.unknown(errors.Join(err, clearErr))
		}
	}
	// Where changes ask for a password, the failed one cleaned up itself.
	m.update(State{})
	return fmt.Errorf("the region lock could not be changed and was removed: %w", err)
}

// unknown records that rules may be left after err.
func (m *Manager) unknown(err error) error {
	m.update(State{Unknown: true})
	return fmt.Errorf("some of the region lock may be left, use Unlock to clean up: %w", err)
}

// Clear removes the lock.
func (m *Manager) Clear() error {
	m.change.Lock()
	defer m.change.Unlock()
	if m.fw.Supported() {
		if err := m.fw.Clear(); errors.Is(err, firewall.ErrNotRun) {
			return err
		} else if err != nil {
			return m.unknown(err)
		}
	}
	if err := m.clearRedirect(); errors.Is(err, hosts.ErrNotRun) && !m.fw.Supported() {
		return err // the redirect is the lock, and is still there
	} else if err != nil {
		return m.unknown(err)
	}
	m.update(State{})
	m.log.Info("unlocked")
	return nil
}

// Restore brings the lock of an earlier run up to date, if it can do so
// without asking the user.
func (m *Manager) Restore(ctx context.Context) error {
	m.change.Lock()
	defer m.change.Unlock()
	if !m.fw.Supported() || !m.fw.Silent() {
		return nil
	}
	saved := m.load()
	switch {
	case saved.Unknown:
		if err := m.fw.Clear(); err != nil {
			return m.unknown(err)
		}
		m.update(State{})
		return nil
	case saved.Region == "":
		return nil
	case m.fw.NeedsProgram() && len(m.games()) == 0:
		// Maybe it is being updated, or its drive is not connected.
		return fmt.Errorf("the region lock of last time may no longer work: %w", ErrNoGame)
	}
	m.log.Info("found the lock of an earlier run", "region", saved.Region)
	ips, err := m.blockList(ctx, saved.Region, m.resolver.Pool)
	if err != nil {
		// Offline. Refresh blocks the beacons' new addresses later.
		m.log.Warn("keeping the old rules", "err", err)
		return nil
	}
	return m.apply(saved.Region, ips)
}

// Refresh extends the lock to addresses that beacons were given since, and to
// copies of the game installed since, if it can do so without asking the
// user. It only adds rules, so the lock is never lifted meanwhile.
func (m *Manager) Refresh(ctx context.Context) {
	m.mu.Lock()
	state, revision := m.state, m.revision
	m.mu.Unlock()
	if state.Region == "" || !m.fw.Supported() || !m.fw.Silent() {
		return
	}
	// Regions that cannot be looked up keep the rules they have.
	ips, err := m.blockList(ctx, state.Region, m.resolver.Lookup)
	if err != nil {
		m.log.Warn("incomplete refresh", "err", err)
	}

	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	changed := m.revision != revision
	m.mu.Unlock()
	if changed || ctx.Err() != nil {
		return // ips may not fit the lock
	}
	for _, program := range m.games() {
		missing := m.unblocked(program, ips)
		if len(missing) == 0 {
			continue
		}
		if err := m.fw.Add([]string{program}, missing); err != nil {
			m.log.Error("refresh failed", "program", program, "err", err)
			continue
		}
		m.markBlocked([]string{program}, missing)
		m.log.Info("blocked new addresses", "program", program, "count", len(missing))
	}
}

// unblocked returns the addresses, out of ips and those blocked for any
// program, that are not blocked for program.
func (m *Manager) unblocked(program string, ips []string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	missing := map[string]bool{}
	for _, ip := range ips {
		missing[ip] = true
	}
	for _, blocked := range m.blocked {
		maps.Copy(missing, blocked)
	}
	for ip := range m.blocked[program] {
		delete(missing, ip)
	}
	return slices.Sorted(maps.Keys(missing))
}

func (m *Manager) markBlocked(programs, ips []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, program := range programs {
		if m.blocked[program] == nil {
			m.blocked[program] = map[string]bool{}
		}
		for _, ip := range ips {
			m.blocked[program][ip] = true
		}
	}
}

// blockList returns the beacon addresses of every region but code, sorted.
// The error names the regions it found none for; the rest are still returned,
// unless it is code itself that is missing.
func (m *Manager) blockList(ctx context.Context, code string, lookup func(context.Context, string) ([]string, error)) ([]string, error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	found := map[string][]string{}
	for _, r := range m.regions {
		wg.Go(func() {
			ips, err := lookup(ctx, r.Beacon())
			if err != nil {
				m.log.Warn("no beacon address", "region", r.Code, "err", err)
			}
			mu.Lock()
			defer mu.Unlock()
			found[r.Code] = ips
		})
	}
	wg.Wait()
	open := found[code]
	if len(open) == 0 {
		return nil, fmt.Errorf("%s is not available", code)
	}
	block := map[string]bool{}
	var failed []string
	for _, r := range m.regions {
		if r.Code == code {
			continue
		}
		// Something can redirect regions to one address. Blocking the chosen
		// one's own would lock the player out.
		own := slices.DeleteFunc(slices.Clone(found[r.Code]), func(ip string) bool { return slices.Contains(open, ip) })
		if len(own) == 0 {
			failed = append(failed, r.Code)
		}
		for _, ip := range own {
			block[ip] = true
		}
	}
	var err error
	if len(failed) > 0 {
		slices.Sort(failed)
		err = fmt.Errorf("no address found for %s", strings.Join(failed, ", "))
	}
	return slices.Sorted(maps.Keys(block)), err
}

// update records a change of the lock, and remembers it for the next run.
func (m *Manager) update(s State) {
	m.setState(s)
	if !m.fw.Supported() {
		return // the hosts file itself remembers
	}
	if err := m.save(s); err != nil {
		m.log.Warn("the lock will not be remembered", "err", err)
	}
}

func (m *Manager) setState(s State) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = s
	m.blocked = map[string]map[string]bool{}
	m.revision++
}

// systemFirewall is package firewall.
type systemFirewall struct{}

func (systemFirewall) Supported() bool                    { return firewall.Supported() }
func (systemFirewall) NeedsProgram() bool                 { return firewall.NeedsProgram() }
func (systemFirewall) Silent() bool                       { return firewall.Silent() }
func (systemFirewall) Apply(programs, ips []string) error { return firewall.Apply(programs, ips) }
func (systemFirewall) Add(programs, ips []string) error   { return firewall.Add(programs, ips) }
func (systemFirewall) Clear() error                       { return firewall.Clear() }
