//go:build !darwin

package mountinfo

// kernelMountPoint is darwin-only: Linux statfs(2) does not name the mount,
// so there the symlink-resolved path is matched by longest prefix.
func kernelMountPoint(string) (string, bool) { return "", false }
