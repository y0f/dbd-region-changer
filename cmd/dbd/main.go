// Command dbd is the entrypoint: launches the GUI, and on Linux also serves the elevated --write-hosts/--clear-hosts helper subcommands.
package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/y0f/dbd-region-changer/internal/applog"
	"github.com/y0f/dbd-region-changer/internal/banner"
	"github.com/y0f/dbd-region-changer/internal/elevate"
	"github.com/y0f/dbd-region-changer/internal/singleinstance"
	"github.com/y0f/dbd-region-changer/internal/version"
	"github.com/y0f/dbd-region-changer/ui"
)

func main() {
	if handled, err := elevate.HandleHelperSubcommand(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, "hosts write failed:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	debug, force := parseFlags(os.Args[1:])

	logger, err := applog.New(debug)
	if err != nil {
		fmt.Fprintln(os.Stderr, "log init failed:", err)
		os.Exit(1)
	}
	defer logger.Close()
	if debug {
		banner.Print(os.Stderr)
	}
	logger.Info("starting", "version", version.Current.Display())
	crashLog := keepCrashTrace(logger)

	lock, lerr := singleinstance.Acquire(singleinstance.DefaultName)
	if lerr != nil {
		logger.Warn("single-instance lock failed", "err", lerr)
	} else {
		defer lock.Release()
		if lock.IsRunning() && !force {
			logger.Info("duplicate process detected")
			ui.FatalDialog("Duplicate processes", "Another process is running")
			removeCrashLog(crashLog)
			return
		}
	}

	if !elevate.IsElevated() {
		logger.Warn("process is not elevated; hosts writes may require elevation")
	}

	ui.New(logger).Run()
	removeCrashLog(crashLog)
}

// keepCrashTrace sends the trace of a fatal panic to a file in the temp dir.
// A GUI build has no console to print it to, and the log cannot hold it: the
// deferred logger.Close removes the log directory while the panic unwinds.
// Each run gets its own file, so a relaunch or a second instance never
// overwrites an earlier crash, and a clean exit removes only its own.
func keepCrashTrace(logger *applog.Logger) string {
	f, err := os.CreateTemp("", "dbdregion-crash-*.log")
	if err != nil {
		logger.Warn("crash log unavailable", "err", err)
		return ""
	}
	defer f.Close() // SetCrashOutput keeps its own copy of the file
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		logger.Warn("crash log unavailable", "err", err)
		os.Remove(f.Name())
		return ""
	}
	logger.Info("crash log armed", "path", f.Name())
	return f.Name()
}

// removeCrashLog stops crash output and deletes the file; it is not deferred,
// because deferred calls also run while a panic unwinds.
func removeCrashLog(path string) {
	if path == "" {
		return
	}
	debug.SetCrashOutput(nil, debug.CrashOptions{})
	os.Remove(path)
}

func parseFlags(args []string) (debug, force bool) {
	for _, a := range args {
		switch a {
		case "-d", "--debug":
			debug = true
		case "-f":
			force = true
		}
	}
	return debug, force
}
