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
	ColInodes   Column = "inodes"
	ColIUsed    Column = "iused"
	ColIFree    Column = "ifree"
	ColICap     Column = "iuse"
	ColMount    Column = "mount"
	ColFlags    Column = "flags"
)

// DefaultColumns is the layout for ordinary output: what is mounted, how big
// it is, how full, and where. Inode columns are omitted because APFS and
// network filesystems mostly report nonsense for them and they push the
// useful columns off narrow terminals; -i adds them back.
var DefaultColumns = []Column{
	ColSource, ColSize, ColUsed, ColAvail, ColCapacity, ColMount,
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
	ColAvail: true, ColCapacity: true, ColInodes: true, ColIUsed: true,
	ColIFree: true, ColICap: true, ColMount: true, ColFlags: true,
}

// ParseColumns resolves a comma-separated column list.
func ParseColumns(spec string) ([]Column, error) {
	parts := strings.Split(spec, ",")
	cols := make([]Column, 0, len(parts))
	for _, p := range parts {
		name := Column(strings.ToLower(strings.TrimSpace(p)))
		if name == "" {
			continue
		}
		if !columnNames[name] {
			return nil, fmt.Errorf("unknown column %q (known: %s)", name, KnownColumns())
		}
		cols = append(cols, name)
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("no columns selected")
	}
	return cols, nil
}

// KnownColumns lists the column names for help and error messages, in display
// order rather than map order so the output is stable.
func KnownColumns() string {
	all := []Column{
		ColSource, ColType, ColSize, ColUsed, ColAvail, ColCapacity,
		ColInodes, ColIUsed, ColIFree, ColICap, ColMount, ColFlags,
	}
	names := make([]string, len(all))
	for i, c := range all {
		names[i] = string(c)
	}
	return strings.Join(names, ", ")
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
func Cell(m mountinfo.Mount, c Column, f units.Formatter) string {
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
	return false
}
