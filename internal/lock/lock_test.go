package lock

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/y0f/dbd-region-changer/internal/firewall"
	"github.com/y0f/dbd-region-changer/internal/gamelift"
	"github.com/y0f/dbd-region-changer/internal/hosts"
)

type fakeFirewall struct {
	unsupported, prompts       bool
	applyErr, addErr, clearErr error
	blocked                    []string // what is blocked now
	programs                   []string
	applies, adds, clears      int
}

func (f *fakeFirewall) Supported() bool    { return !f.unsupported }
func (f *fakeFirewall) NeedsProgram() bool { return !f.prompts }
func (f *fakeFirewall) Silent() bool       { return !f.prompts }
func (f *fakeFirewall) Apply(programs, ips []string) error {
	f.applies++
	if f.applyErr == nil {
		f.blocked, f.programs = ips, programs
	}
	return f.applyErr
}
func (f *fakeFirewall) Add(_, ips []string) error {
	f.adds++
	if f.addErr == nil {
		f.blocked = append(f.blocked, ips...)
	}
	return f.addErr
}
func (f *fakeFirewall) Clear() error {
	f.clears++
	if f.clearErr == nil {
		f.blocked = nil
	}
	return f.clearErr
}

type fakeHosts struct {
	file  hosts.File
	err   error
	edits int
}

func (f *fakeHosts) Entries() ([]hosts.Entry, error) { return f.file.Entries() }
func (f *fakeHosts) Edit(remove []string, add []hosts.Entry) error {
	f.edits++
	if f.err != nil {
		return f.err
	}
	return f.file.Edit(remove, add)
}

// fakeResolver maps region codes to their beacon's addresses. during, if set,
// runs within every lookup.
type fakeResolver struct {
	ips    map[string][]string
	during func()
}

func (r *fakeResolver) Pool(_ context.Context, host string) ([]string, error) {
	if r.during != nil {
		r.during()
	}
	code := strings.TrimSuffix(strings.TrimPrefix(host, "gamelift-ping."), ".api.aws")
	if ips := r.ips[code]; len(ips) > 0 {
		return ips, nil
	}
	return nil, errors.New("no such host")
}
func (r *fakeResolver) Lookup(ctx context.Context, host string) ([]string, error) {
	return r.Pool(ctx, host)
}

type fixture struct {
	*Manager
	fw    *fakeFirewall
	hosts *fakeHosts
	dns   *fakeResolver
	ctx   context.Context
}

// Three regions: Ireland, Seoul and Virginia.
const ireland, seoul, virginia = "eu-west-1", "ap-northeast-2", "us-east-1"

func setup(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{
		fw:    &fakeFirewall{},
		hosts: &fakeHosts{file: hosts.File{Path: filepath.Join(dir, "hosts")}},
		dns: &fakeResolver{ips: map[string][]string{
			ireland:  {"192.0.2.1", "2001:db8::1"},
			seoul:    {"192.0.2.2", "2001:db8::2"},
			virginia: {"192.0.2.3"},
		}},
		ctx: t.Context(),
	}
	f.writeHosts(t, "127.0.0.1 localhost\n")
	f.Manager = &Manager{
		regions:  []gamelift.Region{gamelift.NewRegion(seoul), gamelift.NewRegion(ireland), gamelift.NewRegion(virginia)},
		resolver: f.dns,
		games:    func() []string { return []string{"game.exe"} },
		log:      slog.New(slog.DiscardHandler),
		fw:       f.fw,
		hosts:    f.hosts,
		file:     filepath.Join(dir, "state", "region"),
	}
	return f
}

