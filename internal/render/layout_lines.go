package render

import (
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/textwidth"
)

// The compact and group layouts have a fixed shape, so they share a small row
// model rather than going through grid(): grid is built around a configurable
// column list, and these two deliberately have none.
//
// Both therefore ignore --columns and the config file's columns, in the same
// way and for the same reason that -P does: the shape is the point. A column
// selection is not an error here, it is simply not consulted.
//
// --no-bar is honoured all the same, through Options.NoBar rather than the
// column list. Declining to reshape for a column selection is a documented
// property of these layouts; silently dropping a flag someone typed is just
// a bug. --bar-style and --bar-width are honoured too.

// lineRow is one filesystem, formatted but not yet laid out.
type lineRow struct {
	mount mountinfo.Mount
	pct   string // "75%", or "-" when the filesystem reports nothing
	avail string
	size  string
	bar   string // uncoloured, for measuring
}

func newLineRow(m mountinfo.Mount, opts Options) lineRow {
	return lineRow{
		mount: m,
		pct:   cell(m, ColCapacity, opts.Formatter, opts.barStyle(), opts.barWidth()),
		avail: cell(m, ColAvail, opts.Formatter, opts.barStyle(), opts.barWidth()),
		size:  cell(m, ColSize, opts.Formatter, opts.barStyle(), opts.barWidth()),
		bar:   Bar(m.Capacity(), opts.barStyle(), opts.barWidth()),
	}
}

func newLineRows(mounts []mountinfo.Mount, opts Options) []lineRow {
	rows := make([]lineRow, len(mounts))
	for i, m := range mounts {
		rows[i] = newLineRow(m, opts)
	}
	return rows
}

// lineWidths holds the widest measurement of each aligned field.
type lineWidths struct{ pct, avail, bar, mount int }

func measureLines(rows []lineRow, m textwidth.Measurer) lineWidths {
	var w lineWidths
	for _, r := range rows {
		w.pct = max(w.pct, m.StringWidth(r.pct))
		w.avail = max(w.avail, m.StringWidth(r.avail))
		w.bar = max(w.bar, m.StringWidth(r.bar))
		w.mount = max(w.mount, m.StringWidth(r.mount.MountPoint))
	}
	return w
}

// padColoured aligns text in a field of the given width, with the padding
// outside the colour. Measuring is on the bare text, never the escaped one,
// and keeping the fill outside the escape means a stripped line and a
// coloured one have the same spaces in the same places.
func padColoured(plain, coloured string, width int, right bool, m textwidth.Measurer) string {
	fill := ""
	if n := width - m.StringWidth(plain); n > 0 {
		fill = strings.Repeat(" ", n)
	}
	if right {
		return fill + coloured
	}
	return coloured + fill
}

// pctField is the capacity percentage, right-aligned and coloured by
// threshold. The colour reinforces the figure; it never replaces it.
func pctField(r lineRow, width int, opts Options, m textwidth.Measurer) string {
	text := r.pct
	if opts.Color {
		text = opts.Theme.Cell(ColCapacity, r.mount, text)
	}
	return padColoured(r.pct, text, width, true, m)
}

// barField is the usage bar, padded to width. Filled and track halves take
// separate colours via barCell, exactly as in the grid; they also use
// different glyphs, so the distinction survives --color never.
func barField(r lineRow, width int, opts Options, m textwidth.Measurer) string {
	frac, known := r.mount.Capacity(), r.mount.Used+r.mount.Free > 0
	text := barCell(frac, known, opts.barStyle(), opts.barWidth(), opts.Color, opts.Theme)
	return padColoured(r.bar, text, width, false, m)
}

// Compact writes one line per filesystem and no header:
//
//	10% █▒▒▒▒▒▒▒▒▒   120Gi free  /
//
// Percentage, bar, available space then the mount point. The mount point is
// last because it is the only variable-width field, so it needs no padding
// and the line has nothing to trim. It is the real mount point, not a
// shortened one.
//
// With Options.Total a final "total" line is appended. A total is a
// meaningful single figure here, because every row is a peer in one flat
// list and the sum reads as the last of them.
func Compact(w io.Writer, mounts []mountinfo.Mount, opts Options) error {
	m := opts.measurer()
	all := mounts
	if opts.Total && len(mounts) > 0 {
		all = append(append([]mountinfo.Mount(nil), mounts...), totalMount(mounts))
	}
	rows := newLineRows(all, opts)
	widths := measureLines(rows, m)
	// Four so that 100% fits, and fixed rather than measured so the column
	// does not shift between runs just because nothing is full.
	widths.pct = max(widths.pct, 4)

	for _, r := range rows {
		var b strings.Builder
		b.WriteString(pctField(r, widths.pct, opts, m))
		if !opts.NoBar {
			b.WriteString(" ")
			b.WriteString(barField(r, widths.bar, opts, m))
		}
		b.WriteString("  ")
		b.WriteString(padColoured(r.avail, r.avail, widths.avail, true, m))
		b.WriteString(" free  ")
		b.WriteString(r.mount.MountPoint)
		line := b.String()
		if _, err := fmt.Fprintln(w, trimRightSpace(line)); err != nil {
			return err
		}
	}
	return nil
}

// groupIndent is how far rows sit in from their section's rule.
const groupIndent = 3

// groupMountCap bounds the mount column in the group layout. See Group.
const groupMountCap = 32

