// Package render turns a filtered mount list into output: a boxed table for
// terminals, plain text, POSIX-format text, and JSON.
package render

import (
	"fmt"
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/units"
)

// Column identifies one output column.
type Column string

// The available columns. Names are what the user passes to --columns.
const (
	ColSource   Column = "source"
	ColType     Column = "type"
	ColSize     Column = "size"
	ColUsed     Column = "used"
	ColAvail    Column = "avail"
	ColCapacity Column = "use"
	ColBar      Column = "bar"
	ColInodes   Column = "inodes"
	ColIUsed    Column = "iused"
	ColIFree    Column = "ifree"
	ColICap     Column = "iuse"
	ColMount    Column = "mount"
	ColFlags    Column = "flags"
)

// DefaultColumns is the set for ordinary output: where it is mounted, how big,
// how full, and how much is left.
//
// The mount point comes first because it is what identifies a filesystem to
// the person reading. The device node does not: on macOS /dev/disk3s1s1 says
// nothing a human wanted to know, and for a collapsed APFS container there is
// no single device node to name anyway. --columns +source brings it back.
//
// The filesystem type is likewise not here. It matters when it matters --
// telling an smbfs mount from a local one -- and not otherwise, so it is one
// of the first things to drop from a default that has to fit a terminal.
// --columns +type brings it back.
//
// The bar precedes the percentage so the two read as one statement of how full
// the filesystem is, which is also why the airy layout labels the pair once.
//
// Inode columns are omitted because APFS and network filesystems mostly report
// nonsense for them and they push the useful columns off narrow terminals; -i
// adds them back.
var DefaultColumns = []Column{
	ColMount, ColSize, ColUsed, ColAvail, ColBar, ColCapacity,
}

// InodeColumns are appended by -i.
var InodeColumns = []Column{ColInodes, ColIUsed, ColIFree, ColICap}

// POSIXColumns is the fixed layout for -P, which exists so that parsers have
// something stable to read.
var POSIXColumns = []Column{
	ColSource, ColSize, ColUsed, ColAvail, ColCapacity, ColMount,
}

var columnNames = map[Column]bool{
	ColSource: true, ColType: true, ColSize: true, ColUsed: true,
	ColAvail: true, ColCapacity: true, ColBar: true, ColInodes: true,
	ColIUsed: true, ColIFree: true, ColICap: true, ColMount: true,
	ColFlags: true,
}

// ParseColumns resolves a comma-separated column specification against a base
// set.
//
// Three forms are accepted:
//
//	size,use,mount     an explicit set, replacing the base entirely
//	+flags,+type       the base plus these, appended in order
//	-mount,-use        the base without these
//
// The two modification forms may be combined (`-mount,+flags`), but mixing a
// bare name with a modifier is rejected: "size,+flags" could reasonably mean
// either "exactly these two" or "the base plus two", and guessing wrong would
// silently produce the wrong table.
//
// Removing a column the base does not contain is not an error, since the name
// itself is still validated; that keeps `-inodes` harmless in a config shared
// between machines.
func ParseColumns(spec string, base []Column) ([]Column, error) {
	parts := strings.Split(spec, ",")

	var (
		explicit []Column
		add      []Column
		remove   = map[Column]bool{}
		modified bool
	)

	for _, p := range parts {
		tok := strings.ToLower(strings.TrimSpace(p))
		if tok == "" {
			continue
		}

		op := byte(0)
		if tok[0] == '+' || tok[0] == '-' {
			op = tok[0]
			tok = strings.TrimSpace(tok[1:])
			if tok == "" {
				return nil, fmt.Errorf("column modifier %q names no column", string(op))
			}
		}

		name := Column(tok)
		if !columnNames[name] {
			return nil, fmt.Errorf("unknown column %q (known: %s)", name, KnownColumns())
		}

		switch op {
		case '+':
			modified = true
			add = append(add, name)
		case '-':
			modified = true
			remove[name] = true
		default:
			explicit = append(explicit, name)
		}
	}

	if modified && len(explicit) > 0 {
		return nil, fmt.Errorf(
			"cannot mix plain column names with + or - in %q: "+
				"either list the columns you want, or modify the defaults with + and -", spec)
	}

	var cols []Column
	if modified {
		cols = make([]Column, 0, len(base)+len(add))
		for _, c := range base {
			if !remove[c] {
				cols = append(cols, c)
			}
		}
		for _, c := range add {
			if !containsColumn(cols, c) {
				cols = append(cols, c)
			}
		}
	} else {
		cols = explicit
	}

	if len(cols) == 0 {
		return nil, fmt.Errorf("no columns selected by %q", spec)
	}
	return cols, nil
}

