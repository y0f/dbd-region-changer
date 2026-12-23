package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/y0f/dbd-region-changer/internal/applog"
	"github.com/y0f/dbd-region-changer/internal/game"
	"github.com/y0f/dbd-region-changer/internal/gamelift"
	"github.com/y0f/dbd-region-changer/internal/lock"
	"github.com/y0f/dbd-region-changer/internal/release"
)

var ireland, seoul = gamelift.NewRegion("eu-west-1"), gamelift.NewRegion("ap-northeast-2")

// fakeLock does what it is told at once, or fails with err.
type fakeLock struct {
	state lock.State
	err   error
	sets  int
}

func (f *fakeLock) State() lock.State { return f.state }
func (f *fakeLock) Set(_ context.Context, code string) error {
	f.sets++
	if f.err == nil {
		f.state = lock.State{Region: code}
	}
	return f.err
}
func (f *fakeLock) Clear() error {
	if f.err == nil {
		f.state = lock.State{}
	}
	return f.err
}
func (f *fakeLock) Restore(context.Context) error { return f.err }
func (f *fakeLock) Refresh(context.Context)       {}

func testLog(t *testing.T) *applog.Log {
	t.Helper()
	log, err := applog.Open(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	return log
}

// testApp is an app that just started, with Seoul and Ireland.
func testApp(t *testing.T, l *fakeLock) *App {
	t.Helper()
	a := &App{fyne: test.NewTempApp(t), log: testLog(t), ctx: t.Context(), quit: func() {}, spawn: func(f func()) { f() }}
	a.win = test.NewTempWindow(t, nil)
	a.build()
	regions := []gamelift.Region{seoul, ireland}
	a.load(regions, l, gamelift.NewMonitor(regions, gamelift.NewResolver()))
	return a
}

// dialogText is the text of the dialog on top, if any.
func dialogText(a *App) string {
	top := a.win.Canvas().Overlays().Top()
	if top == nil {
		return ""
	}
	var texts []string
	for _, o := range test.LaidOutObjects(top) {
		switch o := o.(type) {
		case *widget.Label:
			texts = append(texts, o.Text)
		case *widget.RichText:
			texts = append(texts, o.String())
		}
	}
	return strings.Join(texts, "\n")
}

func (a *App) wantState(t *testing.T, want string) {
	t.Helper()
	if got := a.view.state.Text; got != want {
		t.Errorf("state = %q, want %q", got, want)
	}
}

func (a *App) wantButtons(t *testing.T, lock, unlock bool) {
	t.Helper()
	if got := !a.view.lock.Disabled(); got != lock {
		t.Errorf("lock button enabled = %v", got)
	}
	if got := !a.view.unlock.Disabled(); got != unlock {
		t.Errorf("unlock button enabled = %v", got)
	}
}

func TestLockAndUnlock(t *testing.T) {
	l := &fakeLock{}
	a := testApp(t, l)
	a.wantState(t, "Automatic")
	a.wantButtons(t, false, true) // nothing picked

	a.view.pick(ireland.Code)
	a.wantButtons(t, true, true)
	test.Tap(a.view.lock)
	if l.state.Region != ireland.Code {
		t.Errorf("lock = %+v", l.state)
	}
	a.wantState(t, "Europe (Ireland)")
	a.wantButtons(t, true, true)

	test.Tap(a.view.unlock)
	if l.state.Active() {
		t.Errorf("lock = %+v", l.state)
	}
	a.wantState(t, "Automatic")
	a.wantButtons(t, true, true)
}

func TestOneChangeAtATime(t *testing.T) {
	l := &fakeLock{state: lock.State{Region: seoul.Code}}
	a := testApp(t, l)
	var during func()
	a.spawn = func(func()) { during() } // the change never ends
	during = func() {
		a.wantState(t, "Locking region…")
		a.wantButtons(t, false, false)
		if !a.view.progress.Visible() {
			t.Error("nothing shows that a change is in progress")
		}
	}
	a.view.pick(ireland.Code)
	a.setLock()
	during = func() { t.Error("a second change started") }
	a.clearLock()
	a.showState() // as new measurements do
	a.wantState(t, "Locking region…")
}

// Closing never waits with the window open, nor cuts a change short.
func TestCloseDuringChange(t *testing.T) {
	a := testApp(t, &fakeLock{})
	var quit, ended bool
	a.quit = func() { quit = true }
	a.view.pick(ireland.Code)
	var finish func()
	a.spawn = func(f func()) { finish = f }
	a.setLock()
	a.close()
	if !quit || !a.closing || dialogText(a) != "" {
		t.Errorf("quit %v, closing %v, dialog %q", quit, a.closing, dialogText(a))
	}
	a.quit = func() { ended = true }
	finish()
	if !ended {
		t.Error("the app did not exit after the change")
	}
}

func TestFailedChangeIsShown(t *testing.T) {
	l := &fakeLock{state: lock.State{Region: seoul.Code}, err: errors.New("access denied")}
	a := testApp(t, l)
	a.view.pick(ireland.Code)
	a.setLock()
	if got := dialogText(a); !strings.Contains(strings.ToLower(got), "access denied") {
		t.Errorf("dialog = %q", got)
	}
	a.wantState(t, "Asia Pacific (Seoul)")
	a.wantButtons(t, true, true)
	if a.view.progress.Visible() {
		t.Error("still looks busy")
	}
}

func TestStartWithLock(t *testing.T) {
	a := testApp(t, &fakeLock{state: lock.State{Region: ireland.Code}})
	if a.view.selected != ireland.Code || a.view.locked != ireland.Code {
		t.Errorf("selected %q, locked %q", a.view.selected, a.view.locked)
	}
	a.close()
	if got := dialogText(a); !strings.Contains(got, "stays locked") {
		t.Errorf("closing: %q", got)
	}

	a = testApp(t, &fakeLock{state: lock.State{Unknown: true}})
	a.wantState(t, "Lock unknown")
	a.wantButtons(t, false, true)
	a = testApp(t, &fakeLock{state: lock.State{Region: "xx-gone-1"}})
	a.wantState(t, "xx-gone-1")
	a.wantButtons(t, false, true)
}

// Before the regions are known there is nothing to change, or to ask about.
func TestStillLoading(t *testing.T) {
	a := &App{fyne: test.NewTempApp(t), log: testLog(t), ctx: t.Context(), quit: func() {}}
	a.win = test.NewTempWindow(t, nil)
	a.build()
	a.wantButtons(t, false, false)
	if !a.view.progress.Visible() || !a.view.loading.Visible() || a.view.list.Visible() {
		t.Error("nothing shows that regions are loading")
	}
	a.close()
	if got := dialogText(a); got != "" {
		t.Errorf("closing: %q", got)
	}
}

func TestPickedGameJoinsLock(t *testing.T) {
	config := t.TempDir()
	t.Setenv("AppData", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	exe := filepath.Join(t.TempDir(), "DeadByDaylight-EGS-Shipping.exe")
	if err := os.WriteFile(exe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l := &fakeLock{state: lock.State{Region: seoul.Code}}
	a := testApp(t, l)
	a.setGame(filepath.ToSlash(exe))
	if l.sets != 1 || l.state.Region != seoul.Code {
		t.Errorf("%d sets, %+v", l.sets, l.state)
	}
	a.setGame(filepath.Join(config, "DeadByDaylight.exe"))
	if got := dialogText(a); !strings.Contains(got, "not the game") || l.sets != 1 {
		t.Errorf("wrong program: %q", got)
	}
}

func TestUpdateDialogs(t *testing.T) {
	newer := release.Current
	newer.Major++
	for want, show := range map[string]func(a *App){
		newer.String():   func(a *App) { a.showUpdate(newer, nil) },
		"latest version": func(a *App) { a.showUpdate(release.Current, nil) },
		"rate limit":     func(a *App) { a.showUpdate(release.Version{}, errors.New("rate limit")) },
	} {
		a := testApp(t, &fakeLock{})
		show(a)
		if got := dialogText(a); !strings.Contains(got, want) {
			t.Errorf("dialog = %q, want %q in it", got, want)
		}
	}
}

func TestRegionRow(t *testing.T) {
	test.NewTempApp(t)
	ms := time.Millisecond
	for _, c := range []struct {
		l             gamelift.Latency
		locked        bool
		latency, note string
		bars          int
	}{
		{gamelift.Latency{}, false, "", "Measuring…", 0},
		{gamelift.Latency{Status: gamelift.Down}, false, "", "No response", 0},
		{gamelift.Latency{Status: gamelift.Live, RTT: 20 * ms}, false, "20 ms", "", 4},
		{gamelift.Latency{Status: gamelift.Live, RTT: 72 * ms, Loss: 0.2}, false, "72 ms", "20% loss", 3},
		{gamelift.Latency{Status: gamelift.Estimated, RTT: 180 * ms}, false, "180 ms", "Estimate", 2},
		{gamelift.Latency{Status: gamelift.Live, RTT: 300 * ms}, true, "300 ms", "Locked", 1},
	} {
		row := newRegionRow()
		row.show(ireland, c.l, c.locked)
		bars := 0
		for _, bar := range row.bars {
			if bar.FillColor == colAccent {
				bars++
			}
		}
		if row.name.Text != ireland.Name || row.latency.Text != c.latency || row.note.Text != c.note || bars != c.bars {
			t.Errorf("%+v shown as %q, %q, %q, %d bars", c.l, row.name.Text, row.latency.Text, row.note.Text, bars)
		}
	}
}

// Windows does not let anyone read the Xbox app's copy.
func TestPickUnreadableGame(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a file that cannot be read")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("HOME", dir) // where the dialog opens
	t.Chdir(dir)
	exe := filepath.Join(dir, "DeadByDaylight-WinGDK-Shipping.exe")
	if err := os.WriteFile(exe, nil, 0); err != nil {
		t.Fatal(err)
	}
	l := &fakeLock{state: lock.State{Region: seoul.Code}}
	a := testApp(t, l)
	a.win.Resize(fyne.NewSize(900, 700))
	a.pickGame()
	var open *widget.Button
	for _, o := range test.LaidOutObjects(a.win.Canvas().Overlays().Top()) {
		if b, ok := o.(*widget.Button); ok && b.Text == "Open" {
			open = b
		}
		if fmt.Sprintf("%T", o) != "*dialog.fileDialogItem" {
			continue
		}
		for _, name := range test.LaidOutObjects(o) {
			if l, ok := name.(*widget.Label); ok && strings.HasPrefix(l.Text, "DeadByDaylight") {
				o.(fyne.Tappable).Tapped(&fyne.PointEvent{})
			}
		}
	}
	test.Tap(open)
	if got := game.Find(); len(got) != 1 || got[0] != exe || l.sets != 1 {
		t.Errorf("found %v, %d sets, dialog %q", got, l.sets, dialogText(a))
	}
}
