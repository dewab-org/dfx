//go:build darwin

package mountinfo

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"unsafe"
)

// getattrlist(2) constants from <sys/attr.h>. golang.org/x/sys/unix does not
// wrap getattrlist (checked v0.51.0), so the call is hand-rolled here.
const (
	attrBitMapCount = 5

	attrVolInfo       = 0x80000000
	attrVolSize       = 0x00000004
	attrVolSpaceFree  = 0x00000008
	attrVolSpaceAvail = 0x00000010
	attrVolSpaceUsed  = 0x00800000

	sysGetattrlist = 220
)

// attrList mirrors struct attrlist from <sys/attr.h>.
type attrList struct {
	bitmapCount uint16
	reserved    uint16
	commonAttr  uint32
	volAttr     uint32
	dirAttr     uint32
	fileAttr    uint32
	forkAttr    uint32
}

// volSpace returns the per-volume size, available space and used space for the
// filesystem mounted at path.
//
// This exists because statfs(2) on APFS reports container-wide figures, so
// every volume in a container reports the same usage. Tools built on statfs
// alone (duf, dysk, GNU df) therefore attribute the whole container's usage to
// each of its volumes; macOS df does not, because it asks getattrlist for
// ATTR_VOL_SPACEUSED. See DESIGN.md.
//
// Only the used figure is genuinely per-volume: size and available remain
// container-wide, which is why Mount documents that the three do not sum.
//
// Note on portability: syscall.Syscall6 on darwin routes through libSystem's
// deprecated syscall() shim. If that is ever removed the replacement is a
// //go:cgo_import_dynamic trampoline for getattrlist, which is what
// x/sys/unix does and still needs no cgo.
func volSpace(path string) (size, avail, used uint64, err error) {
	p, err := syscall.BytePtrFromString(path)
	if err != nil {
		return 0, 0, 0, err
	}

	al := attrList{
		bitmapCount: attrBitMapCount,
		volAttr:     attrVolInfo | attrVolSize | attrVolSpaceAvail | attrVolSpaceUsed,
	}

	// 4-byte length prefix plus three 8-byte off_t values; 128 bytes is
	// generous so a short reply is a real error rather than truncation.
	buf := make([]byte, 128)

	//nolint:staticcheck // SA1019: no cgo-free alternative on darwin; see above.
	_, _, errno := syscall.Syscall6(sysGetattrlist,
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&al)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0, 0)
	if errno != 0 {
		return 0, 0, 0, fmt.Errorf("getattrlist %s: %w", path, errno)
	}

	// The reply opens with its own total length, then carries the requested
	// attributes in bitmap order: SIZE, SPACEAVAIL, SPACEUSED.
	const want = 4 + 3*8
	if n := binary.LittleEndian.Uint32(buf[0:4]); n < want {
		return 0, 0, 0, fmt.Errorf("getattrlist %s: short reply %d bytes", path, n)
	}

	size = binary.LittleEndian.Uint64(buf[4:12])
	avail = binary.LittleEndian.Uint64(buf[12:20])
	used = binary.LittleEndian.Uint64(buf[20:28])
	return size, avail, used, nil
}