func containsColumn(cols []Column, want Column) bool {
	for _, c := range cols {
		if c == want {
			return true
		}
	}
	return false
}

// KnownColumns lists the column names for help and error messages, in display
// order rather than map order so the output is stable.
//
// Each may be prefixed with + or - in a --columns specification.
func KnownColumns() string {
	return strings.Join(ColumnNames(), ", ")
}

// ColumnNames lists every column name. The order is deliberate and not
// sorted: it runs device, type, the size figures, the graph, the inode
// figures, then mount and flags, which is the order they are documented in
// and the order a default row reads in.
func ColumnNames() []string {
	all := []Column{
		ColSource, ColType, ColSize, ColUsed, ColAvail, ColCapacity, ColBar,
		ColInodes, ColIUsed, ColIFree, ColICap, ColMount, ColFlags,
	}
	names := make([]string, len(all))
	for i, c := range all {
		names[i] = string(c)
	}
	return names
}

// Header returns the heading for a column. The POSIX heading for the size
// column names the block size, as df does, so a parser can tell 512-byte
// blocks from 1024-byte ones.
func Header(c Column, f units.Formatter, posix bool) string {
	if posix && c == ColSize {
		size := f.BlockSize
		if size == 0 {
			size = units.BlockK
		}
		return fmt.Sprintf("%d-blocks", size)
	}
	switch c {
	case ColSource:
		return "Filesystem"
	case ColType:
		return "Type"
	case ColSize:
		return "Size"
	case ColUsed:
		return "Used"
	case ColAvail:
		return "Avail"
	case ColCapacity:
		return "Capacity"
	case ColBar:
		// The bar needs no heading; one would only be noise above a graph,
		// and the adjacent Capacity column already names the quantity.
		return ""
	case ColInodes:
		return "Inodes"
	case ColIUsed:
		return "IUsed"
	case ColIFree:
		return "IFree"
	case ColICap:
		return "%IUsed"
	case ColMount:
		return "Mounted on"
	case ColFlags:
		return "Flags"
	}
	return string(c)
}

// Cell renders one column of one mount.
//
// The bar is rendered uncoloured here; Table paints it via barCell, which
// colours the filled and unfilled portions separately.
func Cell(m mountinfo.Mount, c Column, f units.Formatter) string {
	return cell(m, c, f, DefaultBarStyle, DefaultBarWidth)
}

func cell(m mountinfo.Mount, c Column, f units.Formatter, style BarStyle, barWidth int) string {
	switch c {
	case ColSource:
		return m.Source
	case ColType:
		return m.FSType
	case ColSize:
		return f.Format(m.Total)
	case ColUsed:
		return f.Format(m.Used)
	case ColAvail:
		return f.Format(m.Free)
	case ColCapacity:
		return units.Percent(m.Capacity(), m.Used+m.Free > 0)
	case ColBar:
		return Bar(m.Capacity(), style, barWidth)
	case ColInodes:
		return units.Count(m.InodesTotal, m.HasInodes())
	case ColIUsed:
		return units.Count(m.InodesUsed, m.HasInodes())
	case ColIFree:
		return units.Count(m.InodesFree, m.HasInodes())
	case ColICap:
		return units.Percent(m.InodeCapacity(), m.HasInodes())
	case ColMount:
		return m.MountPoint
	case ColFlags:
		return flags(m)
	}
	return ""
}

// flags renders the cheap facts statfs already carries, which is what disk
// technology detection was going to be needed for and costs nothing.
func flags(m mountinfo.Mount) string {
	var out []string
	if m.Remote() {
		out = append(out, "remote")
	} else if m.Local {
		out = append(out, "local")
	}
	if m.ReadOnly {
		out = append(out, "ro")
	}
	if m.Snapshot {
		out = append(out, "snapshot")
	}
	if len(m.Folded) > 1 {
		out = append(out, fmt.Sprintf("%d volumes", len(m.Folded)))
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, ",")
}

// RightAligned reports whether a column holds a quantity, which reads better
// flush right.
func RightAligned(c Column) bool {
	switch c {
	case ColSize, ColUsed, ColAvail, ColCapacity,
		ColInodes, ColIUsed, ColIFree, ColICap:
		return true
	}
	// The bar is fixed width, so alignment never applies to it.
	return false
}
