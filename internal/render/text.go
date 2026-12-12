package render

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/textwidth"
	"github.com/dewab-org/dfx/internal/units"
)

// Options controls output.
type Options struct {
	Columns   []Column
	Formatter units.Formatter
	// Color enables ANSI colour. Resolved by the caller from --color and
	// whether stdout is a terminal.
	Color bool
	// Theme supplies the palette when Color is set.
	Theme Theme
	// Total appends a grand-total row.
	Total bool

	// BarStyle and BarWidth configure the usage graph. A BarWidth of zero
	// uses DefaultBarWidth; a negative one omits the bar's content, which is
	// what --no-bar does by dropping the column instead.
	BarStyle BarStyle
	// BarWidth counts glyphs, not cells.
	BarWidth int

	// AmbiguousWidth says how East-Asian-Width Ambiguous characters are
	// measured when aligning columns. The zero value follows the locale.
	AmbiguousWidth textwidth.Policy

	// BoxStyle selects the table frame. Empty derives it from the resolved
	// ambiguous-width policy; see boxStyle.
	BoxStyle BoxStyle
}

// BoxStyle names a table frame glyph set.
type BoxStyle string

// The available frame styles.
const (
	// BoxUnicode draws the frame with box-drawing characters.
	BoxUnicode BoxStyle = "unicode"
	// BoxAscii draws it with + - and |, which are East-Asian Narrow.
	BoxAscii BoxStyle = "ascii"
)

// boxGlyphs is one frame glyph set.
type boxGlyphs struct {
	h, v       string
	tl, tm, tr string
	ml, mm, mr string
	bl, bm, br string
}

var boxStyles = map[BoxStyle]boxGlyphs{
	BoxUnicode: {
		h: "─", v: "│",
		tl: "┌", tm: "┬", tr: "┐",
		ml: "├", mm: "┼", mr: "┤",
		bl: "└", bm: "┴", br: "┘",
	},
	BoxAscii: {
		h: "-", v: "|",
		tl: "+", tm: "+", tr: "+",
		ml: "+", mm: "+", mr: "+",
		bl: "+", bm: "+", br: "+",
	},
}

// ParseBoxStyle resolves a frame style name. The empty string means "not
// chosen" and is returned as such, so the default can follow the width policy.
func ParseBoxStyle(name string) (BoxStyle, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return "", nil
	}
	b := BoxStyle(n)
	if _, ok := boxStyles[b]; !ok {
		return "", fmt.Errorf("unknown box style %q (known: ascii, unicode)", name)
	}
	return b, nil
}

// boxStyle returns the frame glyphs. Unless one was chosen explicitly, the
// default is ascii when ambiguous characters are measured wide and unicode
// otherwise.
//
// Under a wide policy the Unicode frame is known broken rather than merely
// less pretty: every box-drawing variant (light, heavy, double, rounded) is
// East-Asian Ambiguous, so the terminal draws the rules and separators
// double-width and no cell padding can make them line up with the content.
// ASCII + - | are Narrow and align under any policy. An explicit choice still
// wins, including unicode under wide.
func (o Options) boxStyle() boxGlyphs {
	if o.BoxStyle != "" {
		if g, ok := boxStyles[o.BoxStyle]; ok {
			return g
		}
	}
	if o.measurer().Wide() {
		return boxStyles[BoxAscii]
	}
	return boxStyles[BoxUnicode]
}

// measurer returns the width measurer for the configured policy.
func (o Options) measurer() textwidth.Measurer {
	return textwidth.New(o.AmbiguousWidth)
}

// barStyle returns the configured style, falling back to the default so a
// zero-value Options still renders.
func (o Options) barStyle() BarStyle {
	if o.BarStyle == "" {
		return DefaultBarStyle
	}
	return o.BarStyle
}

// barWidth returns the configured width, falling back to the default.
func (o Options) barWidth() int {
	if o.BarWidth == 0 {
		return DefaultBarWidth
	}
	return o.BarWidth
}

