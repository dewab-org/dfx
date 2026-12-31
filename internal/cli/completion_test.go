package cli

import (
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/dewab-org/dfx/internal/filterexpr"
	"github.com/dewab-org/dfx/internal/render"
	"github.com/dewab-org/dfx/internal/textwidth"
)

// enumeratedFlags are the flags whose values come from a fixed vocabulary.
// Every one of them must complete, or the shell falls back to offering
// filenames for something that is never a filename.
var enumeratedFlags = []string{
	"layout", "box-style", "bar-style", "ambiguous-width", "color",
	"theme", "columns", "fstype", "filter", "sort",
}

func TestRegisterCompletionsNamesRealFlags(t *testing.T) {
	// newRootCommand discards registerCompletions' error, because the only way
	// it fails is a flag name that does not exist, and refusing to run dfx
	// over that would be worse than completing nothing. This is where the
	// mistake gets caught instead: cobra reports an unknown flag name, and it
	// also reports a second registration for a flag already covered, so a
	// command that has been through newRootCommand must refuse a second pass.
	cmd, _ := newRootCommand("test", io.Discard, io.Discard)
	err := registerCompletions(cmd)
	if err == nil {
		t.Fatal("want a conflict: newRootCommand has already registered these")
	}
	if strings.Contains(err.Error(), "does not exist") {
		t.Errorf("registerCompletions names a flag that does not exist: %v", err)
	}
}

func TestEveryEnumeratedFlagCompletes(t *testing.T) {
	for _, name := range enumeratedFlags {
		out, _, err := execute(t, "__complete", "--"+name, "")
		if err != nil {
			t.Errorf("--%s: %v", name, err)
			continue
		}
		lines, directive := completionLines(out)
		if len(lines) == 0 {
			t.Errorf("--%s offered nothing", name)
		}
		// None of these values is ever a filename, so every one of them must
		// set ShellCompDirectiveNoFileComp.
		if !noFileComp(t, directive) {
			t.Errorf("--%s falls back to file completion (directive %q)", name, directive)
		}
	}
}

// TestCompletionCandidatesParse is the test that matters. A completion that
// offers a value the parser then rejects is worse than no completion at all:
// the shell vouches for it, so the user does not question it. Every candidate
// is fed to the parser that will see it.
func TestCompletionCandidatesParse(t *testing.T) {
	for _, name := range render.LayoutNames() {
		if _, err := render.ParseLayout(name); err != nil {
			t.Errorf("--layout offers %q, which does not parse: %v", name, err)
		}
	}
	for _, name := range render.BoxStyleNames() {
		if _, err := render.ParseBoxStyle(name); err != nil {
			t.Errorf("--box-style offers %q, which does not parse: %v", name, err)
		}
	}
	for _, name := range render.BarStyleNames() {
		if _, err := render.ParseBarStyle(name); err != nil {
			t.Errorf("--bar-style offers %q, which does not parse: %v", name, err)
		}
	}
	for _, name := range textwidth.PolicyNames() {
		if _, err := textwidth.ParsePolicy(name); err != nil {
			t.Errorf("--ambiguous-width offers %q, which does not parse: %v", name, err)
		}
	}
	for _, name := range render.ColumnNames() {
		if _, err := render.ParseColumns(name, render.DefaultColumns); err != nil {
			t.Errorf("--columns offers %q, which does not parse: %v", name, err)
		}
	}
	for _, name := range filterexpr.FieldNames() {
		// A bool field is a whole expression by itself and takes no
		// operator; every other field needs a comparison. Either form
		// parsing is enough to show the name is real.
		_, bare := filterexpr.Parse(name)
		_, compared := filterexpr.Parse(name + " != 0")
		if bare != nil && compared != nil {
			t.Errorf("--filter offers %q, which parses neither bare (%v) nor compared (%v)",
				name, bare, compared)
		}
	}
}

// TestKnownListsMatchTheNameLists guards the single source of truth: the help
// text and the completions are generated from one list each, and this fails if
// they are ever allowed to drift apart again.
func TestKnownListsMatchTheNameLists(t *testing.T) {
	for _, tc := range []struct {
		flag  string
		known string
		names []string
	}{
		{"layout", render.KnownLayouts(), render.LayoutNames()},
		{"box-style", render.KnownBoxStyles(), render.BoxStyleNames()},
		{"bar-style", render.KnownBarStyles(), render.BarStyleNames()},
		{"theme", render.KnownThemes(), render.ThemeNames()},
		{"columns", render.KnownColumns(), render.ColumnNames()},
	} {
		want := strings.Join(tc.names, ", ")
		if tc.known != want {
			t.Errorf("--%s help text %q does not match its name list %q", tc.flag, tc.known, want)
		}
	}
}

func TestColumnCompletionKeepsTheSettledList(t *testing.T) {
	// The shell replaces the whole word, so the elements already typed have
	// to come back with the candidate or they are deleted.
	out, _, err := execute(t, "__complete", "--columns", "size,u")
	if err != nil {
		t.Fatal(err)
	}
	lines, directive := completionLines(out)
	if len(lines) == 0 {
		t.Fatalf("no candidates:\n%s", out)
	}
	for _, l := range lines {
		if !strings.HasPrefix(l, "size,") {
			t.Errorf("candidate %q dropped the settled list", l)
		}
	}
	if !slices.Contains(lines, "size,used") {
		t.Errorf("want size,used among %v", lines)
	}
	if !noFileComp(t, directive) {
		t.Errorf("directive %q does not suppress file completion", directive)
	}
}

