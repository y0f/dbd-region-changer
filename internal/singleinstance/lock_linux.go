package singleinstance

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Acquire reports whether this is the only instance called name. It stays
// so until release, or the end of the process.
func Acquire(name string) (release func(), only bool, err error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		if dir, err = os.UserCacheDir(); err != nil {
			dir = os.TempDir()
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil { // a new account has no cache folder
		return nil, false, err
	}
	f, err := os.OpenFile(filepath.Join(dir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	release = func() { _ = f.Close() }
	switch err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); {
	case errors.Is(err, unix.EWOULDBLOCK):
		release()
		return func() {}, false, nil
	case err != nil:
		release()
		return nil, false, err
	}
	return release, true, nil
}
