// Package ui is the app's window.
package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"github.com/y0f/dbd-region-changer/assets"
	"github.com/y0f/dbd-region-changer/internal/applog"
	"github.com/y0f/dbd-region-changer/internal/game"
	"github.com/y0f/dbd-region-changer/internal/gamelift"
	"github.com/y0f/dbd-region-changer/internal/lock"
	"github.com/y0f/dbd-region-changer/internal/release"
)

const (
	appName = "DBD Region Changer"
	// lockRefresh is how often a lock catches up with beacons' addresses,
	// which is how long DNS keeps them.
	lockRefresh = time.Minute
	// discoverTimeout limits the wait for the regions at the start.
	discoverTimeout = 4 * time.Second
	// redraw limits how often new measurements are shown.
	redraw = 500 * time.Millisecond
)

// locker is a lock.Manager.
type locker interface {
	State() lock.State
	Set(ctx context.Context, code string) error
	Clear() error
	Restore(ctx context.Context) error
	Refresh(ctx context.Context)
}

// App is the app. Unless noted otherwise, its methods run on Fyne's
// goroutine, and its fields belong to it.
type App struct {
	fyne fyne.App
	win  fyne.Window
	log  *applog.Log
	view *view
	ctx  context.Context // ends when the app closes
	quit context.CancelFunc
	// spawn runs a function on its own goroutine, or at once in tests.
	spawn func(func())

	// Nil until the regions are known.
	regions []gamelift.Region
	lock    locker
	monitor *gamelift.Monitor

	busy     bool // a change is in progress
	closing  bool // once it is done
	checking bool // for updates
}

// New returns the app, which logs to log.
func New(log *applog.Log) *App {
	a := &App{fyne: newFyneApp(), log: log, spawn: func(f func()) { go f() }}
	a.ctx, a.quit = context.WithCancel(context.Background())
	a.win = a.fyne.NewWindow(appName)
	a.win.SetIcon(fyne.NewStaticResource("icon.png", assets.IconPNG))
	a.build()
	return a
}

func newFyneApp() fyne.App {
	a := app.New()
	a.Settings().SetTheme(newTheme())
	return a
}

// build fills the window.
func (a *App) build() {
	a.view = newView(a)
	a.win.SetPadded(false)
	a.win.SetContent(a.view.content)
	a.win.Resize(fyne.NewSize(460, 680))
	a.win.SetCloseIntercept(a.close)
	a.busy = true // until start is done
	a.view.setBusy(true)
}

// Run shows the window until it is closed.
func (a *App) Run() {
	defer a.quit()
	a.fyne.Lifecycle().SetOnStarted(func() { go a.start() })
	a.win.ShowAndRun()
}

// start finds the regions and the lock of an earlier run, then keeps both up
// to date. It runs on its own goroutine.
func (a *App) start() {
	resolver := gamelift.NewResolver()
	catalog := gamelift.NewCatalog()
	ctx, cancel := context.WithTimeout(a.ctx, discoverTimeout)
	regions := gamelift.Discover(ctx, resolver.Lookup, catalog.Regions())
	cancel()
	manager := lock.New(regions, resolver, game.Find, a.log.Logger)
	monitor := gamelift.NewMonitor(regions, resolver)
	if a.ctx.Err() != nil {
		return
	}
	a.log.Info("regions found", "count", len(regions), "games", game.Find())
	fyne.Do(func() { a.load(regions, manager, monitor) })

	go monitor.Run(a.ctx)
	go a.showLatency(monitor)
	go a.keepLock(manager)
	if err := catalog.Update(a.ctx); err != nil {
		a.log.Warn("the list of AWS regions was not updated", "err", err)
	}
}

// load shows the regions and the lock, and enables the controls.
func (a *App) load(regions []gamelift.Region, l locker, m *gamelift.Monitor) {
	a.regions, a.lock, a.monitor = regions, l, m
	a.view.setRegions(regions)
	a.view.pick(l.State().Region)
	a.done(nil)
}

// showLatency shows new measurements until the app closes. It runs on its
// own goroutine.
func (a *App) showLatency(m *gamelift.Monitor) {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-m.Changed():
			fyne.Do(func() {
				a.view.setResults(m.Results())
				a.showState()
			})
			time.Sleep(redraw)
		}
	}
}

// keepLock keeps the lock current until the app closes. It runs on its own
// goroutine.
func (a *App) keepLock(l locker) {
	if err := l.Restore(a.ctx); err != nil {
		fyne.Do(func() { a.showError(err) })
	}
	fyne.Do(a.showState)
	ticker := time.NewTicker(lockRefresh)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			l.Refresh(a.ctx)
		}
	}
}

// showState shows the lock, and the latency that goes with it, unless a
// change in progress shows its own status.
func (a *App) showState() {
	if a.busy {
		return
	}
	s := a.lock.State()
	a.view.setLocked(s.Region)
	switch {
	case s.Unknown:
		a.view.setState("Lock unknown", "Something may still be locked. Unlock removes it.")
	case s.Region != "":
		detail := "Locked"
		if l := a.monitor.Of(s.Region); l.Known() {
			detail += ", " + milliseconds(l)
		}
		a.view.setState(gamelift.NewRegion(s.Region).Name, detail)
	default:
		detail := "Pick a region to lock matchmaking to it"
		if r, l := a.monitor.Fastest(); l.Known() {
			detail = fmt.Sprintf("Fastest is %s, %s", r.Name, milliseconds(l))
		}
		a.view.setState("Automatic", detail)
	}
}

