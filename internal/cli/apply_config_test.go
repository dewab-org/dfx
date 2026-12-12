package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/config"
	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/render"
)

// withConfig writes a config file and points dfx at it for the test's
// duration, returning a function that runs dfx with the given args.
func withConfig(t *testing.T, text string) func(args ...string) (string, string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, path)

	return func(args ...string) (string, string, error) {
		var out, errBuf bytes.Buffer
		cmd := NewRootCommand("test", &out, &errBuf)
		cmd.SetArgs(args)
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		err := cmd.Execute()
		return out.String(), errBuf.String(), err
	}
}

// parsedFlags runs the command far enough to apply the config, then returns
// the resulting flag state. It stops short of enumerating mounts so the
// assertions are about precedence rather than about this machine.
func parsedFlags(t *testing.T, cfgText string, args ...string) flags {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(cfgText), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, path)

	cmd, f := newRootCommand("test", &bytes.Buffer{}, &bytes.Buffer{})
	if err := cmd.Flags().Parse(args); err != nil {
		t.Fatal(err)
	}

	// Mirror runWithConfig, minus the part that reads the real machine.
	if f.noConfig || f.posix {
		return *f
	}
	res, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	applyConfig(f, cmd.Flags(), res.Config)
	return *f
}

func TestConfigSuppliesDefaults(t *testing.T) {
	f := parsedFlags(t, `
[defaults]
theme = "catppuccin-mocha"
units = "si"
inodes = true
total = true

[filters]
local = true
fstypes = ["noautofs"]
snapshots = "show"
`)
	if f.theme != "catppuccin-mocha" {
		t.Errorf("theme = %q", f.theme)
	}
	if !f.si {
		t.Error("units = si not applied")
	}
	if !f.inodes || !f.total || !f.local || !f.snapshots {
		t.Errorf("config booleans not applied: %+v", f)
	}
	if strings.Join(f.fsTypes, ",") != "noautofs" {
		t.Errorf("fstypes = %v", f.fsTypes)
	}
}

func TestFlagsBeatConfig(t *testing.T) {
	const cfg = `
[defaults]
theme = "catppuccin-mocha"
units = "si"
inodes = true
total = true

[filters]
local = true
fstypes = ["noautofs"]
snapshots = "only"
`
	f := parsedFlags(t, cfg,
		"--theme", "none", "--inodes=false", "--total=false",
		"--local=false", "--fstype", "apfs", "--snapshots", "-b",
	)
	if f.theme != "none" {
		t.Errorf("theme = %q, want the flag to win", f.theme)
	}
	if f.inodes {
		t.Error("--inodes=false lost to config")
	}
	if f.total {
		t.Error("--total=false lost to config")
	}
	if f.local {
		t.Error("--local=false lost to config")
	}
	if strings.Join(f.fsTypes, ",") != "apfs" {
		t.Errorf("fstypes = %v, want the flag to win", f.fsTypes)
	}
	// --snapshots was given, so the config's "only" must not apply.
	if f.onlySnapshots {
		t.Error("config snapshots=only overrode an explicit --snapshots")
	}
	if !f.snapshots {
		t.Error("--snapshots not set")
	}
	// A unit flag was given, so the config's units must not apply.
	if f.si {
		t.Error("config units=si overrode an explicit -b")
	}
	if !f.bytes {
		t.Error("-b not set")
	}
}

// TestExplicitFalseBeatsConfigTrue is the case that a zero-value comparison
// would get wrong: the flag's value equals its default, so only pflag's
// Changed can tell it was set.
func TestExplicitFalseBeatsConfigTrue(t *testing.T) {
	f := parsedFlags(t, "[defaults]\ninodes = true\n", "--inodes=false")
	if f.inodes {
		t.Error("--inodes=false did not beat config inodes=true")
	}
}

