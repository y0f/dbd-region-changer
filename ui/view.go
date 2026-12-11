package ui

import (
	"fmt"
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/y0f/dbd-region-changer/internal/firewall"
	"github.com/y0f/dbd-region-changer/internal/gamelift"
	"github.com/y0f/dbd-region-changer/internal/release"
)

// view is what the window shows: the lock's state, a list of the regions to
// pick from, and the buttons to change the lock.
type view struct {
	content fyne.CanvasObject

	state, detail *canvas.Text
	progress      *widget.ProgressBarInfinite // while loading or busy

	list    *widget.List
	loading fyne.CanvasObject // in place of the list

	lock, unlock *widget.Button

	regions  []gamelift.Region
	results  []gamelift.Latency
	selected string // the code of the region picked, or ""
	locked   string // the code of the region locked to, or ""
	busy     bool   // loading, or a change is in progress
}

func newView(a *App) *view {
	v := &view{
		state:   text("", 20, colFg),
		detail:  text("", 13, colMuted),
		loading: container.NewCenter(text("Finding regions…", 14, colMuted)),
		lock:    widget.NewButton("Lock region", a.setLock),
		unlock:  widget.NewButton("Unlock", a.clearLock),
	}
	v.state.TextStyle.Bold = true
	v.progress = widget.NewProgressBarInfinite()
	v.lock.Importance = widget.HighImportance
	v.list = widget.NewList(
		func() int { return len(v.regions) },
		func() fyne.CanvasObject { return newRegionRow() },
		func(i int, row fyne.CanvasObject) {
			r := v.regions[i]
			row.(*regionRow).show(r, v.results[i], r.Code == v.locked)
		})
	v.list.HideSeparators = true
	v.list.OnSelected = func(i int) {
		v.selected = v.regions[i].Code
		v.update()
	}
	v.list.Hide()

	head := container.NewBorder(nil, nil, nil,
		menuButton(a),
		container.New(layout.NewCustomPaddedVBoxLayout(2), v.state, v.detail))
	foot := container.NewVBox(
		text("Close Dead by Daylight before you change the lock.", 12, colMuted),
		container.NewGridWithColumns(2, v.lock, v.unlock))
	v.content = container.NewStack(
		canvas.NewRectangle(colBg),
		container.NewBorder(
			container.NewVBox(container.New(layout.NewCustomPaddedLayout(14, 8, 18, 10), head),
				container.New(thin{}, line(), v.progress)),
			container.NewVBox(line(), container.New(layout.NewCustomPaddedLayout(4, 14, 18, 18), foot)),
			nil, nil,
			container.NewStack(v.list, v.loading)))
	v.setState(appName, "")
	v.update()
	return v
}

func menuButton(a *App) fyne.CanvasObject {
	b := widget.NewButtonWithIcon("", theme.MoreHorizontalIcon(), nil)
	b.Importance = widget.LowImportance
	b.OnTapped = func() {
		version := fyne.NewMenuItem("Version "+release.Current.String(), nil)
		version.Disabled = true
		var items []*fyne.MenuItem
		if firewall.NeedsProgram() {
			items = append(items, fyne.NewMenuItem("Set DBD path", a.pickGame))
		}
		items = append(items,
			fyne.NewMenuItem("Export log", a.exportLog),
			fyne.NewMenuItem("Check for updates", a.checkUpdates),
			fyne.NewMenuItem("GitHub", func() { a.openURL(release.RepoURL) }),
			fyne.NewMenuItemSeparator(),
			version)
		menu := widget.NewPopUpMenu(fyne.NewMenu("", items...), a.win.Canvas())
		menu.ShowAtRelativePosition(fyne.NewPos(b.Size().Width-menu.MinSize().Width, b.Size().Height), b)
	}
	return container.NewCenter(b)
}

// setRegions ends the loading, and fills the list.
func (v *view) setRegions(regions []gamelift.Region) {
	v.regions, v.results = regions, make([]gamelift.Latency, len(regions))
	v.loading.Hide()
	v.list.Show()
	v.list.Refresh()
}

// setResults shows measurements, in the order of the regions.
func (v *view) setResults(results []gamelift.Latency) {
	v.results = results
	v.list.Refresh()
}

// pick selects the region called code, if it is in the list.
func (v *view) pick(code string) {
	i := slices.IndexFunc(v.regions, func(r gamelift.Region) bool { return r.Code == code })
	if i >= 0 {
		v.list.Select(i)
	}
}

// setLocked marks the region locked to, if any.
func (v *view) setLocked(code string) {
	if v.locked != code {
		v.locked = code
		v.list.Refresh()
	}
}

// setBusy shows that a change is in progress.
func (v *view) setBusy(busy bool) {
	v.busy = busy
	if busy {
		v.progress.Show()
		v.progress.Start()
	} else {
		v.progress.Stop()
		v.progress.Hide()
	}
	v.update()
}