// change makes a change to the lock on its own goroutine, and shows status
// meanwhile.
func (a *App) change(status string, what func() error) {
	if a.busy {
		return
	}
	a.setBusy(true, status)
	a.spawn(func() {
		err := what()
		fyne.Do(func() { a.done(err) })
	})
}

// done ends a change.
func (a *App) done(err error) {
	if a.closing {
		a.exit()
		return
	}
	a.setBusy(false, "")
	a.showState()
	if err != nil {
		a.showError(err)
	}
}

func (a *App) setBusy(busy bool, status string) {
	a.busy = busy
	a.view.setBusy(busy)
	if busy {
		a.view.setState(status, "")
	}
}

// setLock locks to the region picked.
func (a *App) setLock() {
	if code := a.view.selected; code != "" {
		a.lockTo(code)
	}
}

func (a *App) lockTo(code string) {
	a.change("Locking region…", func() error { return a.lock.Set(a.ctx, code) })
}

func (a *App) clearLock() {
	a.change("Unlocking…", a.lock.Clear)
}

// close quits. A change in progress ends first, out of sight, and what is
// left of its lookups is cancelled. With a lock, it asks.
func (a *App) close() {
	switch {
	case a.lock == nil:
		a.exit()
	case a.busy:
		a.closing = true
		a.quit()
		a.win.Hide()
	case a.lock.State().Active():
		dialog.ShowConfirm("Close", "The region stays locked after closing.\nUse Unlock to undo that. Close anyway?",
			func(yes bool) {
				if yes {
					a.exit()
				}
			}, a.win)
	default:
		a.exit()
	}
}

func (a *App) exit() {
	a.log.Info("closed")
	a.quit()
	a.fyne.Quit()
}

func (a *App) pickGame() {
	d := dialog.NewFileOpen(func(f fyne.URIReadCloser, err error) {
		// The dialog opens the file, but only its path is needed: Windows lets
		// no one read the Xbox app's copy.
		if denied := (*fs.PathError)(nil); errors.As(err, &denied) {
			a.setGame(denied.Path)
			return
		}
		if err != nil {
			a.showError(err)
			return
		}
		if f == nil {
			return // cancelled
		}
		f.Close()
		a.setGame(f.URI().Path())
	}, a.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".exe"}))
	d.Show()
}

// setGame remembers the game's path, and extends an active lock to it.
func (a *App) setGame(path string) {
	a.spawn(func() {
		err := game.Save(path)
		fyne.Do(func() {
			if err != nil {
				a.showError(err)
				return
			}
			a.log.Info("game picked", "path", path)
			if a.lock != nil && !a.busy {
				if region := a.lock.State().Region; region != "" {
					a.lockTo(region)
					return
				}
			}
			dialog.ShowInformation("DBD path set", path, a.win)
		})
	})
}

func (a *App) checkUpdates() {
	if a.checking {
		return
	}
	a.checking = true
	a.spawn(func() {
		latest, err := release.Latest(a.ctx)
		fyne.Do(func() {
			a.checking = false
			a.showUpdate(latest, err)
		})
	})
}

func (a *App) showUpdate(latest release.Version, err error) {
	current := release.Current
	if err != nil {
		a.showError(fmt.Errorf("could not check for updates: %w", err))
		return
	}
	a.log.Info("checked for updates", "latest", latest)
	text := fmt.Sprintf("Current: %s\nLatest: %s", current, latest)
	if current.Compare(latest) >= 0 {
		dialog.ShowInformation("No update", "This is the latest version.\n\n"+text, a.win)
		return
	}
	dialog.ShowCustomConfirm("Update available", "Download", "Later", widget.NewLabel(text), func(yes bool) {
		if yes {
			a.openURL(release.LatestURL)
		}
	}, a.win)
}

func (a *App) exportLog() {
	dialog.ShowFolderOpen(func(dir fyne.ListableURI, err error) {
		if err != nil {
			a.showError(err)
			return
		}
		if dir == nil {
			return // cancelled
		}
		a.spawn(func() {
			path, err := a.log.Export(dir.Path())
			fyne.Do(func() {
				if err != nil {
					a.showError(fmt.Errorf("could not export the log: %w", err))
					return
				}
				dialog.ShowInformation("Log exported", path, a.win)
			})
		})
	}, a.win)
}

func (a *App) openURL(raw string) {
	u, err := url.Parse(raw)
	if err == nil {
		err = a.fyne.OpenURL(u)
	}
	if err != nil {
		a.showError(err)
	}
}

func (a *App) showError(err error) {
	a.log.Error("shown to the user", "err", err)
	dialog.ShowError(err, a.win)
}

// ShowMessage shows text in a window of its own, until that is closed.
func ShowMessage(title, text string) {
	a := newFyneApp()
	w := a.NewWindow(title)
	w.SetContent(messageContent(text))
	w.Resize(fyne.NewSize(380, 140))
	w.ShowAndRun()
}
