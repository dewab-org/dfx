package cli

import (
	"github.com/spf13/pflag"

	"github.com/dewab-org/dfx/internal/config"
)

// applyConfig fills in flag values the user did not set on the command line.
//
// Precedence is flags > config > built-in defaults, and it is implemented by
// asking pflag which flags were actually Changed rather than by comparing
// against zero values. That distinction matters: `dfx --no-collapse` with
// `collapse = true` in config has to keep the flag, and a flag whose value
// happens to equal the default is indistinguishable from an unset one any
// other way.
//
// -P does not come through here at all. See runWithConfig.
func applyConfig(f *flags, fs *pflag.FlagSet, cfg config.Config) {
	set := func(name string) bool { return fs.Changed(name) }

	d := cfg.Defaults
	if d.Theme != nil && !set("theme") {
		f.theme = *d.Theme
	}
	if d.Color != nil && !set("color") {
		f.color = *d.Color
	}
	// Unconditional, unlike every other setting here: the config list is the
	// base rather than a default to be overridden. --columns then either
	// replaces it (a bare list) or modifies it (a +/- spec), which is what
	// columnsFor resolves.
	if len(d.Columns) > 0 {
		f.baseColumns = joinColumns(d.Columns)
	}
	if d.Sort != nil && !set("sort") {
		f.sortBy = *d.Sort
	}
	if d.Inodes != nil && !set("inodes") {
		f.inodes = *d.Inodes
	}
	if d.Total != nil && !set("total") {
		f.total = *d.Total
	}
	if d.Bar != nil && !set("bar") && !set("no-bar") {
		f.bar = *d.Bar
		f.noBar = !*d.Bar
	}
	if d.BarStyle != nil && !set("bar-style") {
		f.barStyle = *d.BarStyle
	}
	if d.BarWidth != nil && !set("bar-width") {
		f.barWidth = *d.BarWidth
	}
	if d.AmbiguousWidth != nil && !set("ambiguous-width") {
		f.ambiguousWidth = *d.AmbiguousWidth
	}
	if d.Interval != nil && !set("interval") {
		// Already validated at load, so a failure here cannot happen; the
		// value is dropped rather than ignored silently if it ever does,
		// leaving the flag default in place.
		if iv, err := config.ParseInterval(*d.Interval); err == nil {
			f.interval = iv
		}
	}
	if d.Layout != nil && !set("layout") {
		f.layout = *d.Layout
	}
	if d.BoxStyle != nil && !set("box-style") {
		f.boxStyle = *d.BoxStyle
	}
	// Collapsing is an output shape rather than a filter, so a config default
	// for it applies only where the built-in default would: human output.
	// Without this guard, `collapse = true` in config would make --json
	// collapse, contradicting the rule that only an explicit --collapse flag
	// does that. -P never reaches applyConfig at all.
	if d.Collapse != nil && !f.json && !set("collapse") && !set("no-collapse") {
		// The two flags are a pair, so config drives whichever side it means
		// and the mutual-exclusion check still holds.
		f.collapse = *d.Collapse
		f.noCollapse = !*d.Collapse
	}
	if d.Units != nil && !unitFlagSet(fs) {
		switch *d.Units {
		case "iec":
			// The built-in default already; named for completeness so that
			// an explicit `units = "iec"` is not silently a no-op if the
			// default ever changes.
			f.human = true
		case "si":
			f.si = true
		case "bytes":
			f.bytes = true
		}
	}

	ft := cfg.Filters
	if ft.All != nil && !set("all") {
		f.all = *ft.All
	}
	if ft.Local != nil && !set("local") {
		f.local = *ft.Local
	}
	if ft.Remote != nil && !set("remote") {
		f.remote = *ft.Remote
	}
	if len(ft.FSTypes) > 0 && !set("fstype") {
		f.fsTypes = ft.FSTypes
	}
	if ft.Expr != nil && !set("filter") {
		f.filter = *ft.Expr
	}
	if ft.Snapshots != nil && !set("snapshots") && !set("only-snapshots") {
		switch *ft.Snapshots {
		case "show":
			f.snapshots = true
		case "only":
			f.onlySnapshots = true
		case "hide":
			f.snapshots = false
			f.onlySnapshots = false
		}
	}
}

// unitFlagSet reports whether any size-unit flag was given. The unit flags are
// alternatives to one another, so config must not override any of them once
// the user has picked one.
func unitFlagSet(fs *pflag.FlagSet) bool {
	for _, name := range []string{"human-readable", "si", "kilo", "mega", "giga", "bytes", "posix"} {
		if fs.Changed(name) {
			return true
		}
	}
	return false
}

func joinColumns(cols []string) string {
	out := ""
	for i, c := range cols {
		if i > 0 {
			out += ","
		}
		out += c
	}
	return out
}
