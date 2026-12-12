package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Watch mode re-renders on an interval, in place.
//
// `watch dfx` already works, so what this adds is the part watch(1) cannot do
// well: it renders the whole frame before touching the screen, which keeps a
// half-drawn table from ever being visible, and it does not reserve two lines
// for a banner nobody reads.
const (
	// DefaultWatchInterval matches watch(1), which is the habit this borrows.
	DefaultWatchInterval = 2 * time.Second
	// MinWatchInterval is a floor, not a preference. Each pass stats every
	// mount, and a network mount can block for a while; a 10ms interval would
	// queue those calls faster than they return and spend the machine's time
	// on a figure no one can read at that rate.
	MinWatchInterval = 100 * time.Millisecond
)

// Terminal control. Written out rather than pulled from a terminfo library
// because these four are universal on anything that supports the alternate
// screen at all, and dfx already refuses watch mode where stdout is not a
// terminal.
const (
	altScreenOn  = "\x1b[?1049h" // save the screen and switch to a blank one
	altScreenOff = "\x1b[?1049l" // switch back, restoring what was there
	cursorHide   = "\x1b[?25l"
	cursorShow   = "\x1b[?25h"
	cursorHome   = "\x1b[H"
	eraseBelow   = "\x1b[J" // from the cursor to the end of the screen
)

// runWatch re-renders until the user interrupts it.
//
// Each pass goes through run, so watch mode cannot drift from a single
// invocation: the same paths are resolved, the same filters applied and the
// same layout drawn. An error ends the loop rather than being swallowed and
// retried -- a path that has stopped resolving is something to be told about,
// and a message that reappears every two seconds under a redrawn table is not
// a way of telling anyone.
func runWatch(f *flags, args []string, stdout io.Writer) error {
	if f.interval < MinWatchInterval {
		return fmt.Errorf("--interval %s is below the %s floor", f.interval, MinWatchInterval)
	}
	if f.json || f.posix {
		// Both are formats for programs, and neither gains anything from
		// being redrawn over itself. Piping dfx into watch(1) is the thing to
		// do if a machine format really has to be polled.
		return fmt.Errorf("--watch cannot be combined with --json or -P")
	}
	if !isTerminal(stdout) {
		// Without the alternate screen every pass would append, so a few
		// minutes of watching produces a file of near-identical tables.
		return fmt.Errorf("--watch needs a terminal; redirect without it, or wrap the command in watch(1)")
	}

	// Colour is decided here, against the real terminal, because each pass
	// renders into a buffer first and a buffer is not a terminal. Deciding it
	// per pass would silently drop colour for the whole of watch mode.
	useColor, err := resolveColor(f.color, stdout)
	if err != nil {
		return err
	}
	if useColor {
		f.color = "always"
	} else {
		f.color = "never"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if _, err := fmt.Fprint(stdout, altScreenOn+cursorHide); err != nil {
		// Nothing has been drawn yet, so failing here is clean: better than
		// looping against a terminal that did not take the setup.
		return err
	}
	// Unconditional, and not dependent on the loop's exit path: leaving a
	// terminal on the alternate screen with a hidden cursor is the kind of
	// mess that outlives the process and has to be fixed with `reset`.
	//
	// The error is dropped because there is nothing left to do with it. We
	// are on the way out, the write is the last act, and reporting it would
	// mean overwriting whatever real error sent us here.
	defer func() { _, _ = fmt.Fprint(stdout, cursorShow+altScreenOff) }()

	return watchLoop(ctx, f, args, stdout, f.interval)
}

// watchLoop draws until the context is done. It is separate from runWatch so
// that a test can drive it with its own context and interval, without a
// terminal and without the screen switching that only makes sense on one.
func watchLoop(ctx context.Context, f *flags, args []string, w io.Writer, every time.Duration) error {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		// Rendered whole before anything reaches the screen: the terminal
		// never shows a frame mid-draw, and erasing after the write rather
		// than before it means there is no blank moment between frames.
		var frame bytes.Buffer
		if err := run(f, args, &frame); err != nil {
			return err
		}
		if _, err := fmt.Fprint(w, cursorHome+frame.String()+eraseBelow); err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			// A clean stop, not a failure: the user asked for this to end.
			return nil
		case <-ticker.C:
		}
	}
}
