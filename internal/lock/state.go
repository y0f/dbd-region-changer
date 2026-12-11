package lock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// savedUnknown is what the state file holds for an unknown state.
const savedUnknown = "unknown"

func stateFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "dbd-region-changer", "applied_region")
}

func (m *Manager) save(s State) error {
	if m.file == "" {
		return errors.New("no folder to save it in")
	}
	if !s.Active() {
		if err := os.Remove(m.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	text := s.Region
	if s.Unknown {
		text = savedUnknown
	}
	if err := os.MkdirAll(filepath.Dir(m.file), 0o755); err != nil {
		return err
	}
	// A crash half way must not leave an empty file, which means no lock.
	tmp := m.file + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.file)
}

// load returns the state last saved.
func (m *Manager) load() State {
	data, err := os.ReadFile(m.file)
	if err != nil {
		return State{}
	}
	if runtime.GOOS == "linux" {
		// iptables rules do not survive a reboot.
		fi, err := os.Stat(m.file)
		if stat, statErr := os.ReadFile("/proc/stat"); err == nil && statErr == nil {
			if boot, ok := bootTime(string(stat)); ok && fi.ModTime().Before(boot) {
				return State{}
			}
		}
	}
	text := strings.TrimSpace(string(data))
	if text == savedUnknown {
		return State{Unknown: true}
	}
	return State{Region: text}
}

// bootTime reads when the system started from the contents of /proc/stat.
func bootTime(stat string) (time.Time, bool) {
	for line := range strings.Lines(stat) {
		if s, ok := strings.CutPrefix(line, "btime "); ok {
			sec, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			return time.Unix(sec, 0), err == nil
		}
	}
	return time.Time{}, false
}
