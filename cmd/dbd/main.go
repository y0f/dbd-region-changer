// Command dbd is DBD Region Changer.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/y0f/dbd-region-changer/internal/applog"
	"github.com/y0f/dbd-region-changer/internal/hosts"
	"github.com/y0f/dbd-region-changer/internal/release"
	"github.com/y0f/dbd-region-changer/internal/singleinstance"
	"github.com/y0f/dbd-region-changer/ui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dbdregion:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if handled, err := hosts.Helper(args); handled {
		return err
	}
	debug := slices.Contains(args, "-d") || slices.Contains(args, "--debug")
	force := slices.Contains(args, "-f")

	unlock, only, lockErr := singleinstance.Acquire(singleinstance.Name)
	if lockErr == nil {
		defer unlock()
		if !only && !force {
			ui.ShowMessage("Already running", "DBD Region Changer is already open.")
			return nil
		}
	}

	log, err := applog.Open(applog.Dir(), debug)
	if err != nil {
		// The folder may be read-only, or left by a run as root.
		if log, err = applog.Open(filepath.Join(os.TempDir(), "dbd-region-changer"), debug); err != nil {
			ui.ShowMessage("Cannot start", "No log could be written:\n"+err.Error())
			return err
		}
	}
	defer log.Close()
	log.Info("started", "version", release.Current)
	if lockErr != nil {
		log.Warn("other instances go unnoticed", "err", lockErr)
	}

	ended, err := applog.CatchCrash()
	if err != nil {
		log.Warn("a crash will leave no trace", "err", err)
	}
	ui.New(log).Run()
	ended() // not deferred, as a panic runs those too
	return nil
}
