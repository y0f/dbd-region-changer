package singleinstance

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Acquire reports whether this is the only instance called name. It stays
// so until release, or the end of the process.
func Acquire(name string) (release func(), only bool, err error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	mutex, err := windows.CreateMutex(nil, false, ptr)
	if mutex == 0 {
		return nil, false, err
	}
	release = func() { _ = windows.CloseHandle(mutex) }
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		release()
		return func() {}, false, nil
	}
	return release, true, nil
}
