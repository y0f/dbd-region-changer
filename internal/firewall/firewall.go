// Package firewall blocks traffic to unwanted regions' GameLift ping beacons.
package firewall

import (
	"errors"
	"fmt"
)

const ruleName = "DBD Region Changer"

// ErrNotRun is returned when a change never ran, for example because the
// elevation helper could not be started, so nothing was changed. Any other
// error means the change ran and failed.
var ErrNotRun = errors.New("nothing was changed")

// ErrNotAuthorized is returned when the password prompt for a change was
// refused or dismissed. It matches ErrNotRun: nothing was changed.
var ErrNotAuthorized = fmt.Errorf("not authorized: %w", ErrNotRun)

// ErrStateUnknown means cleanup failed and some rules may still be active.
var ErrStateUnknown = errors.New("firewall state could not be verified")
