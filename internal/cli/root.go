// Package cli defines dfx's command-line interface.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/dewab-org/dfx/internal/config"
	"github.com/dewab-org/dfx/internal/filterexpr"
	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/render"
	"github.com/dewab-org/dfx/internal/textwidth"
	"github.com/dewab-org/dfx/internal/units"
)

// flags holds the parsed command line.
type flags struct {
	human  bool
	si     bool
	kilo   bool
	mega   bool
	giga   bool
	bytes  bool
	inodes bool
	noInos bool

	posix bool
	json  bool
	plain bool

	fsTypes []string
	columns string
	// baseColumns is the config file's column list, kept apart from the
	// --columns flag so a modifier spec can resolve against it. Merging the
	// two would make `-o +type` discard the user's configured list.
	baseColumns string

	all           bool
	local         bool
	remote        bool
	snapshots     bool
	filter        string
	sortBy        string
	onlySnapshots bool
	collapse      bool
	noCollapse    bool
	total         bool

	color string
	theme string

	bar      bool
	noBar    bool
	barStyle string
	barWidth int

	ambiguousWidth string
	boxStyle       string
	layout         string

	watch    bool
	interval time.Duration

	noConfig bool

	// registry resolves theme names. Its zero value serves only the shipped
	// palettes, which is what --no-config and -P get.
	registry render.Registry
}

// NewRootCommand builds the dfx command.
func NewRootCommand(version string, stdout, stderr io.Writer) *cobra.Command {
	cmd, _ := newRootCommand(version, stdout, stderr)
	return cmd
}

