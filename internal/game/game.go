// Package game finds where Dead by Daylight is installed, so that firewall
// rules can be limited to it.
package game

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// exes are the game's programs, per store. DeadByDaylight.exe is not one: it
// only starts them, and rules for it would miss the game's traffic.
var exes = []string{
	"DeadByDaylight-Win64-Shipping.exe",  // Steam
	"DeadByDaylight-EGS-Shipping.exe",    // Epic Games
	"DeadByDaylight-WinGDK-Shipping.exe", // Xbox app
}

// Find returns every copy of the game: the one saved by hand, and those in
// the stores' folders. A copy that is missed is one a lock does not cover.
func Find() []string {
	var found []string
	add := func(path string) {
		same := func(other string) bool { return strings.EqualFold(path, other) }
		if !slices.ContainsFunc(found, same) {
			found = append(found, path)
		}
	}
	if path := saved(); path != "" {
		add(path)
	}
	for _, dir := range installDirs() {
		for _, path := range findIn(dir) {
			add(path)
		}
	}
	return found
}

// findIn returns the game's programs in an install folder. They are in
// DeadByDaylight/Binaries/<platform>, which Xbox installs put in Content.
func findIn(dir string) []string {
	var found []string
	for _, root := range []string{dir, filepath.Join(dir, "Content")} {
		binaries := filepath.Join(root, "DeadByDaylight", "Binaries")
		platforms, _ := os.ReadDir(binaries)
		for _, platform := range platforms {
			for _, exe := range exes {
				if path := filepath.Join(binaries, platform.Name(), exe); isFile(path) {
					found = append(found, path)
				}
			}
		}
	}
	return found
}

// Save remembers path, picked by hand, for later calls of Find.
func Save(path string) error {
	path = filepath.Clean(path)
	if !isGame(path) {
		return fmt.Errorf("%s is not the game: pick %s (Steam), %s (Epic Games) or %s (Xbox app)",
			filepath.Base(path), exes[0], exes[1], exes[2])
	}
	if !filepath.IsAbs(path) || !isFile(path) {
		return fmt.Errorf("%s is not a file", path)
	}
	file, err := savedFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(path), 0o644)
}

// saved returns the path last saved, or "" if it is gone.
func saved() string {
	file, err := savedFile()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	path := filepath.Clean(strings.TrimSpace(string(data)))
	if !filepath.IsAbs(path) || !isGame(path) || !isFile(path) {
		return ""
	}
	return path
}

func savedFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", errors.New("no folder to save the game's path in")
	}
	return filepath.Join(dir, "dbd-region-changer", "dbd_path"), nil
}

func isGame(path string) bool {
	return slices.ContainsFunc(exes, func(exe string) bool { return strings.EqualFold(filepath.Base(path), exe) })
}

func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}
