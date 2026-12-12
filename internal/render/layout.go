package render

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
)

// Layout selects the shape of human-readable output: how rows are framed and
// labelled. It does not choose which columns appear; --columns and the config
// file do that.
//
// -P and --json are deliberately outside this: their shape is a contract with
// whatever is parsing them, so no layout may touch it.
type Layout string

// The available layouts.
const (
	// LayoutAiry has no frame. Dim uppercase labels and generous gutters
	// leave the figures as the only loud thing on the line.
	LayoutAiry Layout = "airy"
	// LayoutBox draws the full box-drawing frame.
	LayoutBox Layout = "box"
	// LayoutCompact is one line per filesystem with no header.
	LayoutCompact Layout = "compact"
	// LayoutGroup sections the rows by the device they live on.
	LayoutGroup Layout = "group"
)

// DefaultLayout is airy. The frame costs four columns of width and draws the
// eye to the furniture rather than the numbers, and on an 80-column terminal
// those four columns are the difference between fitting and wrapping.
const DefaultLayout = LayoutAiry

var layoutNames = map[Layout]bool{
	LayoutAiry:    true,
	LayoutBox:     true,
	LayoutCompact: true,
	LayoutGroup:   true,
}

// ParseLayout resolves a layout name. The empty string means "not chosen" and
// is returned as such, so a caller can tell "unset" from an explicit choice.
func ParseLayout(name string) (Layout, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return "", nil
	}
	l := Layout(n)
	if !layoutNames[l] {
		return "", fmt.Errorf("unknown layout %q (known: %s)", name, KnownLayouts())
	}
	return l, nil
}

// KnownLayouts lists the layout names, for help text and error messages.
func KnownLayouts() string {
	return strings.Join(LayoutNames(), ", ")
}

// LayoutNames lists the layouts, sorted.
func LayoutNames() []string {
	names := make([]string, 0, len(layoutNames))
	for l := range layoutNames {
		names = append(names, string(l))
	}
	sort.Strings(names)
	return names
}

// layout returns the configured layout, falling back to the default so a
// zero-value Options still renders.
func (o Options) layout() Layout {
	if o.Layout == "" {
		return DefaultLayout
	}
	return o.Layout
}

// Render writes the human-readable output for the configured layout.
//
// This is the single entry point for human output. -P and --json are reached
// directly through POSIX and JSON, because they are not layouts.
func Render(w io.Writer, mounts []mountinfo.Mount, opts Options) error {
	switch opts.layout() {
	case LayoutBox:
		return Table(w, mounts, opts)
	case LayoutCompact:
		return Compact(w, mounts, opts)
	case LayoutGroup:
		return Group(w, mounts, opts)
	default:
		return Airy(w, mounts, opts)
	}
}

// upperHeaders says whether this layout shouts its labels. The box frame
// already separates the header from the data, so it does not need to; a
// frameless layout does, and dim uppercase is how it gets structure without
// adding furniture.
func (l Layout) upperHeaders() bool {
	return l != LayoutBox
}

// headerText returns the label for a column under this layout.
//
// The one special case is the usage graph. Ordinarily the bar column has no
// header and the percentage carries "Capacity", which reads correctly inside
// a frame where the two cells are visibly separate. Without a frame they read
// as one unit, so the label moves to the bar and the percentage that trails it
// goes unlabelled, as in
//
//	CAPACITY
//	███████▒▒▒  75%
//
// Only when the two are actually adjacent in that order; a user who reorders
// them with --columns gets the ordinary labels, because the combined label
// would then sit over the wrong thing.
func headerText(cols []Column, i int, text string, l Layout) string {
	if l.upperHeaders() {
		if barLabelsCapacity(cols, i) {
			return "CAPACITY"
		}
		if capacityFollowsBar(cols, i) {
			return ""
		}
		return strings.ToUpper(text)
	}
	return text
}

// barLabelsCapacity reports whether the column at i is a bar immediately
// followed by the capacity percentage.
func barLabelsCapacity(cols []Column, i int) bool {
	return cols[i] == ColBar && i+1 < len(cols) && cols[i+1] == ColCapacity
}

// capacityFollowsBar reports whether the column at i is the capacity
// percentage immediately preceded by the bar.
func capacityFollowsBar(cols []Column, i int) bool {
	return cols[i] == ColCapacity && i > 0 && cols[i-1] == ColBar
}
