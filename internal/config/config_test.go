package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFullConfig(t *testing.T) {
	const text = `
[defaults]
theme = "catppuccin-mocha"
units = "si"
color = "never"
columns = ["size", "use", "mount"]
inodes = true
collapse = false
total = true

[filters]
all = false
local = true
fstypes = ["noautofs", "apfs"]
snapshots = "only"

[theme.mine]
header = "bold #cba6f7"
dim = "#6c7086"
low = "green"
mid = "214"
high = "bright-red"
mid_at = 0.5
high_at = 0.8
`
	res, err := parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", res.Warnings)
	}

	d := res.Config.Defaults
	if d.Theme == nil || *d.Theme != "catppuccin-mocha" {
		t.Errorf("theme = %v", d.Theme)
	}
	if d.Units == nil || *d.Units != "si" {
		t.Errorf("units = %v", d.Units)
	}
	if d.Inodes == nil || !*d.Inodes {
		t.Errorf("inodes = %v", d.Inodes)
	}
	// The pointer is what makes "set to false" distinguishable from "absent";
	// without it, collapse = false would be unimplementable.
	if d.Collapse == nil {
		t.Fatal("collapse = false parsed as absent")
	}
	if *d.Collapse {
		t.Error("collapse = false parsed as true")
	}
	if got := strings.Join(d.Columns, ","); got != "size,use,mount" {
		t.Errorf("columns = %q", got)
	}

	f := res.Config.Filters
	if f.All == nil || *f.All {
		t.Errorf("all = %v, want pointer to false", f.All)
	}
	if f.Local == nil || !*f.Local {
		t.Errorf("local = %v", f.Local)
	}
	if f.Remote != nil {
		t.Errorf("remote = %v, want absent", f.Remote)
	}
	if got := strings.Join(f.FSTypes, ","); got != "noautofs,apfs" {
		t.Errorf("fstypes = %q", got)
	}
	if f.Snapshots == nil || *f.Snapshots != "only" {
		t.Errorf("snapshots = %v", f.Snapshots)
	}

	themes, err := res.Config.RenderThemes()
	if err != nil {
		t.Fatal(err)
	}
	mine, ok := themes["mine"]
	if !ok {
		t.Fatalf("theme.mine missing from %v", themes)
	}
	if mine.HeaderColor != "1;38;2;203;166;247" {
		t.Errorf("header = %q", mine.HeaderColor)
	}
	if mine.LowColor != "32" {
		t.Errorf("low = %q", mine.LowColor)
	}
	if mine.MidColor != "38;5;214" {
		t.Errorf("mid = %q", mine.MidColor)
	}
	if mine.HighColor != "91" {
		t.Errorf("high = %q", mine.HighColor)
	}
	if mine.MidAt != 0.5 || mine.HighAt != 0.8 {
		t.Errorf("thresholds = %v / %v", mine.MidAt, mine.HighAt)
	}
}

func TestParseEmptyConfig(t *testing.T) {
	res, err := parse("")
	if err != nil {
		t.Fatal(err)
	}
	// Everything absent, so every pointer is nil and nothing overrides a flag.
	if res.Config.Defaults.Theme != nil || res.Config.Filters.All != nil {
		t.Error("empty config produced non-nil settings")
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings on empty config: %v", res.Warnings)
	}
}

func TestThemeDefaultsThresholdsWhenUnset(t *testing.T) {
	res, err := parse(`
[theme.bare]
high = "red"
`)
	if err != nil {
		t.Fatal(err)
	}
	themes, err := res.Config.RenderThemes()
	if err != nil {
		t.Fatal(err)
	}
	bare := themes["bare"]
	// A theme that only names colours must behave like the shipped palettes.
	if bare.MidAt != defaultMidAt || bare.HighAt != defaultHighAt {
		t.Errorf("thresholds = %v / %v, want %v / %v",
			bare.MidAt, bare.HighAt, defaultMidAt, defaultHighAt)
	}
	// Unset roles yield empty strings, which the renderer treats as "no
	// escape" rather than emitting a broken one.
	if bare.LowColor != "" || bare.HeaderColor != "" {
		t.Errorf("unset roles not empty: low=%q header=%q", bare.LowColor, bare.HeaderColor)
	}
}