func TestConfigCollapseFalse(t *testing.T) {
	// A pointer field is what makes this expressible at all.
	f := parsedFlags(t, "[defaults]\ncollapse = false\n")
	if !f.noCollapse || f.collapse {
		t.Errorf("collapse = false not applied: collapse=%v noCollapse=%v", f.collapse, f.noCollapse)
	}

	opts, err := filterOptions(&f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Collapse == nil || *opts.Collapse {
		t.Errorf("Collapse = %v, want explicitly false", opts.Collapse)
	}
}

func TestConfigCollapseDoesNotLeakIntoJSON(t *testing.T) {
	// Collapsing is an output shape, not a filter. Only an explicit
	// --collapse flag may turn it on for --json; a config default must not,
	// or machine-readable output would silently depend on the user's config.
	f := parsedFlags(t, "[defaults]\ncollapse = true\n", "--json")
	opts, err := filterOptions(&f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Collapse == nil || *opts.Collapse {
		t.Errorf("Collapse = %v, want false for --json despite config", opts.Collapse)
	}

	// The explicit flag still wins.
	f = parsedFlags(t, "[defaults]\ncollapse = true\n", "--json", "--collapse")
	opts, err = filterOptions(&f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Collapse == nil || !*opts.Collapse {
		t.Error("--collapse --json should still collapse")
	}
}

func TestPOSIXIgnoresConfigEntirely(t *testing.T) {
	// -P exists so other programs can parse dfx. Its output must not depend
	// on the invoking user's config file in any way.
	const cfg = `
[defaults]
theme = "catppuccin-mocha"
units = "si"
columns = ["mount"]
inodes = true
total = true

[filters]
local = true
snapshots = "only"
fstypes = ["noapfs"]
`
	run := withConfig(t, cfg)
	out, _, err := run("-P")
	if err != nil {
		t.Fatalf("dfx -P: %v", err)
	}

	// 512-byte blocks, not the config's SI units.
	if !strings.Contains(out, "512-blocks") {
		t.Errorf("-P did not use 512-byte blocks:\n%s", out)
	}
	// The fixed column set, not the config's single column.
	header := strings.SplitN(out, "\n", 2)[0]
	for _, want := range []string{"Filesystem", "Used", "Avail", "Capacity", "Mounted on"} {
		if !strings.Contains(header, want) {
			t.Errorf("-P header missing %q: %q", want, header)
		}
	}
	// No colour and no total row.
	if strings.Contains(out, "\x1b[") {
		t.Error("-P emitted colour despite config theme")
	}
	if strings.Contains(out, "total") {
		t.Errorf("-P emitted a total row from config:\n%s", out)
	}
	// Config said snapshots = only; -P must have ignored that too, and local
	// filesystems are present on any machine this runs on.
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 {
		t.Errorf("-P produced no rows, so config filters leaked in:\n%s", out)
	}
}

func TestNoConfigIgnoresTheFile(t *testing.T) {
	f := parsedFlags(t, "[defaults]\ntheme = \"catppuccin-mocha\"\ninodes = true\n")
	if !f.inodes {
		t.Fatal("precondition: config should apply without --no-config")
	}

	run := withConfig(t, "[defaults]\ntheme = \"nonexistent-theme\"\n")
	// Without --no-config the bad theme name is fatal, which proves the file
	// is being read.
	if _, _, err := run("--color", "never"); err == nil {
		t.Error("config naming an unknown theme should fail")
	}
	// With it, the file is not consulted at all.
	if _, _, err := run("--no-config", "--color", "never"); err != nil {
		t.Errorf("--no-config should ignore the file: %v", err)
	}
}

func TestConfigDefinedThemeIsUsable(t *testing.T) {
	run := withConfig(t, `
[defaults]
theme = "mine"

[theme.mine]
header = "bold #cba6f7"
high = "#f38ba8"
low = "#a6e3a1"
mid = "#f9e2af"
dim = "#6c7086"
`)
	out, _, err := run("--color", "always")
	if err != nil {
		t.Fatalf("config-defined theme rejected: %v", err)
	}
	// The header colour from the config must appear in the output.
	if !strings.Contains(out, "\x1b[1;38;2;203;166;247m") {
		t.Errorf("config theme colours not used:\n%q", out)
	}
}

func TestConfigThemeCanOverrideShippedName(t *testing.T) {
	// A config theme named like a built-in must win, so a user can retheme
	// "ansi" without renaming it everywhere.
	run := withConfig(t, `
[theme.ansi]
header = "#ff0000"
`)
	out, _, err := run("--theme", "ansi", "--color", "always")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\x1b[38;2;255;0;0m") {
		t.Errorf("config theme did not override the shipped ansi palette:\n%q", out)
	}
}

func TestUnknownConfigKeyWarnsOnStderrAndStillRuns(t *testing.T) {
	run := withConfig(t, "[defaults]\nthmee = \"ansi\"\n")
	_, errOut, err := run("--color", "never")
	if err != nil {
		t.Fatalf("an unknown key should warn, not fail: %v", err)
	}
	if !strings.Contains(errOut, "thmee") {
		t.Errorf("stderr does not mention the unknown key: %q", errOut)
	}
}

func TestConfigFiltersDoApplyToJSON(t *testing.T) {
	// Unlike -P, --json honours config filters: its promise is a stable
	// schema, while the row set is the user's query. --no-config is the
	// documented opt-out for scripts.
	run := withConfig(t, "[filters]\nsnapshots = \"only\"\n")
	out, _, err := run("--json")
	if err != nil {
		t.Fatal(err)
	}
	// Whatever this machine has, every returned row must be a snapshot.
	if strings.Contains(out, `"snapshot": false`) {
		t.Error("config snapshots=only did not apply to --json")
	}
}

func TestSnapshotModeFromConfig(t *testing.T) {
	tests := []struct {
		value string
		want  mountinfo.SnapshotMode
	}{
		{"hide", mountinfo.SnapshotsHide},
		{"show", mountinfo.SnapshotsShow},
		{"only", mountinfo.SnapshotsOnly},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			f := parsedFlags(t, "[filters]\nsnapshots = \""+tt.value+"\"\n")
			opts, err := filterOptions(&f, nil)
			if err != nil {
				t.Fatal(err)
			}
			if opts.Snapshots != tt.want {
				t.Errorf("Snapshots = %v, want %v", opts.Snapshots, tt.want)
			}
		})
	}
}

func TestColumnModifiersApplyToTheEffectiveDefaults(t *testing.T) {
	// -i is sugar for adding the inode columns, so a modifier spec has to see
	// them: `dfx -i -o -mount` means "the usual columns, plus inodes, without
	// the mount point".
	f := parsedFlags(t, "", "-i", "-o", "-mount")
	cols, err := columnsFor(&f)
	if err != nil {
		t.Fatal(err)
	}
	var hasInodes, hasMount bool
	for _, c := range cols {
		switch c {
		case "inodes":
			hasInodes = true
		case "mount":
			hasMount = true
		}
	}
	if !hasInodes {
		t.Errorf("-i did not reach the modifier base: %v", cols)
	}
	if hasMount {
		t.Errorf("-o -mount did not remove the mount column: %v", cols)
	}
}

func TestExplicitColumnsIgnoreSugarFlags(t *testing.T) {
	// Explicit means explicit: a bare list replaces everything.
	f := parsedFlags(t, "", "-i", "-o", "size,mount")
	cols, err := columnsFor(&f)
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 2 || cols[0] != "size" || cols[1] != "mount" {
		t.Errorf("columns = %v, want exactly [size mount]", cols)
	}
}

func TestNoBarRemovesTheBarFromTheModifierBase(t *testing.T) {
	f := parsedFlags(t, "", "--no-bar", "-o", "+flags")
	cols, err := columnsFor(&f)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		if c == "bar" {
			t.Errorf("--no-bar did not remove the bar: %v", cols)
		}
	}
	if !containsColumn(cols, "flags") {
		t.Errorf("+flags not applied: %v", cols)
	}
}