// Table writes a boxed, optionally coloured table. This is the default
// human-facing output.
func Table(w io.Writer, mounts []mountinfo.Mount, opts Options) error {
	m := opts.measurer()
	bx := opts.boxStyle()
	rows := buildRows(mounts, opts)
	widths := columnWidths(opts.Columns, rows, opts.Formatter, false, m)

	// Top rule.
	if err := rule(w, widths, bx.h, bx.tl, bx.tm, bx.tr); err != nil {
		return err
	}

	// Header.
	cells := make([]string, len(opts.Columns))
	for i, c := range opts.Columns {
		cells[i] = pad(Header(c, opts.Formatter, false), widths[i], RightAligned(c), m)
		if opts.Color {
			cells[i] = opts.Theme.Header(cells[i])
		}
	}
	if _, err := fmt.Fprintf(w, "%s %s %s\n", bx.v, strings.Join(cells, " "+bx.v+" "), bx.v); err != nil {
		return err
	}

	if err := rule(w, widths, bx.h, bx.ml, bx.mm, bx.mr); err != nil {
		return err
	}

	for _, r := range rows {
		cells := make([]string, len(opts.Columns))
		for i, c := range opts.Columns {
			if c == ColBar {
				// Rendered and coloured in one step, because the filled and
				// unfilled halves take different colours.
				//
				// It is padded like every other cell: an ambiguous-glyph
				// bar changes display width with its fill, so without this
				// the box goes ragged. Padding is measured on the bare
				// glyphs, not the string with its escapes.
				frac, known := r.mount.Capacity(), r.mount.Used+r.mount.Free > 0
				style, width := opts.barStyle(), opts.barWidth()
				text := barCell(frac, known, style, width, opts.Color, opts.Theme)
				if gap := widths[i] - m.StringWidth(Bar(frac, style, width)); gap > 0 {
					text += strings.Repeat(" ", gap)
				}
				cells[i] = text
				continue
			}
			text := pad(r.cells[i], widths[i], RightAligned(c), m)
			if opts.Color {
				text = opts.Theme.Cell(c, r.mount, text)
			}
			cells[i] = text
		}
		if _, err := fmt.Fprintf(w, "%s %s %s\n", bx.v, strings.Join(cells, " "+bx.v+" "), bx.v); err != nil {
			return err
		}
	}

	return rule(w, widths, bx.h, bx.bl, bx.bm, bx.br)
}

// Plain writes space-separated columns with no colour and no box drawing, for
// a terminal that cannot handle them or a human piping to less.
func Plain(w io.Writer, mounts []mountinfo.Mount, opts Options) error {
	m := opts.measurer()
	rows := buildRows(mounts, opts)
	widths := columnWidths(opts.Columns, rows, opts.Formatter, false, m)

	cells := make([]string, len(opts.Columns))
	for i, c := range opts.Columns {
		cells[i] = pad(Header(c, opts.Formatter, false), widths[i], RightAligned(c), m)
	}
	if _, err := fmt.Fprintln(w, strings.TrimRight(strings.Join(cells, "  "), " ")); err != nil {
		return err
	}

	for _, r := range rows {
		for i, c := range opts.Columns {
			cells[i] = pad(r.cells[i], widths[i], RightAligned(c), m)
		}
		if _, err := fmt.Fprintln(w, strings.TrimRight(strings.Join(cells, "  "), " ")); err != nil {
			return err
		}
	}
	return nil
}

// POSIX writes df's -P format: a fixed column set, 512-byte blocks unless
// overridden, single-space separation, no colour and no box drawing.
//
// This is the escape hatch for anything that parses output. It deliberately
// never collapses APFS containers, because a collapsed row is not a
// filesystem: it has no single device node, and no parser expects one.
func POSIX(w io.Writer, mounts []mountinfo.Mount, opts Options) error {
	cols := POSIXColumns
	m := opts.measurer()
	rows := buildRowsWith(mounts, cols, opts)
	widths := columnWidths(cols, rows, opts.Formatter, true, m)

	cells := make([]string, len(cols))
	for i, c := range cols {
		cells[i] = pad(Header(c, opts.Formatter, true), widths[i], RightAligned(c), m)
	}
	if _, err := fmt.Fprintln(w, strings.TrimRight(strings.Join(cells, " "), " ")); err != nil {
		return err
	}

	for _, r := range rows {
		for i, c := range cols {
			cells[i] = pad(r.cells[i], widths[i], RightAligned(c), m)
		}
		if _, err := fmt.Fprintln(w, strings.TrimRight(strings.Join(cells, " "), " ")); err != nil {
			return err
		}
	}
	return nil
}

// jsonMount is the stable JSON shape. Byte counts are exact bytes regardless
// of the display unit flags, because a consumer wants numbers it can compute
// with rather than "460Gi".
type jsonMount struct {
	Source     string `json:"source"`
	MountPoint string `json:"mount_point"`
	FSType     string `json:"fs_type"`

	Total uint64 `json:"total_bytes"`
	Used  uint64 `json:"used_bytes"`
	Free  uint64 `json:"free_bytes"`
	// Capacity is Used/(Used+Free), in [0,1]. Null when the filesystem
	// reports nothing to compute it from.
	Capacity *float64 `json:"capacity,omitempty"`

	InodesTotal *uint64  `json:"inodes_total,omitempty"`
	InodesUsed  *uint64  `json:"inodes_used,omitempty"`
	InodesFree  *uint64  `json:"inodes_free,omitempty"`
	InodeUsage  *float64 `json:"inode_capacity,omitempty"`

	Local    bool `json:"local"`
	Remote   bool `json:"remote"`
	ReadOnly bool `json:"read_only"`
	Root     bool `json:"root"`
	Snapshot bool `json:"snapshot"`

	// Container names the APFS container on macOS, so a consumer can do its
	// own aggregation. Absent elsewhere.
	Container string `json:"container,omitempty"`
	// Folded lists the mount points merged into this row, when collapsing was
	// explicitly requested. Absent otherwise.
	Folded []string `json:"folded,omitempty"`
}

