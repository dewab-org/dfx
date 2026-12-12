package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
		{"-P"}, {"-l"}, {"-c"},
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
		{"box with color never keeps the frame", []string{"--layout", "box", "--color", "never"}, true, false},
		{"box with color always into a buffer keeps both", []string{"--layout", "box", "--color", "always"}, true, true},
		// The default layout is frameless, so colour alone must not bring a
		// frame back: that was the conflation this test exists to prevent,
		// now pointing the other way.
		{"airy with color always has color but no frame", []string{"--color", "always"}, false, true},
		{"airy with color never has neither", []string{"--color", "never"}, false, false},
		{"plain drops the frame", []string{"--plain", "--color", "never"}, false, false},
		{"plain drops color even when asked for it", []string{"--plain", "--color", "always"}, false, false},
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
	out, _, err := execute(t, "--layout", "box", "--box-style", "ascii", "--bar-style", "ascii", "--color", "never")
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

// dataRows counts the filesystem rows in -P output, which has one heading line.
// selected reduces -P output to the filesystem and mount-point columns,
// sorted, dropping every capacity figure.
//
// Comparing the whole table does not work. The two invocations read the
// live mount table a moment apart, so any write to any filesystem between
// them changes its used and available blocks, and the comparison then
// fails for a reason that has nothing to do with filtering. That is not
// hypothetical: it passed on a quiet laptop and failed on a CI runner
// where / gained 8 blocks mid-test.
//
// What the test actually claims is that a flag and the expression that
// replaces it select the same filesystems, so compare only the columns
// that identify one.
func selected(t *testing.T, out string) []string {
	t.Helper()
	var rows []string
	for _, line := range dataRows(out) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		// POSIX -P columns: Filesystem, blocks, Used, Available, Capacity,
		// Mounted on. The mount point is last and may contain spaces.
		f := strings.Fields(line)
		if len(f) < 6 {
			t.Fatalf("unparseable -P row %q", line)
		}
		rows = append(rows, f[0]+" "+strings.Join(f[5:], " "))
	}
	slices.Sort(rows)
	return rows
}

func dataRows(out string) []string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 {
		return nil
	}
	return lines[1:]
}

// TestPathOperandLimitsOutput is the regression test for `dfx .` printing
// every filesystem instead of the one holding the current directory.
func TestPathOperandLimitsOutput(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, _, err := execute(t, "-P", dir)
	if err != nil {
		t.Fatalf("dfx -P %s: %v", dir, err)
	}
	if rows := dataRows(out); len(rows) != 1 {
		t.Fatalf("dfx -P <dir>: want 1 row, got %d:\n%s", len(rows), out)
	}

	// Several paths on one filesystem name it once.
	out, _, err = execute(t, "-P", dir, filepath.Join(dir, "a"), filepath.Join(dir, "a", "b"))
	if err != nil {
		t.Fatalf("dfx -P with three paths: %v", err)
	}
	if rows := dataRows(out); len(rows) != 1 {
		t.Errorf("three paths on one filesystem: want 1 row, got %d:\n%s", len(rows), out)
	}
}

func TestNoOperandListsMoreThanOneOperand(t *testing.T) {
	all, _, err := execute(t, "-P")
	if err != nil {
		t.Fatalf("dfx -P: %v", err)
	}
	one, _, err := execute(t, "-P", t.TempDir())
	if err != nil {
		t.Fatalf("dfx -P <dir>: %v", err)
	}
	if len(dataRows(all)) < len(dataRows(one)) {
		t.Errorf("no operand listed fewer rows (%d) than one operand (%d)", len(dataRows(all)), len(dataRows(one)))
	}
}

func TestMissingPathOperandFails(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")

	out, _, err := execute(t, missing)
	if err == nil {
		t.Fatal("dfx <missing>: want an error")
	}
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), missing) {
		t.Errorf("error %q does not name the missing path", err)
	}
	if out != "" {
		t.Errorf("dfx <missing> printed a table:\n%s", out)
	}

	// A good operand alongside a bad one is still reported, and the exit is
	// still a failure, as with df.
	out, _, err = execute(t, "-P", missing, t.TempDir())
	if err == nil {
		t.Fatal("dfx <missing> <dir>: want an error")
	}
	if rows := dataRows(out); len(rows) != 1 {
		t.Errorf("dfx <missing> <dir>: want 1 row, got %d:\n%s", len(rows), out)
	}
}