// groupRuleWidth is the width a section rule fills to. It is a constant and
// not the terminal width on purpose: dfx never queries the terminal (output
// has to be identical when piped, and the width ioctl has nothing to report
// there), and a fixed 60 fits the 78-column terminal the default layout was
// designed against with room for the indented row to be wider than the rule.
const groupRuleWidth = 60

// deviceName is the heading a mount is grouped under.
//
// A local device node is shown by basename, so /dev/disk3 is "disk3" and
// /dev/mapper/vg-root is "vg-root". Anything else is used whole. A network
// source like //user@host/share has a basename ("share") that would be
// actively misleading, since it drops the host that tells two "share"s
// apart; a pseudo-filesystem source like "tmpfs" or "map auto_home" has no
// path to take a basename of. The rule is "only paths under /dev/ are
// reduced", which is cheap to state and cannot mislabel anything.
func deviceName(source string) string {
	switch {
	case source == "":
		return "unknown"
	case strings.HasPrefix(source, "/dev/") && strings.Trim(source[len("/dev/"):], "/") != "":
		return path.Base(source)
	default:
		return source
	}
}

// groupKey is the heading a mount is grouped under.
//
// The APFS container wins when there is one, because the container is the
// thing the volumes genuinely share and the figure they genuinely share. Its
// device node is not: under --no-collapse the slices of one container come
// through as disk3s1s1, disk3s5 and so on, which grouping by device node
// would scatter into a section each -- and several volumes on one container
// is the case this layout exists for. With collapsing on, a container is
// already one row, so the key simply names it.
//
// Off a container -- hfs, smbfs, a Linux host -- Container is empty and the
// device node is the right key.
func groupKey(m mountinfo.Mount) string {
	if m.Container != "" {
		return m.Container
	}
	return deviceName(m.Source)
}

// Group writes the filesystems in sections keyed by device:
//
//	── disk3 ──────────────────────────
//	   /      █▒▒▒▒▒▒▒▒▒▒▒  10%  120Gi free of 460Gi
//
// Rows keep their input order within a group, and groups appear in the order
// their first row does. Both are held in slices; the lookup map is only ever
// indexed, never ranged over, so output cannot depend on map iteration order.
//
// Options.Total is ignored. A single grand total under a set of device
// sections would sit inside the last section or float unattached, and either
// reads as that device's own figure. A total per group would be one row
// repeated for the common case of one filesystem per device. Use the compact
// layout, or --total with airy or box, for a sum.
func Group(w io.Writer, mounts []mountinfo.Mount, opts Options) error {
	m := opts.measurer()
	rows := newLineRows(mounts, opts)
	widths := measureLines(rows, m)
	// Capped, because the two obvious widths are both wrong. Measured across
	// every row, one outlier pads all of them: `dfx -a --layout group` turns
	// up a 90-character /Volumes/.timemachine/<uuid>/<date>.backup path, and
	// every other row then carries about eighty columns of nothing. Measured
	// within each section, the common case goes ragged instead -- with APFS
	// collapsing on a Mac yields one row per section, so no two bars would
	// start in the same column.
	//
	// So: align on the widest mount point up to the cap, and let anything
	// past it overflow on its own line rather than taxing the rest. The cap
	// leaves the longest row inside the 78 columns the layouts target.
	widths.mount = min(widths.mount, groupMountCap)

	var (
		names  []string
		groups [][]lineRow
		index  = map[string]int{}
	)
	for _, r := range rows {
		name := groupKey(r.mount)
		i, ok := index[name]
		if !ok {
			i = len(names)
			index[name] = i
			names = append(names, name)
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], r)
	}

	for i, name := range names {
		if _, err := fmt.Fprintln(w, groupRule(name, opts, m)); err != nil {
			return err
		}
		for _, r := range groups[i] {
			fields := []string{
				padColoured(r.mount.MountPoint, r.mount.MountPoint, widths.mount, false, m),
			}
			if !opts.NoBar {
				fields = append(fields, barField(r, widths.bar, opts, m))
			}
			fields = append(fields,
				pctField(r, widths.pct, opts, m),
				padColoured(r.avail, r.avail, widths.avail, true, m)+" free of "+r.size,
			)
			line := strings.Repeat(" ", groupIndent) + strings.Join(fields, "  ")
			if _, err := fmt.Fprintln(w, trimRightSpace(line)); err != nil {
				return err
			}
		}
	}
	return nil
}

// groupRule draws "── name ────" out to groupRuleWidth.
//
// The glyph comes from boxStyle(), for the reason documented there: ─ is
// East-Asian Ambiguous, so under a wide policy it draws double width and no
// padding can align it. boxStyle() already falls back to ASCII in that case,
// so the rule becomes "-- name ----" and an explicit --box-style still wins.
func groupRule(name string, opts Options, m textwidth.Measurer) string {
	h := opts.boxStyle().h
	hw := max(m.StringWidth(h), 1)
	lead := strings.Repeat(h, 2) + " " + name + " "
	// At least two glyphs of tail, so a name longer than the rule still
	// reads as a rule rather than a bare label.
	n := max((groupRuleWidth-m.StringWidth(lead))/hw, 2)
	rule := lead + strings.Repeat(h, n)
	if opts.Color {
		rule = opts.Theme.Header(rule)
	}
	return rule
}
