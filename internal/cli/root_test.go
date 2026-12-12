package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/config"
)

// execute runs the command with args and returns stdout, stderr and the error.
func execute(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	// Point the config search at a path that cannot exist, so these tests
	// describe dfx's behaviour rather than whatever is in the config file of
	// whoever runs them.
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "absent.toml"))
	var out, errBuf bytes.Buffer
	cmd := NewRootCommand("test", &out, &errBuf)
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	err := cmd.Execute()
	return out.String(), errBuf.String(), err
}

// TestDashHIsHumanReadableNotHelp is the regression test for the one bug that
// would make `alias df=dfx` user-hostile.
//
// Cobra binds -h to help by default. dfx reclaims it by declaring "help"
// without a shorthand first, which makes InitDefaultHelpFlag skip adding its
// own. If someone ever "tidies" that by giving --help a -h shorthand, this
// test fails rather than the breakage being discovered by a person typing
// `df -h` and getting a usage screen.
func TestDashHIsHumanReadableNotHelp(t *testing.T) {
	cmd := NewRootCommand("test", &bytes.Buffer{}, &bytes.Buffer{})

	// This is the exact mechanism under test. Cobra adds its own -h-bound
	// help flag here, but only if nothing has claimed "help" yet, and it
	// merges persistent flags before checking. Calling it directly asserts
	// the outcome without having to run a whole command.
	cmd.InitDefaultHelpFlag()

	h := cmd.Flags().ShorthandLookup("h")
	if h == nil {
		t.Fatal("-h is not bound at all; df compatibility requires it to mean human-readable")
	}
	if h.Name != "human-readable" {
		t.Errorf("-h is bound to %q, want %q", h.Name, "human-readable")
	}

	help := cmd.Flags().Lookup("help")
	if help == nil {
		t.Fatal("--help is missing")
	}
	if help.Shorthand != "" {
		t.Errorf("--help has shorthand %q; it must have none, or it steals -h from human-readable", help.Shorthand)
	}
}

func TestDashHDoesNotPrintUsage(t *testing.T) {
	// The behavioural half of the test above: parsing -h must set the flag
	// and leave positional args alone, not short-circuit into help.
	out, _, err := execute(t, "-h", "--json")
	if err != nil {
		t.Fatalf("dfx -h --json: %v", err)
	}
	if strings.Contains(out, "Usage:") {
		t.Errorf("dfx -h printed usage:\n%s", out)
	}
	if !strings.Contains(out, "filesystems") {
		t.Errorf("dfx -h --json did not produce a listing:\n%s", out)
	}
}

func TestLongHelpStillWorks(t *testing.T) {
	out, _, err := execute(t, "--help")
	if err != nil {
		t.Fatalf("dfx --help: %v", err)
	}
	if !strings.Contains(out, "Usage:") {
		t.Errorf("dfx --help did not print usage:\n%s", out)
	}
}

func TestDfFlagsAreAccepted(t *testing.T) {
	// Muscle memory: these must parse rather than error, so that typing a df
	// invocation at a dfx aliased to df does something sensible.
	for _, args := range [][]string{
		{"-h"}, {"-H"}, {"-k"}, {"-m"}, {"-g"}, {"-i"}, {"-I"},
		{"-P"}, {"-Y"}, {"-l"}, {"-c"},
		{"-h", "/"},
		{"-k", "-P"},
		{"-T", "noapfs"},
		// Combined shorthands, which stdlib flag cannot parse and real df can.
		{"-hi"},
		{"-ha"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if _, _, err := execute(t, append(args, "--color", "never")...); err != nil {
				t.Errorf("dfx %s: %v", strings.Join(args, " "), err)
			}
		})
	}
}

func TestMutuallyExclusiveFlags(t *testing.T) {
	tests := [][]string{
		{"--local", "--remote"},
		{"--collapse", "--no-collapse"},
		{"--snapshots", "--only-snapshots"},
	}
	for _, args := range tests {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if _, _, err := execute(t, args...); err == nil {
				t.Errorf("dfx %s: expected an error", strings.Join(args, " "))
			}
		})
	}
}

func TestInvalidColumnAndThemeAreRejected(t *testing.T) {
	if _, _, err := execute(t, "--columns", "nonsense"); err == nil {
		t.Error("--columns nonsense: expected an error")
	}
	if _, _, err := execute(t, "--theme", "nonsense"); err == nil {
		t.Error("--theme nonsense: expected an error")
	}
	if _, _, err := execute(t, "--color", "maybe"); err == nil {
		t.Error("--color maybe: expected an error")
	}
}

func TestFormatterSelection(t *testing.T) {
	tests := []struct {
		name      string
		f         flags
		wantBlock uint64
	}{
		// BSD df -P is 512-byte blocks.
		{"posix alone is 512", flags{posix: true}, 512},
		// POSIX says -P -k is 1024.
		{"posix with -k is 1024", flags{posix: true, kilo: true}, 1024},
		{"-m", flags{mega: true}, 1024 * 1024},
		{"-g", flags{giga: true}, 1024 * 1024 * 1024},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatterFor(&tt.f)
			if got.BlockSize != tt.wantBlock {
				t.Errorf("BlockSize = %d, want %d", got.BlockSize, tt.wantBlock)
			}
		})
	}
}