func TestDefaultColumnsEndToEnd(t *testing.T) {
	f := parsedFlags(t, "")
	cols, err := columnsFor(&f)
	if err != nil {
		t.Fatal(err)
	}
	if !containsColumn(cols, "mount") {
		t.Errorf("default view lacks the mount point: %v", cols)
	}
	if !containsColumn(cols, "bar") {
		t.Errorf("default view lacks the usage graph: %v", cols)
	}
	if containsColumn(cols, "type") || containsColumn(cols, "source") {
		t.Errorf("type or source is back in the default set: %v", cols)
	}
}

func TestDroppedDefaultColumnsAreStillReachable(t *testing.T) {
	// The two columns that left the default set must still be one modifier
	// away, or dropping them from the default would have removed them.
	f := parsedFlags(t, "", "--columns", "+source,+type")
	cols, err := columnsFor(&f)
	if err != nil {
		t.Fatal(err)
	}
	if !containsColumn(cols, "source") || !containsColumn(cols, "type") {
		t.Errorf("--columns +source,+type did not restore them: %v", cols)
	}
}

func TestBarConfigKeys(t *testing.T) {
	f := parsedFlags(t, `
[defaults]
bar = false
bar_style = "ascii-dot"
bar_width = 20
`)
	if !f.noBar || f.bar {
		t.Errorf("bar = false not applied: bar=%v noBar=%v", f.bar, f.noBar)
	}
	if f.barStyle != "ascii-dot" {
		t.Errorf("bar_style = %q", f.barStyle)
	}
	if f.barWidth != 20 {
		t.Errorf("bar_width = %d", f.barWidth)
	}
}