func (f *fixture) writeHosts(t *testing.T, content string) {
	t.Helper()
	if err := os.WriteFile(f.hosts.file.Path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) hostsText(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(f.hosts.file.Path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// locked locks to Ireland, then forgets the calls made.
func (f *fixture) locked(t *testing.T) *fixture {
	t.Helper()
	if err := f.Set(f.ctx, ireland); err != nil {
		t.Fatal(err)
	}
	f.fw.applies, f.fw.adds, f.fw.clears, f.hosts.edits = 0, 0, 0, 0
	return f
}

// restarted is the same system after the app was closed and opened.
func (f *fixture) restarted() *fixture {
	m := f.Manager
	f.Manager = &Manager{regions: m.regions, resolver: m.resolver, games: m.games, log: m.log, fw: m.fw, hosts: m.hosts, file: m.file}
	f.setState(f.found())
	return f
}

// check compares the state, and what a restart would find.
func (f *fixture) check(t *testing.T, want State) {
	t.Helper()
	if got := f.State(); got != want {
		t.Errorf("state = %+v, want %+v", got, want)
	}
	if got := f.load(); got != want {
		t.Errorf("saved state = %+v, want %+v", got, want)
	}
}

func TestSetBlocksEveryOtherRegion(t *testing.T) {
	f := setup(t)
	if err := f.Set(f.ctx, seoul); err != nil {
		t.Fatal(err)
	}
	f.check(t, State{Region: seoul})
	if want := []string{"192.0.2.1", "192.0.2.3", "2001:db8::1"}; !slices.Equal(f.fw.blocked, want) {
		t.Errorf("blocked %v, want %v", f.fw.blocked, want)
	}
	if !slices.Equal(f.fw.programs, []string{"game.exe"}) {
		t.Errorf("programs = %v", f.fw.programs)
	}
	if f.hosts.edits != 0 {
		t.Error("edited the hosts file for nothing")
	}
}

// Other tools' hosts redirects make the system answer every region with one
// address. The chosen region's must stay open.
func TestSetNeverBlocksChosenRegion(t *testing.T) {
	f := setup(t)
	for code := range f.dns.ips {
		f.dns.ips[code] = append(f.dns.ips[code], "192.0.2.2")
	}
	if err := f.Set(f.ctx, seoul); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(f.fw.blocked, "192.0.2.2") {
		t.Errorf("blocked the chosen region: %v", f.fw.blocked)
	}
}

// What fails before the firewall is touched leaves the lock as it was.
func TestSetFailsWithoutChange(t *testing.T) {
	redirect := "192.0.2.9 gamelift-ping.us-east-1.api.aws\n"
	for name, c := range map[string]struct {
		break_ func(f *fixture)
		want   string
	}{
		"no game":          {func(f *fixture) { f.games = func() []string { return nil } }, "Set DBD path"},
		"a region missing": {func(f *fixture) { delete(f.dns.ips, virginia) }, virginia},
		"chosen missing":   {func(f *fixture) { delete(f.dns.ips, seoul) }, seoul},
		"offline":          {func(f *fixture) { clear(f.dns.ips) }, "connection"},
		"hosts read-only":  {func(f *fixture) { f.writeHosts(t, redirect); f.hosts.err = errors.New("denied") }, "denied"},
		"not run":          {func(f *fixture) { f.fw.applyErr = fmt.Errorf("%w: firewall off", firewall.ErrNotRun) }, "firewall off"},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t).locked(t)
			before := slices.Clone(f.fw.blocked)
			c.break_(f)
			if err := f.Set(f.ctx, seoul); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q in it", err, c.want)
			}
			f.check(t, State{Region: ireland})
			if !slices.Equal(f.fw.blocked, before) || f.fw.clears != 0 {
				t.Error("the firewall was changed")
			}
		})
	}
}

func TestSetFailsHalfWay(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		fw     fakeFirewall
		want   State
		clears int
	}{
		"silent":               {fakeFirewall{applyErr: boom}, State{}, 1},
		"silent, cannot clear": {fakeFirewall{applyErr: boom, clearErr: boom}, State{Unknown: true}, 1},
		"cleans up itself":     {fakeFirewall{prompts: true, applyErr: boom}, State{}, 0},
		"cleanup failed":       {fakeFirewall{prompts: true, applyErr: firewall.ErrStateUnknown}, State{Unknown: true}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t).locked(t)
			*f.fw = c.fw
			if err := f.Set(f.ctx, seoul); err == nil {
				t.Error("no error")
			}
			f.check(t, c.want)
			if f.fw.clears != c.clears {
				t.Errorf("cleared %d times, want %d", f.fw.clears, c.clears)
			}
		})
	}
}

func TestClear(t *testing.T) {
	f := setup(t).locked(t)
	f.writeHosts(t, "127.0.0.1 localhost\n192.0.2.9 gamelift.us-east-1.amazonaws.com\n")
	if err := f.Clear(); err != nil {
		t.Fatal(err)
	}
	f.check(t, State{})
	if len(f.fw.blocked) != 0 {
		t.Errorf("still blocked: %v", f.fw.blocked)
	}
	if got := f.hostsText(t); got != "127.0.0.1 localhost\n" {
		t.Errorf("hosts file = %q", got)
	}
}

