// Package cli defines dfx's command-line interface.
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/render"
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

	fsTypes  []string
	showType bool
	columns  string

	all           bool
	local         bool
	remote        bool
	snapshots     bool
	onlySnapshots bool
	collapse      bool
	noCollapse    bool
	total         bool

	color string
	theme string
}

// NewRootCommand builds the dfx command.
func NewRootCommand(version string, stdout, stderr io.Writer) *cobra.Command {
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
	fs.BoolVar(&f.plain, "plain", false, "plain columns, no colour or box drawing")

	fs.StringSliceVarP(&f.fsTypes, "fstype", "T", nil, `filter by filesystem type; a "no" prefix excludes, as in "noapfs"`)
	fs.BoolVarP(&f.showType, "type", "Y", false, "add the filesystem type column")
	fs.StringVarP(&f.columns, "columns", "o", "", "columns to show ("+render.KnownColumns()+")")

	fs.BoolVarP(&f.all, "all", "a", false, "show everything: pseudo filesystems, snapshots, and APFS volumes split out")
	fs.BoolVarP(&f.local, "local", "l", false, "local filesystems only")
	fs.BoolVar(&f.remote, "remote", false, "network filesystems only")
	fs.BoolVar(&f.snapshots, "snapshots", false, "include filesystem snapshots (APFS, ZFS)")
	fs.BoolVar(&f.onlySnapshots, "only-snapshots", false, "show only filesystem snapshots")
	fs.BoolVar(&f.collapse, "collapse", false, "merge the volumes of an APFS container into one row (default for human output)")
	fs.BoolVar(&f.noCollapse, "no-collapse", false, "list APFS volumes separately")
	fs.BoolVarP(&f.total, "total", "c", false, "add a grand total row")

	fs.StringVar(&f.color, "color", "auto", "when to colour output: auto, always, never")
	fs.StringVar(&f.theme, "theme", render.DefaultTheme, "colour theme ("+render.KnownThemes()+")")

	showVersion := fs.BoolP("version", "v", false, "print version and exit")

	cmd.RunE = func(_ *cobra.Command, args []string) error {
		if *showVersion {
			_, err := fmt.Fprintf(stdout, "dfx %s\n", version)
			return err
		}
		return run(&f, args, stdout)
	}

	return cmd
}

func run(f *flags, args []string, stdout io.Writer) error {
	formatter := formatterFor(f)

	opts, err := filterOptions(f, args)
	if err != nil {
		return err
	}

	all, err := mountinfo.List()
	if err != nil {
		return err
	}
	mounts := mountinfo.Filter(all, opts)

	cols, err := columnsFor(f)
	if err != nil {
		return err
	}

	theme, err := render.LookupTheme(f.theme)
	if err != nil {
		return err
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
	}

	switch {
	case f.json:
		return render.JSON(stdout, mounts)
	case f.posix:
		return render.POSIX(stdout, mounts, ropts)
	case f.plain || !useColor:
		return render.Plain(stdout, mounts, ropts)
	default:
		return render.Table(stdout, mounts, ropts)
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

	opts := mountinfo.Options{
		All:        f.all,
		LocalOnly:  f.local,
		RemoteOnly: f.remote,
		Types:      f.fsTypes,
		Paths:      args,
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

func columnsFor(f *flags) ([]render.Column, error) {
	if f.columns != "" {
		return render.ParseColumns(f.columns)
	}

	cols := make([]render.Column, 0, len(render.DefaultColumns)+len(render.InodeColumns)+1)
	cols = append(cols, render.DefaultColumns...)

	if f.showType {
		// After the source, where df -Y puts it.
		withType := []render.Column{cols[0], render.ColType}
		cols = append(withType, cols[1:]...)
	}
	if f.inodes && !f.noInos {
		cols = append(cols, render.InodeColumns...)
	}
	return cols, nil
}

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
		f, ok := out.(*os.File)
		if !ok {
			return false, nil
		}
		return term.IsTerminal(int(f.Fd())), nil
	default:
		return false, fmt.Errorf("invalid --color %q: want auto, always or never", when)
	}
}
