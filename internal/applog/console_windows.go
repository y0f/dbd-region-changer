package applog

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

// openConsole opens a console window, which a windowed program starts
// without. Started from one, it uses that.
func openConsole() io.Writer {
	alloc := windows.NewLazySystemDLL("kernel32.dll").NewProc("AllocConsole")
	_, _, _ = alloc.Call() // fails if there is one already
	console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		return io.Discard
	}
	return console
}