func TestCollapseSuppressedForMachineOutput(t *testing.T) {
	// A collapsed container row is not a filesystem: it has no single device
	// node and no parser expects one. So -P and --json must list the real
	// mounts even though human output collapses them.
	for _, tt := range []struct {
		name string
		f    flags
	}{
		{"posix", flags{posix: true}},
		{"json", flags{json: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			opts, err := filterOptions(&tt.f, nil)
			if err != nil {
				t.Fatal(err)
			}
			if opts.Collapse == nil || *opts.Collapse {
				t.Errorf("collapse = %v, want explicitly false for %s", opts.Collapse, tt.name)
			}
		})
	}

	// Human output leaves it at the default, which collapses.
	opts, err := filterOptions(&flags{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Collapse != nil {
		t.Errorf("collapse = %v, want nil (default) for human output", *opts.Collapse)
	}

	// --collapse forces it back on even for --json.
	opts, err = filterOptions(&flags{json: true, collapse: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Collapse == nil || !*opts.Collapse {
		t.Error("--collapse --json should force collapsing on")
	}
}

func TestColumnsForTypeAndInodes(t *testing.T) {
	cols, err := columnsFor(&flags{})
	if err != nil {
		t.Fatal(err)
	}
	// Inodes are off by default: APFS reports a nominal 394M free inodes,
	// which is noise, and the columns crowd out the useful ones.
	for _, c := range cols {
		if c == "inodes" {
			t.Error("inode columns present by default")
		}
	}

	cols, err = columnsFor(&flags{inodes: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range cols {
		if c == "inodes" {
			found = true
		}
	}
	if !found {
		t.Error("-i did not add inode columns")
	}

	// -Y puts the type column after the source, as df does.
	cols, err = columnsFor(&flags{showType: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) < 2 || cols[1] != "type" {
		t.Errorf("-Y columns = %v, want type in position 2", cols)
	}
}

func TestJSONIsValidAndNeverColoured(t *testing.T) {
	out, _, err := execute(t, "--json", "--color", "always")
	if err != nil {
		t.Fatalf("dfx --json: %v", err)
	}
	if strings.Contains(out, "\x1b[") {
		t.Error("JSON output contains ANSI escapes")
	}
	if !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("JSON output is not an object:\n%s", out)
	}
}

func TestPOSIXOutputIsPlain(t *testing.T) {
	out, _, err := execute(t, "-P", "--color", "always")
	if err != nil {
		t.Fatalf("dfx -P: %v", err)
	}
	if strings.Contains(out, "\x1b[") {
		t.Error("-P output contains ANSI escapes")
	}
	for _, ch := range []string{"│", "─", "┌", "┐"} {
		if strings.Contains(out, ch) {
			t.Errorf("-P output contains box drawing %q", ch)
		}
	}
	// The heading names the block size so a parser can tell 512 from 1024.
	if !strings.Contains(out, "512-blocks") {
		t.Errorf("-P heading does not name the block size:\n%s", out)
	}
	if !strings.Contains(out, "1024-blocks") && !strings.Contains(out, "512-blocks") {
		t.Errorf("-P heading unexpected:\n%s", out)
	}
}

func TestPOSIXWithKilobyteBlocks(t *testing.T) {
	out, _, err := execute(t, "-P", "-k")
	if err != nil {
		t.Fatalf("dfx -P -k: %v", err)
	}
	if !strings.Contains(out, "1024-blocks") {
		t.Errorf("-P -k heading should name 1024-byte blocks:\n%s", out)
	}
}

func TestVersion(t *testing.T) {
	out, _, err := execute(t, "--version")
	if err != nil {
		t.Fatalf("dfx --version: %v", err)
	}
	if !strings.Contains(out, "dfx test") {
		t.Errorf("--version printed %q", out)
	}
}

func TestNoColorEnvironmentIsHonoured(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var buf bytes.Buffer
	got, err := resolveColor("auto", &buf)
	if err != nil {
		t.Fatal(err)
	}
	if got {
		t.Error("NO_COLOR set but colour enabled")
	}
}

// TestFrameAndColorAreIndependent guards a bug where the renderer was chosen
// from the color decision, so --color never silently dropped the box frame as
// well as the escapes, and --color always lost its color whenever stdout was
// not a terminal. The two are separate concerns and must stay that way.
func TestFrameAndColorAreIndependent(t *testing.T) {
	const esc = "\x1b["

	for _, tc := range []struct {
		name       string
		args       []string
		wantFrame  bool
		wantEscape bool
	}{
		{"color never keeps the frame", []string{"--color", "never"}, true, false},
		{"color always into a buffer keeps both", []string{"--color", "always"}, true, true},
		{"plain drops the frame", []string{"--plain", "--color", "never"}, false, false},
		{"plain drops the frame even with color", []string{"--plain", "--color", "always"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, _, err := execute(t, tc.args...)
			if err != nil {
				t.Fatalf("dfx %v: %v", tc.args, err)
			}
			if got := strings.Contains(out, "┌"); got != tc.wantFrame {
				t.Errorf("frame present = %v, want %v\n%s", got, tc.wantFrame, out)
			}
			if got := strings.Contains(out, esc); got != tc.wantEscape {
				t.Errorf("escapes present = %v, want %v\n%q", got, tc.wantEscape, out)
			}
		})
	}
}

// TestBoxStyleIsReachableWithoutColor is the practical consequence of the bug
// above: someone who wants an ASCII frame most likely wants it because their
// terminal mangles the Unicode one, and they should not have to turn color on
// to get it.
func TestBoxStyleIsReachableWithoutColor(t *testing.T) {
	out, _, err := execute(t, "--box-style", "ascii", "--bar-style", "ascii", "--color", "never")
	if err != nil {
		t.Fatalf("dfx --box-style ascii: %v", err)
	}
	if !strings.Contains(out, "+--") || !strings.Contains(out, "| ") {
		t.Errorf("ascii frame missing:\n%s", out)
	}
	for _, r := range out {
		if r > 127 {
			t.Fatalf("ascii frame with ascii bar emitted %q (U+%04X):\n%s", r, r, out)
		}
	}
}
