package mountinfo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// ResolvePath turns a command-line path into the path Filter should match
// against the mount table, the way df(1) does for its operands.
//
// The path must exist: `dfx /nope` is an error, not an empty table or, worse,
// the root filesystem by longest-prefix match. Symlinks are followed, so a
// path reached through a link reports the filesystem the link points into.
//
// On darwin the kernel names the mount directly (statfs' f_mntonname), which
// also sees through firmlinks: /Users lexically sits under / but lives on the
// Data volume, and only the kernel knows that.
func ResolvePath(p string) (string, error) {
	if _, err := os.Stat(p); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			return "", fmt.Errorf("%s: %w", p, pe.Err)
		}
		return "", fmt.Errorf("%s: %w", p, err)
	}

	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}

	if mp, ok := kernelMountPoint(resolved); ok {
		return mp, nil
	}
	return resolved, nil
}