func TestBarFlagsBeatBarConfig(t *testing.T) {
	f := parsedFlags(t, `
[defaults]
bar = false
bar_style = "ascii-dot"
bar_width = 20
`, "--bar", "--bar-style", "ascii", "--bar-width", "5")
	if f.noBar {
		t.Error("--bar lost to config bar = false")
	}
	if f.barStyle != "ascii" {
		t.Errorf("bar_style = %q, want the flag to win", f.barStyle)
	}
	if f.barWidth != 5 {
		t.Errorf("bar_width = %d, want the flag to win", f.barWidth)
	}
}

func TestInvalidBarSettingsAreRejected(t *testing.T) {
	run := withConfig(t, "")
	for _, args := range [][]string{
		{"--bar-style", "sparkline"},
		{"--bar-width", "0"},
		{"--bar-width", "-1"},
		{"--bar-width", "1000"},
		{"--bar", "--no-bar"},
		{"--ambiguous-width", "double"},
		{"--box-style", "double"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if _, _, err := run(append(args, "--color", "never")...); err == nil {
				t.Errorf("dfx %s was accepted", strings.Join(args, " "))
			}
		})
	}

	// The same mistakes in the config file must be caught at load time.
	for _, cfg := range []string{
		"[defaults]\nbar_style = \"sparkline\"\n",
		"[defaults]\nbar_width = 0\n",
		"[defaults]\nbar_width = 500\n",
		"[defaults]\nambiguous_width = \"double\"\n",
		"[defaults]\nbox_style = \"double\"\n",
	} {
		badRun := withConfig(t, cfg)
		if _, _, err := badRun("--color", "never"); err == nil {
			t.Errorf("config %q was accepted", cfg)
		}
	}
}

func TestConfigTrackColourIsUsed(t *testing.T) {
	run := withConfig(t, `
[defaults]
theme = "mine"
bar_style = "ascii"

[theme.mine]
low = "#00ff00"
track = "#112233"
`)
	out, _, err := run("--color", "always")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\x1b[38;2;17;34;51m") {
		t.Errorf("config track colour not used in the bar:\n%q", out)
	}
}

func TestConfigAmbiguousWidthAppliesAndFlagWins(t *testing.T) {
	cfg := "[defaults]\nambiguous_width = \"wide\"\n"
	if f := parsedFlags(t, cfg); f.ambiguousWidth != "wide" {
		t.Errorf("ambiguous_width = %q, want wide from config", f.ambiguousWidth)
	}
	// A flag naming the built-in default must still beat the config, which
	// only fs.Changed can distinguish from "not given".
	if f := parsedFlags(t, cfg, "--ambiguous-width", "auto"); f.ambiguousWidth != "auto" {
		t.Errorf("ambiguous_width = %q, want the flag to win", f.ambiguousWidth)
	}
	if f := parsedFlags(t, ""); f.ambiguousWidth != "auto" {
		t.Errorf("default ambiguous_width = %q, want auto", f.ambiguousWidth)
	}
}

