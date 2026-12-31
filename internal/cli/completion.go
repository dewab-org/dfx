package cli

import (
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dewab-org/dfx/internal/config"
	"github.com/dewab-org/dfx/internal/filterexpr"
	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/render"
	"github.com/dewab-org/dfx/internal/textwidth"
)

// Shell completion for flag values.
//
// Every candidate list here comes from the same function that builds the
// corresponding error message -- render.LayoutNames feeds both KnownLayouts
// and `--layout <TAB>` -- so a new theme, layout, column or bar style cannot
// show up in one and be missing from the other.
//
// Positional arguments are left to the shell's own file completion, which is
// what they are: dfx takes paths, and any path is valid, not only a mount
// point.

// registerCompletions attaches the value completers. An error here means a
// flag name was misspelled, which is a programming mistake rather than
// something a user can provoke, so the names are checked in a test instead of
// being reported at runtime.
func registerCompletions(cmd *cobra.Command) error {
	fixed := map[string][]string{
		"layout":          render.LayoutNames(),
		"box-style":       render.BoxStyleNames(),
		"bar-style":       render.BarStyleNames(),
		"ambiguous-width": textwidth.PolicyNames(),
		// Not from a render Names() helper because these are the flag's own
		// vocabulary, parsed by resolveColor rather than by a package.
		"color": colorModes,
	}
	for name, values := range fixed {
		vals := values
		if err := cmd.RegisterFlagCompletionFunc(name,
			func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
				return vals, cobra.ShellCompDirectiveNoFileComp
			}); err != nil {
			return err
		}
	}

	for name, fn := range map[string]func(string) ([]string, cobra.ShellCompDirective){
		"theme":   completeTheme,
		"columns": completeColumns,
		"fstype":  completeFSType,
		"filter":  completeFilter,
		"sort":    completeSort,
	} {
		f := fn
		if err := cmd.RegisterFlagCompletionFunc(name,
			func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
				return f(toComplete)
			}); err != nil {
			return err
		}
	}
	return nil
}

func completeSort(toComplete string) ([]string, cobra.ShellCompDirective) {
	var names []string
	sign := ""
	if strings.HasPrefix(toComplete, "-") {
		sign = "-"
	}
	for _, name := range filterexpr.FieldNames() {
		if strings.HasPrefix(sign+name, toComplete) {
			names = append(names, sign+name)
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// completeTheme offers the built-in themes plus any the config file defines.
// The flag's help text promises "plus any defined in the config file", and a
// completion that stopped at the built-ins would quietly contradict it.
//
// The config is loaded here because completion runs instead of RunE, not
// after it, so nothing has read the file yet. A config that fails to load
// yields the built-ins alone: refusing to complete because of an unrelated
// syntax error elsewhere in the file would be worse than completing less.
func completeTheme(toComplete string) ([]string, cobra.ShellCompDirective) {
	names := render.ThemeNames()
	if res, err := config.Load(); err == nil {
		for name := range res.Config.Themes {
			names = append(names, name)
		}
		sort.Strings(names)
	}
	return matching(names, toComplete), cobra.ShellCompDirectiveNoFileComp
}

// completeColumns completes one element of the comma-separated list, keeping
// any + or - that selects an addition or a removal rather than a replacement.
func completeColumns(toComplete string) ([]string, cobra.ShellCompDirective) {
	head, last := splitList(toComplete)
	sign := ""
	if last != "" && (last[0] == '+' || last[0] == '-') {
		sign, last = last[:1], last[1:]
	}

	var out []string
	for _, n := range render.ColumnNames() {
		if strings.HasPrefix(n, last) {
			out = append(out, head+sign+n)
		}
	}
	// NoSpace so a comma can follow immediately: the list is usually more
	// than one column, and a space would end the word.
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveNoSpace
}

// completeFSType offers the filesystem types actually mounted on this
// machine, which is more useful than a fixed list of every type that exists:
// the point of -T is to narrow what dfx just printed.
//
// The "no" prefix that excludes a type is offered only once the word begins
// with an n. Offering every type twice would double a list whose whole value
// is being short.
func completeFSType(toComplete string) ([]string, cobra.ShellCompDirective) {
	head, last := splitList(toComplete)

	// Unfiltered on purpose: -T is for narrowing the full set, so the
	// pseudo-filesystems the default view hides still belong in the offer.
	mounts, err := mountinfo.List()
	if err != nil {
		// Nothing to offer, but still no filenames: a filesystem type is
		// never a path, so file completion here is only ever noise.
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	seen := map[string]bool{}
	var types []string
	for _, m := range mounts {
		if m.FSType != "" && !seen[m.FSType] {
			seen[m.FSType] = true
			types = append(types, m.FSType)
		}
	}
	sort.Strings(types)

	var out []string
	for _, t := range types {
		if strings.HasPrefix(t, last) {
			out = append(out, head+t)
		}
		if strings.HasPrefix(last, "n") && strings.HasPrefix("no"+t, last) {
			out = append(out, head+"no"+t)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveNoSpace
}

// completeFilter offers field names where the expression expects one.
//
// The heuristic is deliberately narrow: a field is offered only when the word
// being typed sits at the start of the expression or straight after a
// boolean operator, a parenthesis or a negation. Anywhere else a value is
// expected -- `use > 9` -- and a list of field names would be wrong. It is
// better to complete nothing than to complete something that cannot parse.
func completeFilter(toComplete string) ([]string, cobra.ShellCompDirective) {
	i := strings.LastIndexAny(toComplete, "&|(!,")
	head, last := "", toComplete
	if i >= 0 {
		head, last = toComplete[:i+1], toComplete[i+1:]
	}

	// Leading space is part of the separator, not the word.
	trimmed := strings.TrimLeft(last, " ")
	head += last[:len(last)-len(trimmed)]
	last = trimmed

	// A word that already holds an operator or a space is past the field.
	if last != "" && strings.ContainsAny(last, " <>=!~%") {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var out []string
	for _, n := range filterexpr.FieldNames() {
		if strings.HasPrefix(n, last) {
			out = append(out, head+n)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveNoSpace
}

// splitList divides a comma-separated value into everything already settled
// and the element being typed. The head keeps its trailing comma, because the
// shell replaces the whole word and the finished elements have to come back
// unchanged.
func splitList(s string) (head, last string) {
	if i := strings.LastIndex(s, ","); i >= 0 {
		return s[:i+1], s[i+1:]
	}
	return "", s
}

func matching(names []string, prefix string) []string {
	var out []string
	for _, n := range names {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	return out
}
