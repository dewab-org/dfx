package config

import (
	"fmt"
	"time"
)

// The watch interval's default and floor.
//
// They live here, rather than beside the watch loop that uses them, because
// this is the package that validates them: a bad `interval` in the config file
// has to be caught when the file is read, the same as a bad layout or bar
// width, and that check needs the bound. The command layer reads these for the
// flag's own default and range, so there is one definition rather than a
// constant and a copy of it that can drift.
const (
	// DefaultWatchInterval matches watch(1), which is the habit this borrows.
	DefaultWatchInterval = 2 * time.Second
	// MinWatchInterval is a floor, not a preference. Each pass stats every
	// mount, and a network mount can block for a while; a shorter interval
	// would queue those calls faster than they return and spend the machine's
	// time on figures nobody can read at that rate.
	MinWatchInterval = 100 * time.Millisecond
)

// ParseInterval reads a watch interval and enforces the floor.
//
// The two failures are kept apart on purpose. A value that is not a duration
// is a spelling problem, and saying so with an example is more use than
// quoting the floor at someone who wrote "2 seconds"; a value below the floor
// parsed fine and simply asks for more than dfx will do.
func ParseInterval(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a duration: want a number and a unit, such as 2s, 500ms or 1m", s)
	}
	if d < MinWatchInterval {
		return 0, fmt.Errorf("%s is below the %s floor", d, MinWatchInterval)
	}
	return d, nil
}