// newRootCommand also returns the flag state the command parses into, so that
// tests can assert on config precedence without having to enumerate the
// mounts of whatever machine they run on.
func newRootCommand(version string, stdout, stderr io.Writer) (*cobra.Command, *flags) {
	var f flags

	cmd := &cobra.Command{
		Use:   "dfx [flags] [path...]",
		Short: "Report filesystem usage",
		Long: strings.TrimSpace(`
dfx reports filesystem usage with defaults that hide the noise: on macOS the
APFS system volumes, Recovery and snapshot mounts are omitted, and the volumes
of one APFS container are reported as a single row carrying the container's
real usage.

Given a path, dfx reports the filesystem containing it, even one the default
rules would hide.`),
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.SetOut(stdout)
	cmd.SetErr(stderr)

	// Claim "help" WITHOUT a shorthand before anything else. Cobra's
	// InitDefaultHelpFlag only adds its own -h shorthand if no flag has
	// claimed "h", so declaring help first is what frees -h for
	// human-readable.
	//
	// Do not add a shorthand here. `df -h` printing usage instead of a table
	// is the one bug that makes `alias df=dfx` user-hostile, and there is a
	// regression test asserting it does not happen.
	cmd.PersistentFlags().Bool("help", false, "show help")

	fs := cmd.Flags()

	fs.BoolVarP(&f.human, "human-readable", "h", false, "human-readable sizes, powers of 1024 (default)")
	fs.BoolVarP(&f.si, "si", "H", false, "human-readable sizes, powers of 1000")
	fs.BoolVarP(&f.kilo, "kilo", "k", false, "sizes in 1024-byte blocks")
	fs.BoolVarP(&f.mega, "mega", "m", false, "sizes in 1048576-byte blocks")
	fs.BoolVarP(&f.giga, "giga", "g", false, "sizes in 1073741824-byte blocks")
	fs.BoolVarP(&f.bytes, "bytes", "b", false, "sizes in exact bytes")

	fs.BoolVarP(&f.inodes, "inodes", "i", false, "add inode columns")
	fs.BoolVarP(&f.noInos, "no-inodes", "I", false, "suppress inode columns (accepted for df compatibility; already the default)")

	fs.BoolVarP(&f.posix, "posix", "P", false, "POSIX output: fixed columns, 512-byte blocks, no colour, no container collapsing")
	fs.BoolVar(&f.json, "json", false, "JSON output")
	fs.BoolVar(&f.plain, "plain", false, "no frame and no colour, for plain terminals; the usage bar stays unless --no-bar")

	fs.BoolVarP(&f.watch, "watch", "w", false, "re-render on an interval until interrupted")
	fs.DurationVar(&f.interval, "interval", config.DefaultWatchInterval, "how often --watch re-renders")

	fs.StringSliceVarP(&f.fsTypes, "fstype", "T", nil, `filter by filesystem type; a "no" prefix excludes, as in "noapfs"`)
	fs.StringVarP(&f.columns, "columns", "o", "", "columns to show ("+render.KnownColumns()+")")

	fs.BoolVarP(&f.all, "all", "a", false, "show everything: pseudo filesystems, snapshots, and APFS volumes split out")
	fs.BoolVarP(&f.local, "local", "l", false, "local filesystems only")
	fs.BoolVar(&f.remote, "remote", false, "network filesystems only")
	fs.StringVarP(&f.filter, "filter", "f", "", "filter rows by expression, e.g. 'local & use > 90%'")
	fs.StringVar(&f.sortBy, "sort", "", "sort by a filter field; prefix with - for descending (default mount, ignored by -P)")
	fs.BoolVar(&f.snapshots, "snapshots", false, "include filesystem snapshots (APFS, ZFS)")
	fs.BoolVar(&f.onlySnapshots, "only-snapshots", false, "show only filesystem snapshots")
	fs.BoolVar(&f.collapse, "collapse", false, "merge the volumes of an APFS container into one row (default for human output)")
	fs.BoolVar(&f.noCollapse, "no-collapse", false, "list APFS volumes separately")
	fs.BoolVarP(&f.total, "total", "c", false, "add a grand total row")

	fs.StringVar(&f.color, "color", "auto", "when to colour output: auto, always, never")
	fs.StringVar(&f.theme, "theme", render.DefaultTheme, "colour theme ("+render.KnownThemes()+", plus any defined in the config file)")
	fs.BoolVar(&f.noConfig, "no-config", false, "ignore the config file ("+config.EnvConfigPath+" and ~/.config/dfx/config.toml)")

	fs.BoolVar(&f.bar, "bar", false, "show the usage graph (default)")
	fs.BoolVar(&f.noBar, "no-bar", false, "hide the usage graph")
	fs.StringVar(&f.barStyle, "bar-style", string(render.DefaultBarStyle), "usage graph style ("+render.KnownBarStyles()+")")
	fs.IntVar(&f.barWidth, "bar-width", render.DefaultBarWidth, "usage graph width in characters")
	fs.StringVar(&f.layout, "layout", "",
		"output layout ("+render.KnownLayouts()+")")
	fs.StringVar(&f.boxStyle, "box-style", "",
		"table frame: unicode or ascii (default unicode, or ascii when ambiguous width is wide)")
	fs.StringVar(&f.ambiguousWidth, "ambiguous-width", "auto",
		"width of East-Asian-ambiguous characters: auto (follow locale), narrow or wide")

	showVersion := fs.BoolP("version", "v", false, "print version and exit")

	// Ignored on purpose: the only way this fails is a flag name that does
	// not exist, which TestEveryEnumeratedFlagCompletes catches at test time.
	// Refusing to run dfx over a completion wiring mistake would be worse
	// than completing nothing.
	_ = registerCompletions(cmd)

	cmd.RunE = func(c *cobra.Command, args []string) error {
		if *showVersion {
			_, err := fmt.Fprintf(stdout, "dfx %s\n", version)
			return err
		}
		return runWithConfig(&f, c.Flags(), args, stdout, stderr)
	}

	cmd.AddCommand(newConfigCommand(stdout, stderr))

	return cmd, &f
}

// runWithConfig loads the config file, applies it under the precedence rules,
// and then runs.
//
// -P is deliberately hermetic: it skips the config file entirely. -P exists so
// that other programs can parse dfx's output, and a -P whose column set, units
// or row set depended on the invoking user's config file would not be an
// escape hatch at all. --columns is already ignored for -P and containers are
// never collapsed for it, so this is the same promise extended to config.
func runWithConfig(f *flags, fs *pflag.FlagSet, args []string, stdout, stderr io.Writer) error {
	if !f.noConfig && !f.posix {
		res, err := config.Load()
		if err != nil {
			return err
		}
		for _, w := range res.Warnings {
			// A warning that cannot be written is not worth failing over; the
			// config itself still loaded.
			_, _ = fmt.Fprintf(stderr, "dfx: %s: %s\n", res.Path, w)
		}

		applyConfig(f, fs, res.Config)

		custom, err := res.Config.RenderThemes()
		if err != nil {
			return err
		}
		f.registry = render.NewRegistry(custom)
	}

	if fs.Changed("interval") && !f.watch {
		return fmt.Errorf("--interval has no effect without --watch")
	}
	if f.watch {
		return runWatch(f, args, stdout)
	}
	return run(f, args, stdout)
}

func run(f *flags, args []string, stdout io.Writer) error {

	opts, err := filterOptions(f, args)
	if err != nil {
		return err
	}

	// A path that cannot be resolved is reported and the rest are still
	// shown, as df does; the error is returned at the end so the exit status
	// is non-zero. If no path resolves, nothing is rendered: an empty table,
	// or worse the full listing, would read as an answer.
	var pathErrs []error
	if len(args) > 0 {
		resolved := make([]string, 0, len(args))
		for _, a := range args {
			p, err := mountinfo.ResolvePath(a)
			if err != nil {
				pathErrs = append(pathErrs, err)
				continue
			}
			resolved = append(resolved, p)
		}
		if len(resolved) == 0 {
			return errors.Join(pathErrs...)
		}
		opts.Paths = resolved
	}

	all, err := mountinfo.List()
	if err != nil {
		return err
	}
	mounts := mountinfo.Filter(all, opts)

	if err := output(f, mounts, stdout); err != nil {
		return err
	}
	return errors.Join(pathErrs...)
}

// output draws the selected mounts in the requested output format.
func output(f *flags, mounts []mountinfo.Mount, stdout io.Writer) error {
	formatter := formatterFor(f)

	cols, err := columnsFor(f)
	if err != nil {
		return err
	}

	theme, err := f.registry.Lookup(f.theme)
	if err != nil {
		return err
	}

	barStyle, err := render.ParseBarStyle(f.barStyle)
	if err != nil {
		return err
	}
	if f.barWidth < 1 || f.barWidth > render.MaxBarWidth {
		return fmt.Errorf("--bar-width %d out of range 1-%d", f.barWidth, render.MaxBarWidth)
	}

	ambiguous, err := textwidth.ParsePolicy(f.ambiguousWidth)
	if err != nil {
		return fmt.Errorf("--ambiguous-width: %w", err)
	}

	lay, err := render.ParseLayout(f.layout)
	if err != nil {
		return err
	}
	box, err := render.ParseBoxStyle(f.boxStyle)
	if err != nil {
		return fmt.Errorf("--box-style: %w", err)
	}

	useColor, err := resolveColor(f.color, stdout)
	if err != nil {
		return err
	}

	ropts := render.Options{
		Columns:   cols,
		Formatter: formatter,
		Color:     useColor,
		Theme:     theme,
		Total:     f.total,
		BarStyle:  barStyle,
		BarWidth:  f.barWidth,

		AmbiguousWidth: ambiguous,
		BoxStyle:       box,
		Layout:         lay,
		NoBar:          f.noBar,
	}

	switch {
	case f.json:
		return render.JSON(stdout, mounts)
	case f.posix:
		return render.POSIX(stdout, mounts, ropts)
	case f.plain:
		// --plain forces the frameless layout with color off. The frame and
		// the color are separate concerns, and this used to route on useColor,
		// which conflated them two ways: `--color never` silently dropped the
		// box as well, making --box-style unreachable for anyone who wanted an
		// uncolored frame, and `--color always | cat` lost its color because a
		// pipe is not a terminal.
		//
		// Terminal detection now governs color alone, so the shape of the
		// output never depends on invisible context. A pipe therefore keeps
		// whatever layout was asked for; -P, --json and --plain are the ways
		// to ask for something a program can read, and all three are explicit.
		return render.Plain(stdout, mounts, ropts)
	default:
		return render.Render(stdout, mounts, ropts)
	}
}

// formatterFor resolves the size-unit flags. Later-specified units do not win;
// instead the most explicit one does, which keeps `dfx -h -k` deterministic
// rather than order-dependent.
func formatterFor(f *flags) units.Formatter {
	switch {
	case f.bytes:
		return units.Formatter{Mode: units.Bytes}
	case f.kilo:
		return units.Formatter{Mode: units.Blocks, BlockSize: units.BlockK}
	case f.mega:
		return units.Formatter{Mode: units.Blocks, BlockSize: units.BlockM}
	case f.giga:
		return units.Formatter{Mode: units.Blocks, BlockSize: units.BlockG}
	case f.si:
		return units.Formatter{Mode: units.SI}
	case f.posix:
		// BSD df -P uses 512-byte blocks; -P -k gives 1024, per POSIX. The -k
		// case is caught above.
		return units.Formatter{Mode: units.Blocks, BlockSize: units.BlockPOSIX}
	default:
		// Human-readable is the default, so -h is a no-op that exists to keep
		// `df -h` muscle memory working.
		return units.Formatter{Mode: units.IEC}
	}
}

func filterOptions(f *flags, args []string) (mountinfo.Options, error) {
	if f.local && f.remote {
		return mountinfo.Options{}, fmt.Errorf("--local and --remote are mutually exclusive")
	}
	if f.collapse && f.noCollapse {
		return mountinfo.Options{}, fmt.Errorf("--collapse and --no-collapse are mutually exclusive")
	}
	if f.snapshots && f.onlySnapshots {
		return mountinfo.Options{}, fmt.Errorf("--snapshots and --only-snapshots are mutually exclusive")
	}
	if f.bar && f.noBar {
		return mountinfo.Options{}, fmt.Errorf("--bar and --no-bar are mutually exclusive")
	}

	opts := mountinfo.Options{
		All:        f.all,
		LocalOnly:  f.local,
		RemoteOnly: f.remote,
		Types:      f.fsTypes,
		Paths:      args,
	}

	if f.sortBy != "" && !f.posix {
		compare, err := filterexpr.ParseSort(f.sortBy)
		if err != nil {
			return mountinfo.Options{}, fmt.Errorf("--sort: %w", err)
		}
		opts.Compare = compare
	}

	if f.filter != "" {
		expr, err := filterexpr.Parse(f.filter)
		if err != nil {
			// No "--filter:" prefix here: Parse's message already begins
			// "filter: offset N:", and doubling it reads as a stutter.
			return mountinfo.Options{}, err
		}
		opts.Expr = expr
	}

	switch {
	case f.onlySnapshots:
		opts.Snapshots = mountinfo.SnapshotsOnly
	case f.snapshots:
		opts.Snapshots = mountinfo.SnapshotsShow
	default:
		opts.Snapshots = mountinfo.SnapshotsHide
	}

	// Container collapsing is a human-output convenience. It is suppressed for
	// -P and --json because a collapsed row is not a filesystem: it has no
	// single device node and no parser expects one. --collapse forces it back
	// on if someone really wants it.
	switch {
	case f.collapse:
		yes := true
		opts.Collapse = &yes
	case f.noCollapse, f.posix, f.json:
		no := false
		opts.Collapse = &no
	}

	return opts, nil
}

// columnsFor resolves the column set.
//
// --no-bar and -i are sugar over the default set, so they are applied first
// and --columns is then resolved against the result. That makes
// `dfx -i -o -mount` mean "the usual columns, plus inodes, without the mount
// point", which is what the modifier syntax is for.
//
// An explicit --columns list replaces everything, sugar flags included:
// explicit means explicit.
func columnsFor(f *flags) ([]render.Column, error) {
	// A configured column list is the base that modifiers resolve against,
	// because it is what the user considers their default table. Folding it
	// into f.columns instead would mean `-o +type` silently reverted to the
	// shipped defaults, since a flag overwrites the string wholesale.
	start := render.DefaultColumns
	if f.baseColumns != "" {
		parsed, err := render.ParseColumns(f.baseColumns, nil)
		if err != nil {
			return nil, fmt.Errorf("config columns: %w", err)
		}
		start = parsed
	}

	base := make([]render.Column, 0, len(start)+len(render.InodeColumns))
	for _, c := range start {
		if c == render.ColBar && f.noBar {
			continue
		}
		base = append(base, c)
	}
	if f.inodes && !f.noInos {
		base = append(base, render.InodeColumns...)
	}

	if f.columns != "" {
		return render.ParseColumns(f.columns, base)
	}
	return base, nil
}

func containsColumn(cols []render.Column, want render.Column) bool {
	for _, c := range cols {
		if c == want {
			return true
		}
	}
	return false
}

// colorModes are the --color values dfx advertises, and the single source for
// both the error message and shell completion.
//
// resolveColor also accepts no/false and yes/true, which are deliberately not
// advertised: three names are easier to hold than nine, and the synonyms exist
// only so that a value carried over from another tool keeps working.
var colorModes = []string{"auto", "always", "never"}

// resolveColor decides whether to emit ANSI escapes.
//
// NO_COLOR is honoured because it costs nothing and every tool should.
func resolveColor(when string, out io.Writer) (bool, error) {
	switch strings.ToLower(when) {
	case "never", "no", "false":
		return false, nil
	case "always", "yes", "true":
		return true, nil
	case "auto", "":
		if _, ok := os.LookupEnv("NO_COLOR"); ok {
			return false, nil
		}
		return isTerminal(out), nil
	default:
		return false, fmt.Errorf("invalid --color %q: want %s", when, strings.Join(colorModes, ", "))
	}
}

// isTerminal reports whether out is a terminal, so the renderer choice and the
// color choice can be made independently of one another.
func isTerminal(out io.Writer) bool {
	f, ok := out.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}