// TestFlagsAreEquivalentToExpressions pins the equivalences DESIGN.md claims
// between the convenience flags and the filter language.
//
// The flags and the expression language are separate implementations on
// purpose: Options.LocalOnly and friends are the programmatic API and are
// independently tested, and routing them through the parser would be a risky
// refactor for no behavioural gain. The risk that buys is drift — "local"
// meaning one thing in filterexpr and another in mountinfo — so the
// equivalence is asserted here instead, which is cheaper and catches the same
// bug.
func TestFlagsAreEquivalentToExpressions(t *testing.T) {
	for _, tc := range []struct {
		name string
		flag []string
		expr []string
	}{
		{"local", []string{"-l"}, []string{"-f", "local"}},
		{"remote", []string{"--remote"}, []string{"-f", "remote"}},
		{"type include", []string{"-T", "apfs"}, []string{"-f", "type = apfs"}},
		{"type exclude", []string{"-T", "noapfs"}, []string{"-f", "!(type = apfs)"}},
		{"only snapshots", []string{"--only-snapshots"}, []string{"-f", "snapshot"}},
		{
			"include and exclude together",
			[]string{"-T", "apfs", "-T", "nosmbfs"},
			[]string{"-f", "type = apfs & !(type = smbfs)"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// -P for an unstyled row set with a fixed column order.
			viaFlag, _, err := execute(t, append([]string{"-P"}, tc.flag...)...)
			if err != nil {
				t.Fatalf("dfx -P %v: %v", tc.flag, err)
			}
			viaExpr, _, err := execute(t, append([]string{"-P"}, tc.expr...)...)
			if err != nil {
				t.Fatalf("dfx -P %v: %v", tc.expr, err)
			}
			gotFlag, gotExpr := selected(t, viaFlag), selected(t, viaExpr)
			if !slices.Equal(gotFlag, gotExpr) {
				t.Errorf("%v and %v select different filesystems:\n flag: %v\n expr: %v",
					tc.flag, tc.expr, gotFlag, gotExpr)
			}
		})
	}
}

// TestFilterComposesWithFlags checks -f is ANDed with the flags rather than
// replacing them, which is the same rule --all --type apfs already follows.
func TestFilterComposesWithFlags(t *testing.T) {
	both, _, err := execute(t, "-P", "-l", "-f", "remote")
	if err != nil {
		t.Fatalf("dfx -P -l -f remote: %v", err)
	}
	// Local and remote are disjoint, so the conjunction is empty. An empty
	// result rather than one of the two proves they compose.
	if rows := dataRows(both); len(rows) != 0 {
		t.Errorf("-l with -f remote returned %d rows, want 0:\n%s", len(rows), both)
	}
}

// TestFilterErrorsNameTheProblem keeps the parser's diagnostics reachable from
// the command line, since an expression language with vague errors is worse
// than no expression language.
func TestFilterErrorsNameTheProblem(t *testing.T) {
	for _, tc := range []struct{ expr, want string }{
		{"use > 90", "90%"},           // the ambiguous bare number
		{"type > apfs", "string"},     // operator/type mismatch
		{"nope = 1", "unknown field"}, // typo
		{"local &", "offset"},         // trailing operator
		{"(local", "offset"},          // unbalanced paren
	} {
		_, _, err := execute(t, "-f", tc.expr)
		if err == nil {
			t.Errorf("dfx -f %q: want an error", tc.expr)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("dfx -f %q: error %q does not mention %q", tc.expr, err, tc.want)
		}
	}
}

func TestLayoutFlagBeatsConfig(t *testing.T) {
	run := withConfig(t, "[defaults]\nlayout = \"box\"\n")

	out, _, err := run("--color", "never")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "┌") {
		t.Errorf("config layout=box was not applied:\n%s", out)
	}

	out, _, err = run("--color", "never", "--layout", "airy")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "┌") {
		t.Errorf("--layout airy did not override the config:\n%s", out)
	}
}

func TestUnknownLayoutIsRejectedByTheFlag(t *testing.T) {
	_, errOut, err := execute(t, "--layout", "nope")
	if err == nil {
		t.Fatal("want an error for an unknown layout")
	}
	for _, want := range []string{"nope", "airy", "box", "compact", "group"} {
		if !strings.Contains(err.Error()+errOut, want) {
			t.Errorf("error does not mention %q: %v %s", want, err, errOut)
		}
	}
}

func TestCompactAndGroupLayoutsAreReachable(t *testing.T) {
	for _, tc := range []struct {
		layout string
		check  func(out string) bool
	}{
		// Compact has no header and says "free"; group has rule lines.
		{"compact", func(o string) bool { return strings.Contains(o, " free ") && !strings.Contains(o, "MOUNTED ON") }},
		{"group", func(o string) bool { return strings.Contains(o, "── ") && strings.Contains(o, " free of ") }},
	} {
		out, _, err := execute(t, "--layout", tc.layout, "--color", "never", "--no-collapse")
		if err != nil {
			t.Fatalf("--layout %s: %v", tc.layout, err)
		}
		if !tc.check(out) {
			t.Errorf("--layout %s did not produce its shape:\n%s", tc.layout, out)
		}
	}
}

func TestPosixAndJSONIgnoreTheLayout(t *testing.T) {
	// Their shape is a contract; a layout must not reach them.
	for _, args := range [][]string{
		{"-P", "--layout", "box"},
		{"--json", "--layout", "box"},
		{"-P", "--layout", "compact"},
		{"--json", "--layout", "group"},
	} {
		out, _, err := execute(t, args...)
		if err != nil {
			t.Fatalf("dfx %v: %v", args, err)
		}
		if strings.Contains(out, "┌") || strings.Contains(out, "+-") {
			t.Errorf("dfx %v drew a frame:\n%s", args, out)
		}
	}
}