// update enables the buttons that can be used. Unlock also removes a lock the
// app does not know of.
func (v *view) update() {
	enable(v.lock, !v.busy && v.selected != "")
	enable(v.unlock, !v.busy)
}

func enable(b *widget.Button, on bool) {
	if on {
		b.Enable()
	} else {
		b.Disable()
	}
}

func (v *view) setState(state, detail string) {
	setText(v.state, state, colFg)
	setText(v.detail, detail, colMuted)
}

// regionRow is a region in the list.
type regionRow struct {
	widget.BaseWidget
	name, note, latency *canvas.Text
	bars                [4]*canvas.Rectangle
}

func newRegionRow() *regionRow {
	r := &regionRow{
		name:    text("", 14, colFg),
		note:    text("", 12, colMuted),
		latency: text("", 14, colFg),
	}
	r.note.Alignment, r.latency.Alignment = fyne.TextAlignTrailing, fyne.TextAlignTrailing
	for i := range r.bars {
		r.bars[i] = canvas.NewRectangle(colLine)
		r.bars[i].CornerRadius = 1
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *regionRow) CreateRenderer() fyne.WidgetRenderer {
	bars := container.NewWithoutLayout()
	for i, bar := range r.bars {
		height := float32(5 + 3*i)
		bar.Resize(fyne.NewSize(3, height))
		bar.Move(fyne.NewPos(float32(5*i), 14-height))
		bars.Add(bar)
	}
	// The columns have fixed widths: new text does not lay out the row again.
	column := func(width float32, o fyne.CanvasObject) fyne.CanvasObject {
		return container.NewGridWrap(fyne.NewSize(width, text("0", 14, colFg).MinSize().Height), o)
	}
	right := container.New(layout.NewCustomPaddedHBoxLayout(10),
		column(90, r.note),
		column(60, r.latency),
		container.NewCenter(container.NewGridWrap(fyne.NewSize(18, 14), bars)))
	row := container.New(layout.NewCustomPaddedLayout(4, 4, 18, 18), container.NewBorder(nil, nil, r.name, right))
	return widget.NewSimpleRenderer(row)
}

// show fills the row.
func (r *regionRow) show(region gamelift.Region, l gamelift.Latency, locked bool) {
	setText(r.name, region.Name, colFg)
	if locked {
		setText(r.note, "Locked", colAccent)
	} else {
		setText(r.note, latencyNote(l), colMuted)
	}
	latency := ""
	if l.Known() {
		latency = milliseconds(l)
	}
	setText(r.latency, latency, colFg)
	lit := signal(l)
	for i, bar := range r.bars {
		col := color.Color(colLine)
		if i < lit {
			col = colAccent
		}
		if bar.FillColor != col {
			bar.FillColor = col
			bar.Refresh()
		}
	}
}

func milliseconds(l gamelift.Latency) string { return fmt.Sprintf("%d ms", l.RTT.Milliseconds()) }

// latencyNote is what there is to say of a measurement besides its value.
func latencyNote(l gamelift.Latency) string {
	switch {
	case l.Status == gamelift.Pending:
		return "Measuring…"
	case l.Status == gamelift.Down:
		return "No response"
	case l.Status == gamelift.Estimated:
		return "Estimate"
	case l.Loss > 0:
		return fmt.Sprintf("%.0f%% loss", l.Loss*100)
	}
	return ""
}

// signal rates a latency in bars, as games do.
func signal(l gamelift.Latency) int {
	if !l.Known() {
		return 0
	}
	switch ms := l.RTT.Milliseconds(); {
	case ms < 60:
		return 4
	case ms < 120:
		return 3
	case ms < 200:
		return 2
	}
	return 1
}

// thin puts objects over each other at its bottom, none higher than 3.
type thin struct{}

func (thin) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, 3) }

func (thin) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objects {
		height := min(o.MinSize().Height, size.Height)
		o.Move(fyne.NewPos(0, size.Height-height))
		o.Resize(fyne.NewSize(size.Width, height))
	}
}

func line() fyne.CanvasObject {
	l := canvas.NewRectangle(colLine)
	l.SetMinSize(fyne.NewSize(1, 1))
	return l
}

func messageContent(s string) fyne.CanvasObject {
	return container.NewStack(canvas.NewRectangle(colBg), container.NewCenter(widget.NewLabel(s)))
}

func text(s string, size float32, c color.Color) *canvas.Text {
	t := canvas.NewText(s, c)
	t.TextSize = size
	return t
}

// setText changes t, and redraws it only if that changes anything.
func setText(t *canvas.Text, s string, c color.Color) {
	if t.Text != s || t.Color != c {
		t.Text, t.Color = s, c
		t.Refresh()
	}
}
