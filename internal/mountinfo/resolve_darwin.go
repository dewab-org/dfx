//go:build darwin

package mountinfo

import "golang.org/x/sys/unix"

// kernelMountPoint asks the kernel which mount serves path. It is exact where
// a longest-prefix match is not: firmlinks put /Users, /Applications and
// friends on the Data volume although they are lexically under /.
func kernelMountPoint(path string) (string, bool) {
	var s unix.Statfs_t
	if err := unix.Statfs(path, &s); err != nil {
		return "", false
	}
	mp := unix.ByteSliceToString(s.Mntonname[:])
	return mp, mp != ""
}