func TestUnknownKeysWarnRatherThanFail(t *testing.T) {
	// A config written for a newer dfx must not brick an older binary, but a
	// typo must not be silent either.
	res, err := parse(`
[defaults]
theme = "ansi"
thmee = "ansi"

[filters]
locale = true
`)
	if err != nil {
		t.Fatalf("unknown keys should warn, not fail: %v", err)
	}
	if len(res.Warnings) != 1 {
		t.Fatalf("warnings = %v, want exactly one", res.Warnings)
	}
	w := res.Warnings[0]
	for _, want := range []string{"defaults.thmee", "filters.locale"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q does not mention %q", w, want)
		}
	}
	// The valid key alongside the typo must still have been applied.
	if res.Config.Defaults.Theme == nil || *res.Config.Defaults.Theme != "ansi" {
		t.Error("valid key dropped because a sibling key was unknown")
	}
}

func TestInvalidConfigIsFatal(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{"bad units", "[defaults]\nunits = \"furlongs\"\n", "units"},
		{"bad color", "[defaults]\ncolor = \"maybe\"\n", "color"},
		{"bad snapshots", "[filters]\nsnapshots = \"sometimes\"\n", "snapshots"},
		{
			"local and remote together",
			"[filters]\nlocal = true\nremote = true\n",
			"cannot both be true",
		},
		{"bad colour spec", "[theme.x]\nhigh = \"mauve\"\n", "theme.x.high"},
		{"threshold above one", "[theme.x]\nmid_at = 1.5\n", "mid_at"},
		{"threshold below zero", "[theme.x]\nhigh_at = -0.1\n", "high_at"},
		{
			"mid above high",
			"[theme.x]\nmid_at = 0.9\nhigh_at = 0.5\n",
			"above high_at",
		},
		{"malformed toml", "[defaults\n", ""},
		{"wrong type", "[defaults]\ninodes = \"yes\"\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(tt.text)
			if err == nil {
				t.Fatal("expected an error")
			}
			if tt.want != "" && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestSearchPathsHonoursEnvOverride(t *testing.T) {
	t.Setenv(EnvConfigPath, "/tmp/explicit.toml")
	got := SearchPaths()
	if len(got) != 1 || got[0] != "/tmp/explicit.toml" {
		t.Errorf("SearchPaths() = %v, want just the override", got)
	}
}

func TestSearchPathsUsesXDG(t *testing.T) {
	t.Setenv(EnvConfigPath, "")
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	got := SearchPaths()
	if len(got) == 0 || got[0] != filepath.Join("/xdg", "dfx", "config.toml") {
		t.Fatalf("SearchPaths() = %v, want XDG first", got)
	}
	// ~/.config is the fallback, so dotfiles shared between macOS and Linux
	// need only one path.
	home, err := os.UserHomeDir()
	if err == nil {
		want := filepath.Join(home, ".config", "dfx", "config.toml")
		found := false
		for _, p := range got {
			if p == want {
				found = true
			}
		}
		if !found {
			t.Errorf("SearchPaths() = %v, want %q as a fallback", got, want)
		}
	}
}

func TestSearchPathsDoesNotRepeatHomeConfig(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	t.Setenv(EnvConfigPath, "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	got := SearchPaths()
	seen := map[string]int{}
	for _, p := range got {
		seen[p]++
	}
	for p, n := range seen {
		if n > 1 {
			t.Errorf("%s listed %d times in %v", p, n, got)
		}
	}
}

func TestLoadMissingFileIsNotAnError(t *testing.T) {
	t.Setenv(EnvConfigPath, filepath.Join(t.TempDir(), "absent.toml"))
	res, err := Load()
	if err != nil {
		t.Fatalf("missing config should not be an error: %v", err)
	}
	if res.Path != "" {
		t.Errorf("Path = %q, want empty for a missing config", res.Path)
	}
}

func TestLoadReadsFileAndReportsPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[defaults]\ntheme = \"none\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvConfigPath, path)

	res, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != path {
		t.Errorf("Path = %q, want %q", res.Path, path)
	}
	if res.Config.Defaults.Theme == nil || *res.Config.Defaults.Theme != "none" {
		t.Errorf("theme = %v", res.Config.Defaults.Theme)
	}
}

func TestLoadMalformedFileNamesThePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[defaults\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvConfigPath, path)

	_, err := Load()
	if err == nil {
		t.Fatal("malformed config should be fatal; silently ignoring it is worse")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error %q does not name the file", err)
	}
}