// JSON writes the mount list as a JSON object with a "filesystems" array.
//
// An object rather than a bare array so that fields can be added later
// without breaking consumers.
func JSON(w io.Writer, mounts []mountinfo.Mount) error {
	out := struct {
		Filesystems []jsonMount `json:"filesystems"`
	}{Filesystems: make([]jsonMount, 0, len(mounts))}

	for _, m := range mounts {
		jm := jsonMount{
			Source: m.Source, MountPoint: m.MountPoint, FSType: m.FSType,
			Total: m.Total, Used: m.Used, Free: m.Free,
			Local: m.Local, Remote: m.Remote(), ReadOnly: m.ReadOnly,
			Root: m.Root, Snapshot: m.Snapshot,
			Container: m.Container, Folded: m.Folded,
		}
		if m.Used+m.Free > 0 {
			c := m.Capacity()
			jm.Capacity = &c
		}
		if m.HasInodes() {
			it, iu, ifr := m.InodesTotal, m.InodesUsed, m.InodesFree
			ic := m.InodeCapacity()
			jm.InodesTotal, jm.InodesUsed, jm.InodesFree, jm.InodeUsage = &it, &iu, &ifr, &ic
		}
		out.Filesystems = append(out.Filesystems, jm)
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

type row struct {
	cells []string
	mount mountinfo.Mount
}

func buildRows(mounts []mountinfo.Mount, opts Options) []row {
	return buildRowsWith(mounts, opts.Columns, opts)
}

func buildRowsWith(mounts []mountinfo.Mount, cols []Column, opts Options) []row {
	rows := make([]row, 0, len(mounts)+1)
	for _, m := range mounts {
		cells := make([]string, len(cols))
		for i, c := range cols {
			cells[i] = cell(m, c, opts.Formatter, opts.barStyle(), opts.barWidth())
		}
		rows = append(rows, row{cells: cells, mount: m})
	}
	if opts.Total && len(mounts) > 0 {
		rows = append(rows, totalRow(mounts, cols, opts))
	}
	return rows
}

// totalRow sums the displayed filesystems. Sizes are summed; percentages are
// recomputed from the sums rather than averaged.
func totalRow(mounts []mountinfo.Mount, cols []Column, opts Options) row {
	var sum mountinfo.Mount
	for _, m := range mounts {
		sum.Total += m.Total
		sum.Used += m.Used
		sum.Free += m.Free
	}
	sum.Source = "total"
	sum.MountPoint = "-"
	sum.FSType = "-"

	cells := make([]string, len(cols))
	for i, c := range cols {
		switch c {
		case ColInodes, ColIUsed, ColIFree, ColICap, ColFlags:
			cells[i] = "-"
		default:
			cells[i] = cell(sum, c, opts.Formatter, opts.barStyle(), opts.barWidth())
		}
	}
	return row{cells: cells, mount: sum}
}

func columnWidths(cols []Column, rows []row, f units.Formatter, posix bool, m textwidth.Measurer) []int {
	widths := make([]int, len(cols))
	for i, c := range cols {
		widths[i] = m.StringWidth(Header(c, f, posix))
	}
	for _, r := range rows {
		for i := range cols {
			if n := m.StringWidth(r.cells[i]); n > widths[i] {
				widths[i] = n
			}
		}
	}
	return widths
}

// pad aligns text to width, counting display cells rather than bytes or runes
// so that a mount point with wide or combining characters does not skew the
// columns.
func pad(text string, width int, right bool, m textwidth.Measurer) string {
	n := m.StringWidth(text)
	if n >= width {
		return text
	}
	fill := strings.Repeat(" ", width-n)
	if right {
		return fill + text
	}
	return text + fill
}

func rule(w io.Writer, widths []int, h, left, mid, right string) error {
	parts := make([]string, len(widths))
	for i, n := range widths {
		parts[i] = strings.Repeat(h, n+2)
	}
	_, err := fmt.Fprintf(w, "%s%s%s\n", left, strings.Join(parts, mid), right)
	return err
}
