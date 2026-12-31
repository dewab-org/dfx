package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/dewab-org/dfx/internal/config"
)

// starterConfig is written by `dfx config init`. Every setting is commented
// out, so the file documents the available keys without changing behaviour
// just by existing.
const starterConfig = `# dfx configuration.
#
# Every setting below is a default that a command-line flag overrides.
# Precedence is flags > this file > dfx's built-in defaults.
#
# Two exceptions worth knowing:
#   * -P ignores this file entirely, so that output meant to be parsed does
#     not depend on anyone's configuration.
#   * --no-config ignores it for one invocation.

[defaults]
# Shipped themes: ansi, none, catppuccin-mocha, catppuccin-latte.
# "ansi" uses the terminal's own 16 colours, so dfx follows your terminal
# theme instead of overriding it.
# theme = "ansi"

# iec (powers of 1024), si (powers of 1000), or bytes.
# units = "iec"

# auto, always or never. NO_COLOR is honoured in auto.
# color = "auto"

# Available: source, type, size, used, avail, use, bar,
#            inodes, iused, ifree, iuse, mount, flags
#
# A bare list replaces the defaults. On the command line, --columns also
# accepts "+name" to add to the defaults and "-name" to remove, as in
#   dfx -o +flags
#   dfx -o -mount,-size
# columns = ["source", "type", "size", "used", "avail", "use", "bar", "mount"]

# inodes  = false
# total   = false

# The usage graph in the "bar" column.
# Styles: blocks, braille, pips, squares, rings, ascii, ascii-dot.
# braille, pips, squares, rings and the ascii styles use only characters
# that every terminal draws one cell wide.
# bar       = true
# bar_style = "blocks"
# bar_width = 10   # counts characters, not terminal cells

# How to measure East-Asian-ambiguous characters (the blocks used by the
# blocks style) when aligning columns. Some terminals draw
# them two cells wide, such as iTerm2 with "Ambiguous characters are double
# width", or CJK locales. auto follows the locale; narrow or wide forces it.
# ambiguous_width = "auto"

# How often --watch re-renders. A Go duration: "2s", "500ms", "1m". The floor
# is 100ms. Has no effect unless --watch is passed.
# interval = "2s"

# The shape of human-readable output: airy (no frame, dim uppercase labels),
# box (the full box-drawing frame), compact (one line per filesystem, no
# header) or group (rows sectioned by device). compact and group have a fixed
# set of columns and ignore the columns setting. -P and --json are unaffected;
# their shape is a contract with whatever parses them.
# layout = "airy"

# The table frame, which only the box layout draws: unicode (box-drawing
# characters) or ascii (+ - |).
# Unset, it is ascii when ambiguous characters are wide and unicode otherwise,
# because every box-drawing character is ambiguous and a wide terminal cannot
# line the unicode frame up.
# box_style = "unicode"

# On macOS, report an APFS container as one row carrying the container's
# real usage, rather than one row per volume. Does not apply to -P or --json.
# collapse = true

# Order by any filter field. Prefix with - for descending, e.g. "-use".
# sort = "mount"

[filters]
# These change which rows appear, not how they look, so they are the settings
# most likely to surprise later. --all overrides them.
# all    = false
# local  = false
# remote = false

# A "no" prefix excludes a type, as in "noautofs".
# fstypes = []

# hide, show or only. Covers APFS and ZFS snapshots.
# snapshots = "hide"

# A filter expression, applied to every run. Same language as --filter:
# comparisons over the column names, combined with & | ! and parens, with
# , as a shell-safe synonym for &. Sizes take k/M/G/T/P or Ki/Mi/Gi/Ti/Pi,
# shares are written 90% or 0.9.
# expr = "local & use > 10%"

# A custom theme. Colours accept #rrggbb, #rgb, a terminal colour name
# (red, bright-black, ...), a 256-colour index 0-255, or "default", each
# optionally prefixed with bold, dim, italic, underline or reverse.
#
# Roles: header, dim, track (the unfilled part of the usage bar), and
# low / mid / high, which colour both the capacity figure and the bar
# according to the mid_at and high_at thresholds.
#
# [theme.mine]
# header  = "bold #cba6f7"
# dim     = "#6c7086"
# track   = "#45475a"
# low     = "#a6e3a1"
# mid     = "#f9e2af"
# high    = "#f38ba8"
# mid_at  = 0.75
# high_at = 0.90
`

func newConfigCommand(stdout, stderr io.Writer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect or create the config file",
		Long: "Inspect or create dfx's config file.\n\n" +
			"With no subcommand, prints the path dfx would read, the same as\n" +
			"'dfx config path'. Use 'show' to print the loaded file and 'init'\n" +
			"to write a commented starter file.",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return configPath(stdout)
		},
	}

	cmd.AddCommand(&cobra.Command{
		Use:           "path",
		Short:         "Print the config file path, and whether it exists",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return configPath(stdout)
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:           "show",
		Short:         "Print the loaded config file",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return configShow(stdout, stderr)
		},
	})

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Write a starter config file",
		Long: "Write a commented starter config file.\n\n" +
			"Refuses to overwrite an existing file unless --force is given.",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	force := initCmd.Flags().Bool("force", false, "overwrite an existing config file")
	initCmd.RunE = func(_ *cobra.Command, _ []string) error {
		return configInit(stdout, *force)
	}
	cmd.AddCommand(initCmd)

	return cmd
}

func configPath(w io.Writer) error {
	paths := config.SearchPaths()
	if len(paths) == 0 {
		return errors.New("cannot determine a config path: no XDG_CONFIG_HOME and no home directory")
	}

	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			_, err := fmt.Fprintln(w, p)
			return err
		}
	}

	// Nothing exists yet, so report where dfx would look first and say so
	// rather than printing a path that implies a file is there.
	//
	// The hint matters: without it this output is a dead end. It tells you a
	// file is missing and leaves you to guess that dfx can write one, which
	// is the wrong half of the answer.
	if _, err := fmt.Fprintf(w, "%s (does not exist)\n", paths[0]); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w, "run 'dfx config init' to write a starter file")
	return err
}

func configShow(stdout, stderr io.Writer) error {
	res, err := config.Load()
	if err != nil {
		return err
	}
	for _, warning := range res.Warnings {
		// A warning that cannot be written is not worth failing the command
		// over; the config itself still loaded.
		_, _ = fmt.Fprintf(stderr, "dfx: %s: %s\n", res.Path, warning)
	}

	if res.Path == "" {
		_, err := fmt.Fprintln(stdout, "no config file; using built-in defaults")
		return err
	}

	data, err := os.ReadFile(res.Path) //nolint:gosec // the path came from the user's own environment
	if err != nil {
		return fmt.Errorf("read config %s: %w", res.Path, err)
	}
	if _, err := fmt.Fprintf(stdout, "# %s\n", res.Path); err != nil {
		return err
	}
	_, err = stdout.Write(data)
	return err
}

func configInit(w io.Writer, force bool) error {
	paths := config.SearchPaths()
	if len(paths) == 0 {
		return errors.New("cannot determine a config path: no XDG_CONFIG_HOME and no home directory")
	}
	path := paths[0]

	if _, err := os.Stat(path); err == nil && !force {
		return fmt.Errorf("%s already exists; pass --force to overwrite it", path)
	}

	// 0o700: the config directory is the user's own, and nothing else needs
	// to traverse it.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(starterConfig), 0o600); err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}

	_, err := fmt.Fprintf(w, "wrote %s\n", path)
	return err
}