func TestClearFails(t *testing.T) {
	for name, c := range map[string]struct {
		fwErr, hostsErr error
		want            State
	}{
		"prompt dismissed": {firewall.ErrNotAuthorized, nil, State{Region: ireland}},
		"firewall":         {errors.New("denied"), nil, State{Unknown: true}},
		"hosts":            {nil, errors.New("denied"), State{Unknown: true}},
	} {
		f := setup(t).locked(t)
		f.writeHosts(t, "192.0.2.9 gamelift.us-east-1.amazonaws.com\n")
		f.fw.clearErr, f.hosts.err = c.fwErr, c.hostsErr
		if err := f.Clear(); err == nil {
			t.Errorf("%s: no error", name)
		}
		f.check(t, c.want)
		f.fw.clearErr, f.hosts.err = nil, nil
		if err := f.Clear(); err != nil {
			t.Errorf("%s: again: %v", name, err)
		}
		f.check(t, State{})
	}
}

func TestRestore(t *testing.T) {
	for name, c := range map[string]struct {
		before func(f *fixture)
		want   State
		// The calls it makes.
		applies, clears int
	}{
		"rebuilds":         {func(*fixture) {}, State{Region: ireland}, 1, 0},
		"offline":          {func(f *fixture) { clear(f.dns.ips) }, State{Region: ireland}, 0, 0},
		"firewall off":     {func(f *fixture) { f.fw.applyErr = firewall.ErrNotRun }, State{Region: ireland}, 1, 0},
		"would prompt":     {func(f *fixture) { f.fw.prompts = true }, State{Region: ireland}, 0, 0},
		"region is gone":   {func(f *fixture) { f.regions = f.regions[:1] }, State{Region: ireland}, 0, 0},
		"game is gone":     {func(f *fixture) { f.games = func() []string { return nil } }, State{Region: ireland}, 0, 0},
		"cannot clear":     {func(f *fixture) { f.update(State{Unknown: true}); f.fw.clearErr = errors.New("denied") }, State{Unknown: true}, 0, 1},
		"unknown, silent":  {func(f *fixture) { f.update(State{Unknown: true}) }, State{}, 0, 1},
		"unknown, prompts": {func(f *fixture) { f.update(State{Unknown: true}); f.fw.prompts = true }, State{Unknown: true}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t).locked(t)
			c.before(f)
			f.restarted()
			_ = f.Restore(f.ctx)
			f.check(t, c.want)
			if f.fw.applies != c.applies || f.fw.clears != c.clears {
				t.Errorf("%d applies, %d clears", f.fw.applies, f.fw.clears)
			}
		})
	}
	f := setup(t)
	if err := f.Restore(f.ctx); err != nil || f.fw.applies+f.fw.clears != 0 {
		t.Errorf("without a lock: %v, %+v", err, f.fw)
	}
}

func TestRefreshAddsNewAddresses(t *testing.T) {
	f := setup(t).locked(t)
	f.Refresh(f.ctx)
	if f.fw.adds != 0 {
		t.Fatal("added known addresses")
	}
	f.dns.ips[seoul] = []string{"192.0.2.22"}
	delete(f.dns.ips, virginia) // must not get in the way
	f.Refresh(f.ctx)
	f.Refresh(f.ctx)
	if f.fw.adds != 1 || !slices.Contains(f.fw.blocked, "192.0.2.22") || !slices.Contains(f.fw.blocked, "192.0.2.3") {
		t.Errorf("%d adds, blocked %v", f.fw.adds, f.fw.blocked)
	}
	f.dns.ips[virginia] = []string{"192.0.2.33"}
	f.fw.addErr = errors.New("busy")
	f.Refresh(f.ctx)
	f.fw.addErr = nil
	f.Refresh(f.ctx)
	if !slices.Contains(f.fw.blocked, "192.0.2.33") {
		t.Error("a failed refresh was not repeated")
	}
}

