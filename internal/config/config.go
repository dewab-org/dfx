package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/dewab-org/dfx/internal/filterexpr"
	"github.com/dewab-org/dfx/internal/render"
	"github.com/dewab-org/dfx/internal/textwidth"
)

// EnvConfigPath names an environment variable holding an explicit config file
// path, which overrides the search path entirely. Same idea as
// RIPGREP_CONFIG_PATH.
const EnvConfigPath = "DFX_CONFIG"

// Config is the parsed config file.
//
// Every field is a pointer or a slice so that "absent" is distinguishable from
// "set to the zero value". Without that, a config saying `collapse = false`
// could not be told from a config that says nothing about collapsing, and the
// precedence rules would be unimplementable.
type Config struct {
	Defaults Defaults         `toml:"defaults"`
	Filters  Filters          `toml:"filters"`
	Themes   map[string]Theme `toml:"theme"`
}

// Defaults sets presentation defaults that flags then override.
type Defaults struct {
	Theme    *string  `toml:"theme"`
	Units    *string  `toml:"units"`
	Color    *string  `toml:"color"`
	Columns  []string `toml:"columns"`
	Sort     *string  `toml:"sort"`
	Inodes   *bool    `toml:"inodes"`
	Collapse *bool    `toml:"collapse"`
	Total    *bool    `toml:"total"`

	Bar      *bool   `toml:"bar"`
	BarStyle *string `toml:"bar_style"`
	BarWidth *int    `toml:"bar_width"`
	// Interval is a duration as Go spells it, "2s" or "500ms", because TOML
	// has no duration type. Validated at load like every other default, so a
	// typo is reported when the file is read rather than the first time
	// --watch is used.
	Interval *string `toml:"interval"`

	AmbiguousWidth *string `toml:"ambiguous_width"`
	BoxStyle       *string `toml:"box_style"`
	Layout         *string `toml:"layout"`
}

// Filters sets selection defaults that flags then override.
//
// These are the settings most likely to surprise, because they change which
// rows appear rather than how they look. -P ignores the config file entirely
// for exactly this reason, and --no-config disables it everywhere.
type Filters struct {
	All       *bool    `toml:"all"`
	Local     *bool    `toml:"local"`
	Remote    *bool    `toml:"remote"`
	FSTypes   []string `toml:"fstypes"`
	Snapshots *string  `toml:"snapshots"`
	Expr      *string  `toml:"expr"`
}

// Theme is a user-defined palette. Roles match the built-in themes, so a
// config theme and a shipped one are the same kind of thing.
type Theme struct {
	Header ColorSpec `toml:"header"`
	Dim    ColorSpec `toml:"dim"`
	Low    ColorSpec `toml:"low"`
	Mid    ColorSpec `toml:"mid"`
	High   ColorSpec `toml:"high"`
	// Track paints the unfilled part of the usage bar.
	Track  ColorSpec `toml:"track"`
	MidAt  *float64  `toml:"mid_at"`
	HighAt *float64  `toml:"high_at"`
}

// Result is what Load returns: the config, where it came from, and any
// non-fatal complaints.
type Result struct {
	Config Config
	// Path is the file that was read, or "" when no config file exists.
	Path string
	// Warnings are non-fatal problems, chiefly unknown keys. Unknown keys
	// warn rather than fail so that a config written for a newer dfx does not
	// brick an older binary, while a typo still gets reported instead of
	// silently doing nothing.
	Warnings []string
}

// SearchPaths returns the config file locations in precedence order.
//
// $DFX_CONFIG wins outright when set. Otherwise XDG is honoured on both
// platforms: macOS has its own convention, but anyone who keeps dotfiles
// across macOS and Linux wants one path, and ~/.config is what they have.
func SearchPaths() []string {
	if p := os.Getenv(EnvConfigPath); p != "" {
		return []string{p}
	}

	var dirs []string
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		dirs = append(dirs, x)
	}
	if home, err := os.UserHomeDir(); err == nil {
		fallback := filepath.Join(home, ".config")
		// Avoid listing the same directory twice when XDG_CONFIG_HOME is
		// literally ~/.config, which is the common case.
		if len(dirs) == 0 || dirs[0] != fallback {
			dirs = append(dirs, fallback)
		}
	}

	paths := make([]string, 0, len(dirs))
	for _, d := range dirs {
		paths = append(paths, filepath.Join(d, "dfx", "config.toml"))
	}
	return paths
}

// Load reads the first config file that exists. A missing config file is not
// an error; a malformed one is, because silently ignoring a broken config is
// worse than refusing to start.
func Load() (Result, error) {
	for _, p := range SearchPaths() {
		data, err := os.ReadFile(p) //nolint:gosec // the path comes from the user's own environment
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Result{}, fmt.Errorf("read config %s: %w", p, err)
		}
		res, err := parse(string(data))
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", p, err)
		}
		res.Path = p
		return res, nil
	}
	return Result{}, nil
}

