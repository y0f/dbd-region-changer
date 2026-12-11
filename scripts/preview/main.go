// Command preview captures the running app after startup and a round of pings.
// It uses a profile of its own, so it neither sees nor changes a lock.
//
//	LIBGL_ALWAYS_SOFTWARE=1 xvfb-run -a go run ./scripts/preview docs/img/preview.png
package main

import (
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/software"
	"fyne.io/fyne/v2/widget"

	"github.com/y0f/dbd-region-changer/internal/applog"
	"github.com/y0f/dbd-region-changer/ui"
)

func main() {
	if len(os.Args) < 2 || len(os.Args) > 4 {
		log.Fatal("usage: preview <output.png> [delay [locked region]]")
	}
	delay := 20 * time.Second
	if len(os.Args) >= 3 {
		var err error
		if delay, err = time.ParseDuration(os.Args[2]); err != nil {
			log.Fatal(err)
		}
	}
	// The preview must never pick up a saved region or game path.
	profile, err := os.MkdirTemp("", "dbd-preview-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(profile)
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "APPDATA", "LOCALAPPDATA"} {
		if err := os.Setenv(key, profile); err != nil {
			log.Fatal(err)
		}
	}
	if len(os.Args) == 4 {
		// Only shown: on Linux, the app leaves an earlier run's lock alone.
		if runtime.GOOS != "linux" {
			log.Fatal("a locked region can be previewed on Linux only")
		}
		dir := filepath.Join(profile, "dbd-region-changer")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "applied_region"), []byte(os.Args[3]), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	logger, err := applog.Open(profile, false)
	if err != nil {
		log.Fatal(err)
	}
	defer logger.Close()
	a := ui.New(logger)
	go func() {
		time.Sleep(delay)
		fyne.Do(func() {
			fa := fyne.CurrentApp()
			f, err := os.Create(os.Args[1])
			if err != nil {
				log.Fatal(err)
			}
			live := fa.Driver().AllWindows()[0].Canvas()
			size := live.Size()
			capture := software.NewCanvas()
			capture.SetPadded(false)
			capture.SetScale(2)
			capture.SetContent(live.Content())
			capture.Resize(size)
			pickRegion(live.Content())
			err = png.Encode(f, capture.Capture())
			closeErr := f.Close()
			if err != nil {
				log.Fatal(err)
			}
			if closeErr != nil {
				log.Fatal(closeErr)
			}
			fa.Quit()
		})
	}()
	a.Run()
}

// pickRegion selects Frankfurt in the list of regions, so that the capture
// shows a selection.
func pickRegion(o fyne.CanvasObject) {
	switch o := o.(type) {
	case *widget.List:
		const frankfurt = 13
		if o.Length() > frankfurt {
			o.Select(frankfurt)
		}
	case *fyne.Container:
		for _, child := range o.Objects {
			pickRegion(child)
		}
	}
}