func TestRefreshDoesNothing(t *testing.T) {
	for name, change := range map[string]func(f *fixture){
		"unlocked":        func(f *fixture) { _ = f.Clear() },
		"unknown":         func(f *fixture) { f.update(State{Unknown: true}) },
		"would prompt":    func(f *fixture) { f.fw.prompts = true },
		"chosen missing":  func(f *fixture) { delete(f.dns.ips, ireland) },
		"app is closing":  func(f *fixture) { ctx, cancel := context.WithCancel(f.ctx); cancel(); f.ctx = ctx },
		"cleared during":  func(f *fixture) { f.dns.during = once(func() { _ = f.Clear() }) },
		"switched during": func(f *fixture) { f.dns.during = once(func() { _ = f.Set(f.ctx, seoul) }) },
		"set again during": func(f *fixture) {
			f.dns.during = once(func() { _ = f.Set(f.ctx, ireland) })
		},
	} {
		f := setup(t).locked(t)
		f.dns.ips[seoul] = []string{"192.0.2.22"}
		change(f)
		f.Refresh(f.ctx)
		if f.fw.adds != 0 {
			t.Errorf("%s: added rules", name)
		}
	}
}

// once runs f on the first call only, so that it can call itself.
func once(f func()) func() {
	var calls = make(chan struct{}, 1)
	calls <- struct{}{}
	return func() {
		select {
		case <-calls:
			f()
		default:
		}
	}
}

func TestHostsFileWithoutFirewall(t *testing.T) {
	f := setup(t)
	f.fw.unsupported = true
	f.writeHosts(t, "127.0.0.1 localhost\n9.9.9.9 gamelift.eu-west-1.amazonaws.com\n")
	// Hong Kong's API host does not exist: versions before 2.0 needed it.
	f.dns.ips["ap-east-1"] = []string{"192.0.2.5"}
	f.regions = append(f.regions, gamelift.NewRegion("ap-east-1"))
	if err := f.Set(f.ctx, "ap-east-1"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(f.ctx, seoul); err != nil { // replaces the redirect
		t.Fatal(err)
	}
	want := "127.0.0.1 localhost\n"
	for _, code := range []string{seoul, ireland, virginia, "ap-east-1"} {
		want += "192.0.2.2 gamelift-ping." + code + ".api.aws\n"
	}
	if got := f.hostsText(t); got != want {
		t.Errorf("hosts file = %q, want %q", got, want)
	}
	if got := f.State(); got != (State{Region: seoul}) {
		t.Errorf("state = %+v", got)
	}
	f.restarted()
	if err := f.Restore(f.ctx); err != nil || f.State() != (State{Region: seoul}) {
		t.Errorf("restored %+v, %v", f.State(), err)
	}
	f.Refresh(f.ctx)
	if err := f.Clear(); err != nil || f.State().Active() {
		t.Errorf("cleared: %+v, %v", f.State(), err)
	}
	if got := f.hostsText(t); got != "127.0.0.1 localhost\n" {
		t.Errorf("hosts file = %q", got)
	}
	if f.fw.applies+f.fw.adds+f.fw.clears != 0 {
		t.Error("used the firewall")
	}
}

func TestHostsFileWithoutFirewallFails(t *testing.T) {
	f := setup(t)
	f.fw.unsupported = true
	f.hosts.err = errors.New("denied")
	if err := f.Set(f.ctx, seoul); err == nil || f.State().Active() {
		t.Errorf("read-only: %+v, %v", f.State(), err)
	}
	clear(f.dns.ips)
	if err := f.Set(f.ctx, seoul); err == nil || !strings.Contains(err.Error(), "look up") {
		t.Errorf("offline: %v", err)
	}
}

// Set, Clear and Refresh run on different goroutines; run with -race.
func TestConcurrentChanges(t *testing.T) {
	f := setup(t)
	done := make(chan struct{})
	for code := range maps.Keys(maps.Clone(f.dns.ips)) {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 20 {
				_ = f.Set(f.ctx, code)
				f.Refresh(f.ctx)
				f.State()
				_ = f.Clear()
			}
		}()
	}
	for range 3 {
		<-done
	}
	f.check(t, State{})
}

func TestBootTime(t *testing.T) {
	if got, ok := bootTime("cpu 1 2\nbtime 1700000000\nprocesses 9\n"); !ok || got.Unix() != 1700000000 {
		t.Errorf("got %v, %v", got, ok)
	}
	for _, bad := range []string{"", "cpu 1\n", "btime x\n"} {
		if _, ok := bootTime(bad); ok {
			t.Errorf("parsed %q", bad)
		}
	}
}