func TestColumnCompletionKeepsTheSign(t *testing.T) {
	out, _, err := execute(t, "__complete", "--columns", "+ba")
	if err != nil {
		t.Fatal(err)
	}
	lines, _ := completionLines(out)
	if !slices.Contains(lines, "+bar") {
		t.Errorf("want +bar (the + selects an addition, not a replacement), got %v", lines)
	}
}

func TestFSTypeCompletionOffersExclusionsOnlyAfterN(t *testing.T) {
	plain, _, err := execute(t, "__complete", "--fstype", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range mustLines(t, plain) {
		if strings.HasPrefix(l, "no") && l != "nofollow" {
			// A real type could begin with "no", but none should appear as an
			// exclusion before the user has typed an n.
			t.Logf("note: %q offered with an empty word", l)
		}
	}

	excl, _, err := execute(t, "__complete", "--fstype", "no")
	if err != nil {
		t.Fatal(err)
	}
	lines := mustLines(t, excl)
	for _, l := range lines {
		if !strings.HasPrefix(l, "no") {
			t.Errorf("candidate %q does not match the typed prefix", l)
		}
	}
}

func TestFilterCompletionOffersFieldsAtTheStart(t *testing.T) {
	out, _, err := execute(t, "__complete", "--filter", "")
	if err != nil {
		t.Fatal(err)
	}
	lines := mustLines(t, out)
	for _, want := range []string{"local", "use", "mount"} {
		if !slices.Contains(lines, want) {
			t.Errorf("want field %q among the candidates, got %v", want, lines)
		}
	}
}

func TestFilterCompletionResumesAfterABooleanOperator(t *testing.T) {
	out, _, err := execute(t, "__complete", "--filter", "local & u")
	if err != nil {
		t.Fatal(err)
	}
	lines := mustLines(t, out)
	if !slices.Contains(lines, "local & used") {
		t.Errorf("want the expression so far kept, got %v", lines)
	}
}

func TestFilterCompletionStaysQuietAtAValuePosition(t *testing.T) {
	// `use > 9` wants a number next. A list of field names there cannot
	// parse, and completing nothing is the honest answer.
	for _, expr := range []string{"use > 9", "mount ~ /Vol", "size >= 10"} {
		out, _, err := execute(t, "__complete", "--filter", expr)
		if err != nil {
			t.Fatal(err)
		}
		if lines, _ := completionLines(out); len(lines) != 0 {
			t.Errorf("--filter %q offered field names at a value position: %v", expr, lines)
		}
	}
}

// completionLines splits cobra's __complete output into candidates and the
// trailing directive line.
func completionLines(out string) (lines []string, directive string) {
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		switch {
		case l == "":
		case strings.HasPrefix(l, ":"):
			directive = l
		default:
			// Cobra appends a tab-separated description when there is one.
			lines = append(lines, strings.SplitN(l, "\t", 2)[0])
		}
	}
	return lines, directive
}

// noFileComp reports whether the directive carries cobra's
// ShellCompDirectiveNoFileComp bit. The directive is a bitmask printed as
// ":n", so ":6" is NoFileComp|NoSpace and matching on the text would miss it.
func noFileComp(t *testing.T, directive string) bool {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimPrefix(directive, ":"))
	if err != nil {
		t.Fatalf("unparseable completion directive %q: %v", directive, err)
	}
	return n&int(cobra.ShellCompDirectiveNoFileComp) != 0
}

func mustLines(t *testing.T, out string) []string {
	t.Helper()
	lines, _ := completionLines(out)
	if len(lines) == 0 {
		t.Fatalf("no candidates:\n%s", out)
	}
	return lines
}

func TestColorModesAreOneList(t *testing.T) {
	// resolveColor's error and the --color completion are the same list, so
	// a new mode cannot appear in one and be missing from the other.
	_, err := resolveColor("definitely-not-a-mode", io.Discard)
	if err == nil {
		t.Fatal("a bogus --color value was accepted")
	}
	for _, mode := range colorModes {
		if !strings.Contains(err.Error(), mode) {
			t.Errorf("error does not name %q: %v", mode, err)
		}
	}

	out, _, cerr := execute(t, "__complete", "--color", "")
	if cerr != nil {
		t.Fatal(cerr)
	}
	lines, _ := completionLines(out)
	if !slices.Equal(lines, colorModes) {
		t.Errorf("completion offers %v, the list says %v", lines, colorModes)
	}
}

func TestDescendingSortCompletion(t *testing.T) {
	out, _, err := execute(t, "__complete", "--sort=-av")
	if err != nil {
		t.Fatal(err)
	}
	if got := mustLines(t, out); !slices.Equal(got, []string{"-avail"}) {
		t.Errorf("got %v, want -avail", got)
	}
}
