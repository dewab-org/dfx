package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/dewab-org/dfx/internal/render"
)

func TestWatchRefusesWhatCannotWork(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			// execute writes to a buffer, so this is the not-a-terminal path.
			"without a terminal", []string{"--watch"}, "needs a terminal",
		},
		{
			"with --json", []string{"--watch", "--json"}, "cannot be combined",
		},
		{
			"with -P", []string{"--watch", "-P"}, "cannot be combined",
		},
		{
			"below the interval floor", []string{"--watch", "--interval", "10ms"}, "below the",
		},
		{
			// Accepting it silently would leave someone believing they had
			// changed something.
			"interval without watch", []string{"--interval", "5s"}, "no effect without --watch",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := execute(t, tc.args...)
			if err == nil {
				t.Fatalf("dfx %v was accepted", tc.args)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestWatchIntervalDefaultsToTwoSeconds(t *testing.T) {
	// The habit comes from watch(1); a default that differed from it would
	// surprise anyone who already has the muscle memory.
	f := parsedFlags(t, "", "--watch")
	if f.interval != DefaultWatchInterval {
		t.Errorf("interval = %s, want %s", f.interval, DefaultWatchInterval)
	}
	if DefaultWatchInterval != 2*time.Second {
		t.Errorf("DefaultWatchInterval = %s, want 2s to match watch(1)", DefaultWatchInterval)
	}
}

// watchFlags builds flags ready for watchLoop, doing the part of
// runWithConfig that a parsed flag set does not: the theme registry.
func watchFlags(t *testing.T, args ...string) *flags {
	t.Helper()
	f := parsedFlags(t, "", args...)
	f.registry = render.NewRegistry(nil)
	return &f
}

func TestWatchLoopDrawsRepeatedlyAndStopsWhenTold(t *testing.T) {
	f := watchFlags(t, "--color", "never")

	ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
	defer cancel()

	var buf bytes.Buffer
	start := time.Now()
	if err := watchLoop(ctx, f, nil, &buf, 50*time.Millisecond); err != nil {
		t.Fatalf("watchLoop: %v", err)
	}
	elapsed := time.Since(start)

	// It must return when the context is done, not run on.
	if elapsed > time.Second {
		t.Errorf("watchLoop took %s to notice the context was done", elapsed)
	}

	frames := strings.Count(buf.String(), cursorHome)
	if frames < 2 {
		t.Errorf("drew %d frames in %s at a 50ms interval, want several", frames, elapsed)
	}
	// Every frame is bracketed: home first so the draw starts at a known
	// place, erase last so nothing of a longer previous frame is left behind.
	if erases := strings.Count(buf.String(), eraseBelow); erases != frames {
		t.Errorf("%d frames but %d erases: every frame must clear what it replaced", frames, erases)
	}
	if !strings.Contains(buf.String(), "MOUNTED ON") {
		t.Errorf("frames carry no table:\n%q", buf.String()[:min(300, buf.Len())])
	}
}

func TestWatchLoopEachFrameIsWholeBeforeItIsWritten(t *testing.T) {
	// The frame is rendered into a buffer and written in one call, so a
	// half-drawn table never reaches the screen. Checked by shape: between
	// one cursor-home and the erase that closes it there must be a complete
	// table, header and all.
	f := watchFlags(t, "--color", "never")
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	var buf bytes.Buffer
	if err := watchLoop(ctx, f, nil, &buf, 40*time.Millisecond); err != nil {
		t.Fatal(err)
	}

	for i, frame := range strings.Split(buf.String(), cursorHome) {
		if i == 0 {
			continue // before the first home there is nothing
		}
		body, _, found := strings.Cut(frame, eraseBelow)
		if !found {
			t.Errorf("frame %d was never closed with an erase", i)
			continue
		}
		if !strings.Contains(body, "MOUNTED ON") || !strings.Contains(body, "%") {
			t.Errorf("frame %d is not a complete table: %q", i, body)
		}
	}
}

func TestWatchLoopReportsAnErrorInsteadOfSpinning(t *testing.T) {
	// A path that stops resolving ends the loop. Retrying silently would
	// bury the reason under a table redrawn every couple of seconds.
	f := watchFlags(t, "--color", "never")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	var buf bytes.Buffer
	err := watchLoop(ctx, f, []string{"/definitely/not/a/path"}, &buf, 20*time.Millisecond)
	if err == nil {
		t.Fatal("watchLoop ignored an unresolvable path")
	}
}