// parse decodes config text. Split out from Load so it can be tested without
// a filesystem.
func parse(text string) (Result, error) {
	var cfg Config
	md, err := toml.Decode(text, &cfg)
	if err != nil {
		return Result{}, err
	}

	var warnings []string
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, 0, len(undecoded))
		for _, k := range undecoded {
			keys = append(keys, k.String())
		}
		sort.Strings(keys)
		warnings = append(warnings,
			fmt.Sprintf("unknown config key(s): %s", strings.Join(keys, ", ")))
	}

	if err := cfg.Validate(); err != nil {
		return Result{}, err
	}

	return Result{Config: cfg, Warnings: warnings}, nil
}

// Validate rejects values that are wrong rather than merely unknown. A bad
// enum or an unparseable colour is a mistake the user wants to hear about now,
// not a surprise at render time.
func (c Config) Validate() error {
	if u := c.Defaults.Units; u != nil {
		switch *u {
		case "iec", "si", "bytes":
		default:
			return fmt.Errorf("defaults.units = %q: want iec, si or bytes", *u)
		}
	}
	if col := c.Defaults.Color; col != nil {
		switch *col {
		case "auto", "always", "never":
		default:
			return fmt.Errorf("defaults.color = %q: want auto, always or never", *col)
		}
	}
	if cols := c.Defaults.Columns; len(cols) > 0 {
		// Validated here so a typo names itself at load, rather than
		// surfacing later as a confusing complaint about a flag the user
		// did not pass.
		if _, err := render.ParseColumns(strings.Join(cols, ","), nil); err != nil {
			return fmt.Errorf("defaults.columns: %w", err)
		}
	}
	if s := c.Defaults.Sort; s != nil && *s != "" {
		if _, err := filterexpr.ParseSort(*s); err != nil {
			return fmt.Errorf("defaults.sort: %w", err)
		}
	}
	if e := c.Filters.Expr; e != nil && *e != "" {
		// Validated at load so a broken expression names itself and the file,
		// rather than surfacing as a complaint about a --filter nobody typed.
		if _, err := filterexpr.Parse(*e); err != nil {
			return fmt.Errorf("filters.expr: %w", err)
		}
	}
	if st := c.Defaults.BarStyle; st != nil {
		if _, err := render.ParseBarStyle(*st); err != nil {
			return fmt.Errorf("defaults.bar_style: %w", err)
		}
	}
	if i := c.Defaults.Interval; i != nil {
		if _, err := ParseInterval(*i); err != nil {
			return fmt.Errorf("defaults.interval: %w", err)
		}
	}
	if w := c.Defaults.BarWidth; w != nil {
		if *w < 1 || *w > render.MaxBarWidth {
			return fmt.Errorf("defaults.bar_width = %d: want 1-%d", *w, render.MaxBarWidth)
		}
	}
	if a := c.Defaults.AmbiguousWidth; a != nil {
		if _, err := textwidth.ParsePolicy(*a); err != nil {
			return fmt.Errorf("defaults.ambiguous_width: %w", err)
		}
	}
	if l := c.Defaults.Layout; l != nil {
		if _, err := render.ParseLayout(*l); err != nil {
			return fmt.Errorf("defaults.layout: %w", err)
		}
	}
	if b := c.Defaults.BoxStyle; b != nil {
		if _, err := render.ParseBoxStyle(*b); err != nil {
			return fmt.Errorf("defaults.box_style: %w", err)
		}
	}
	if s := c.Filters.Snapshots; s != nil {
		switch *s {
		case "hide", "show", "only":
		default:
			return fmt.Errorf("filters.snapshots = %q: want hide, show or only", *s)
		}
	}
	if c.Filters.Local != nil && *c.Filters.Local &&
		c.Filters.Remote != nil && *c.Filters.Remote {
		return errors.New("filters.local and filters.remote cannot both be true")
	}

	// Theme names are sorted so a config with several bad themes reports the
	// same one every time.
	names := make([]string, 0, len(c.Themes))
	for name := range c.Themes {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		t := c.Themes[name]
		for role, spec := range map[string]ColorSpec{
			"header": t.Header, "dim": t.Dim, "track": t.Track,
			"low": t.Low, "mid": t.Mid, "high": t.High,
		} {
			if _, err := spec.Parse(); err != nil {
				return fmt.Errorf("theme.%s.%s: %w", name, role, err)
			}
		}
		if err := validateThreshold(name, "mid_at", t.MidAt); err != nil {
			return err
		}
		if err := validateThreshold(name, "high_at", t.HighAt); err != nil {
			return err
		}
		if t.MidAt != nil && t.HighAt != nil && *t.MidAt > *t.HighAt {
			return fmt.Errorf("theme.%s: mid_at (%g) is above high_at (%g)", name, *t.MidAt, *t.HighAt)
		}
	}
	return nil
}

func validateThreshold(theme, role string, v *float64) error {
	if v == nil {
		return nil
	}
	if *v < 0 || *v > 1 {
		return fmt.Errorf("theme.%s.%s = %g: want a fraction between 0 and 1", theme, role, *v)
	}
	return nil
}
