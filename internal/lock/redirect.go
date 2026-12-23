package lock

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/y0f/dbd-region-changer/internal/gamelift"
	"github.com/y0f/dbd-region-changer/internal/hosts"
)

// Without a firewall, the hosts file points every region's beacon at the
// chosen one's, so that all measure the same.

// redirect locks to the region called code. The caller holds change.
func (m *Manager) redirect(ctx context.Context, code string) error {
	chosen := gamelift.NewRegion(code)
	ips, err := m.resolver.Lookup(ctx, chosen.Beacon())
	if err != nil {
		return fmt.Errorf("could not look up the region's servers, so nothing was changed. Check your connection and try again: %w", err)
	}
	// The system's own answer is the redirect already there, which may be to
	// another region.
	current, err := m.hosts.Entries()
	if err != nil {
		m.log.Warn("hosts file unreadable", "err", err)
	}
	fresh := slices.DeleteFunc(slices.Clone(ips), func(ip string) bool {
		return slices.Contains(current, hosts.Entry{IP: ip, Name: chosen.Beacon()})
	})
	if len(fresh) == 0 {
		return errors.New("could not look up the region's servers, so nothing was changed. Check your connection, or use Unlock first")
	}
	// Locking to the same region again can draw only the IPv4 it has.
	if slices.ContainsFunc(fresh, isIPv4) || m.redirected().Region != code {
		ips = fresh
	}
	// Hosts entries replace both families, so one address is enough. IPv4
	// works everywhere.
	ip := ips[0]
	if i := slices.IndexFunc(ips, isIPv4); i >= 0 {
		ip = ips[i]
	}
	entries := []hosts.Entry{{IP: ip, Name: chosen.Beacon()}} // first: redirected reads it back
	for _, r := range m.regions {
		if r.Code != code {
			entries = append(entries, hosts.Entry{IP: ip, Name: r.Beacon()})
		}
	}
	if err := m.hosts.Edit(m.hostnames(), entries); err != nil {
		return fmt.Errorf("the region lock was not changed: %w", err)
	}
	m.update(State{Region: code})
	m.log.Info("locked with the hosts file", "region", code)
	return nil
}

// redirected returns the state the hosts file is in.
func (m *Manager) redirected() State {
	entries, err := m.hosts.Entries()
	if err != nil {
		m.log.Warn("hosts file unreadable", "err", err)
		return State{}
	}
	for _, e := range entries {
		for _, r := range m.allRegions() {
			if e.Name == r.Beacon() {
				return State{Region: r.Code}
			}
		}
	}
	return State{}
}

// clearRedirect removes any redirect, which is left when a firewall was
// installed since, or by other tools. Without one it changes nothing, as that
// could ask for a password.
func (m *Manager) clearRedirect() error {
	entries, err := m.hosts.Entries()
	if err != nil {
		m.log.Warn("hosts file unreadable", "err", err)
		return nil
	}
	names := m.hostnames()
	if !slices.ContainsFunc(entries, func(e hosts.Entry) bool { return slices.Contains(names, e.Name) }) {
		return nil
	}
	return m.hosts.Edit(names, nil)
}

// hostnames lists the names a redirect can use.
func (m *Manager) hostnames() []string {
	var names []string
	for _, r := range m.allRegions() {
		names = append(names, r.Hostnames()...)
	}
	return names
}

// allRegions includes known ones that are not listed, as they may once have
// been.
func (m *Manager) allRegions() []gamelift.Region {
	return append(gamelift.Known(), m.regions...)
}

func isIPv4(s string) bool {
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.Is4()
}

type systemHosts struct{}

func (systemHosts) Entries() ([]hosts.Entry, error) { return hosts.System().Entries() }
func (systemHosts) Edit(remove []string, add []hosts.Entry) error {
	return hosts.EditSystem(remove, add)
}