func TestNewBarStylesAreAcceptedEndToEnd(t *testing.T) {
	run := withConfig(t, "")
	for _, style := range []string{"braille", "pips", "squares", "rings", "ascii-dot"} {
		if _, _, err := run("--bar-style", style, "--color", "never"); err != nil {
			t.Errorf("--bar-style %s rejected: %v", style, err)
		}
	}
}

func TestConfigBoxStyleAppliesAndFlagWins(t *testing.T) {
	cfg := "[defaults]\nbox_style = \"ascii\"\n"
	if f := parsedFlags(t, cfg); f.boxStyle != "ascii" {
		t.Errorf("box_style = %q, want ascii from config", f.boxStyle)
	}
	if f := parsedFlags(t, cfg, "--box-style", "unicode"); f.boxStyle != "unicode" {
		t.Errorf("box_style = %q, want the flag to win", f.boxStyle)
	}
}

func TestBoxStyleEndToEnd(t *testing.T) {
	run := withConfig(t, "")
	out, _, err := run("--layout", "box", "--color", "always", "--ambiguous-width", "wide")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "┌") || !strings.Contains(out, "+-") {
		t.Errorf("wide did not default to the ascii frame:\n%s", out)
	}
	// An explicit flag beats the policy-derived default.
	out, _, err = run("--layout", "box", "--color", "always", "--ambiguous-width", "wide", "--box-style", "unicode")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "┌") {
		t.Errorf("--box-style unicode ignored under wide:\n%s", out)
	}
}

// TestColumnModifiersResolveAgainstConfigList guards a bug where the config
// column list was folded into f.columns, so a --columns modifier spec
// overwrote it and silently resolved against the shipped defaults instead. A
// user whose config omits the bar would have had it reappear the moment they
// typed `-o +type`.
func TestColumnModifiersResolveAgainstConfigList(t *testing.T) {
	// No bar and no type, so both a reappearing default and a lost config
	// entry are visible in the result.
	const cfg = `
[defaults]
columns = ["source", "size", "use", "mount"]
`
	for _, tc := range []struct {
		name string
		args []string
		want []render.Column
	}{
		{
			"no flag uses the config list verbatim",
			nil,
			[]render.Column{"source", "size", "use", "mount"},
		},
		{
			"an addition appends to the config list, not to the defaults",
			[]string{"-o", "+type"},
			[]render.Column{"source", "size", "use", "mount", "type"},
		},
		{
			"a removal applies to the config list",
			[]string{"-o", "-size"},
			[]render.Column{"source", "use", "mount"},
		},
		{
			"both modifiers compose against the config list",
			[]string{"-o", "+flags,-size"},
			[]render.Column{"source", "use", "mount", "flags"},
		},
		{
			"a bare list still replaces the config list outright",
			[]string{"-o", "use,mount"},
			[]render.Column{"use", "mount"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := parsedFlags(t, cfg, tc.args...)
			got, err := columnsFor(&f)
			if err != nil {
				t.Fatalf("columnsFor: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("columns = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestConfigColumnNamesAreValidatedAtLoad checks that a typo names itself and
// the file it came from, rather than surfacing later as a complaint about a
// --columns flag the user never passed.
func TestConfigColumnNamesAreValidatedAtLoad(t *testing.T) {
	run := withConfig(t, `
[defaults]
columns = ["source", "nope", "mount"]
`)
	_, _, err := run()
	if err == nil {
		t.Fatal("an unknown config column name was accepted")
	}
	if !strings.Contains(err.Error(), "defaults.columns") || !strings.Contains(err.Error(), "nope") {
		t.Errorf("error does not name the key and the bad value: %v", err)
	}
}
