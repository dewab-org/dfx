package mountinfo

import "strings"

// This file holds the /proc/self/mountinfo parser. It carries no build tag on
// purpose: the syscall side of Linux enumeration cannot run on macOS, but this
// parsing is the fiddliest code in the package — variable-length optional
// fields and octal escapes — and it is pure, so it is kept testable from any
// platform. Development happens on macOS; the Linux hosts are where it has to
// be right.

// ParseMountinfoLine parses one /proc/self/mountinfo record. The format is
//
//	ID PARENT MAJ:MIN ROOT MOUNTPOINT OPTIONS [OPTIONAL...] - FSTYPE SOURCE SUPEROPTS
//
// The optional fields vary in number and are terminated by a lone "-", so the
// separator has to be located rather than assumed at a fixed index. It returns
// the mount, its root field (used to recognise bind mounts), and whether the
// line parsed at all.
//
// Size figures are left zero; the caller fills them in from statfs.
func ParseMountinfoLine(line string) (m Mount, root string, ok bool) {
	fields := strings.Fields(line)
	// ID PARENT MAJ:MIN ROOT MOUNTPOINT OPTIONS - FSTYPE SOURCE SUPEROPTS.
	if len(fields) < 10 {
		return Mount{}, "", false
	}

	sep := -1
	for i, f := range fields {
		if f == "-" {
			sep = i
			break
		}
	}
	// The separator cannot fall inside the six fixed leading fields, and
	// three fields must follow it.
	if sep < 6 || sep+3 > len(fields) {
		return Mount{}, "", false
	}

	root = unescapeOctal(fields[3])
	mountPoint := unescapeOctal(fields[4])
	opts := fields[5]
	fsType := unescapeOctal(fields[sep+1])
	source := unescapeOctal(fields[sep+2])

	m = Mount{
		Source:     source,
		MountPoint: mountPoint,
		FSType:     fsType,
		ReadOnly:   hasOption(opts, "ro"),
		Root:       mountPoint == "/",
		Pseudo:     IsPseudoType(fsType),
		Local:      !isRemoteType(fsType),
		// Linux has no MNT_DONTBROWSE equivalent.
		Hidden: false,
	}
	if fsType == "zfs" {
		m.Snapshot = isZFSSnapshot(source, mountPoint)
	}
	return m, root, true
}

func hasOption(opts, want string) bool {
	for _, o := range strings.Split(opts, ",") {
		if o == want {
			return true
		}
	}
	return false
}

// remoteTypes are network filesystems. Linux does not flag these the way
// MNT_LOCAL does on darwin, so they are recognised by type.
var remoteTypes = map[string]bool{
	"9p": true, "afs": true, "ceph": true, "cifs": true, "fuse.sshfs": true,
	"gfs2": true, "glusterfs": true, "lustre": true, "ncpfs": true,
	"nfs": true, "nfs4": true, "ocfs2": true, "smb2": true, "smb3": true,
	"smbfs": true, "sshfs": true,
}

func isRemoteType(fsType string) bool { return remoteTypes[strings.ToLower(fsType)] }

// unescapeOctal decodes the \040-style escapes the kernel uses in mountinfo
// for space, tab, newline and backslash. Without this a mount point such as
// "/mnt/Time Machine" arrives truncated at the space, because the record is
// split on whitespace.
func unescapeOctal(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, ok := octal3(s[i+1 : i+4]); ok {
				b.WriteByte(v)
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func octal3(s string) (byte, bool) {
	var v int
	for i := 0; i < 3; i++ {
		if s[i] < '0' || s[i] > '7' {
			return 0, false
		}
		v = v*8 + int(s[i]-'0')
	}
	if v > 0xFF {
		return 0, false
	}
	return byte(v), true
}