// On Linux the system's resolver reads the hosts file, so an old redirect is
// among the new region's addresses.
func TestRedirectIgnoresOldRedirect(t *testing.T) {
	f := setup(t)
	f.fw.unsupported = true
	if err := f.Set(f.ctx, ireland); err != nil {
		t.Fatal(err)
	}
	f.dns.ips[seoul] = []string{"192.0.2.1", "192.0.2.2"}
	if err := f.Set(f.ctx, seoul); err != nil {
		t.Fatal(err)
	}
	if got := f.hostsText(t); !strings.Contains(got, "192.0.2.2 ") || strings.Contains(got, "192.0.2.1 ") {
		t.Errorf("hosts file = %q", got)
	}
	f.dns.ips[ireland] = []string{"192.0.2.2"} // and it answers nothing else
	if err := f.Set(f.ctx, ireland); err == nil || f.State().Region != seoul {
		t.Errorf("locked to another region's address: %+v", f.State())
	}
}

// A redirect is gone before the addresses to block are looked up.
func TestSetRemovesRedirectFirst(t *testing.T) {
	f := setup(t)
	f.writeHosts(t, "192.0.2.9 gamelift-ping.eu-west-1.api.aws\n")
	f.dns.during = func() {
		if got := f.hostsText(t); got != "" {
			t.Errorf("looked up with the hosts file at %q", got)
		}
	}
	if err := f.Set(f.ctx, seoul); err != nil {
		t.Fatal(err)
	}
}

// A lock that leaves another region open is none.
func TestSetRefusesSharedAddress(t *testing.T) {
	f := setup(t)
	f.dns.ips[virginia] = f.dns.ips[seoul]
	if err := f.Set(f.ctx, seoul); err == nil || f.fw.applies != 0 {
		t.Errorf("err = %v, %d applies", err, f.fw.applies)
	}
}

func TestClearRedirectDismissed(t *testing.T) {
	f := setup(t)
	f.fw.unsupported = true
	if err := f.Set(f.ctx, ireland); err != nil {
		t.Fatal(err)
	}
	f.hosts.err = hosts.ErrNotRun
	if err := f.Clear(); err == nil || f.State() != (State{Region: ireland}) {
		t.Errorf("state = %+v, %v", f.State(), err)
	}
}

func TestRestoreFindsRedirect(t *testing.T) {
	f := setup(t)
	f.writeHosts(t, "192.0.2.9 gamelift-ping.eu-west-1.api.aws\n")
	f.restarted()
	if err := f.Restore(f.ctx); err != nil || f.State() != (State{Unknown: true}) {
		t.Errorf("state = %+v, %v", f.State(), err)
	}
	if f.hosts.edits != 0 || f.load().Active() {
		t.Error("changed something, unasked")
	}
}

func TestRefreshAddsNewGame(t *testing.T) {
	f := setup(t).locked(t)
	f.games = func() []string { return []string{"game.exe", "epic.exe"} }
	f.fw.blocked = nil
	delete(f.dns.ips, virginia) // blocked before, so not forgotten
	f.Refresh(f.ctx)
	f.Refresh(f.ctx)
	if want := []string{"192.0.2.2", "192.0.2.3", "2001:db8::2"}; f.fw.adds != 1 || !slices.Equal(f.fw.blocked, want) {
		t.Errorf("%d adds, blocked %v, want %v", f.fw.adds, f.fw.blocked, want)
	}
}

// Locking to the same region again can draw only the address it has, which is
// no reason for IPv6. A new address is still followed.
func TestRedirectAgainKeepsIPv4(t *testing.T) {
	f := setup(t)
	f.fw.unsupported = true
	for _, c := range []struct {
		ips  []string
		want string
	}{
		{[]string{"192.0.2.1", "2001:db8::1"}, "192.0.2.1 "},
		{[]string{"192.0.2.1", "2001:db8::1"}, "192.0.2.1 "},
		{[]string{"192.0.2.1", "192.0.2.11", "2001:db8::1"}, "192.0.2.11 "},
	} {
		f.dns.ips[ireland] = c.ips
		if err := f.Set(f.ctx, ireland); err != nil {
			t.Fatal(err)
		}
		if got := f.hostsText(t); strings.Count(got, c.want) != 3 {
			t.Errorf("%v: hosts file = %q, want %q for every region", c.ips, got, c.want)
		}
	}
	f.dns.ips[ireland] = []string{"192.0.2.11"} // offline: only the redirect answers
	if err := f.Set(f.ctx, ireland); err == nil {
		t.Error("offline: no error")
	}
}
