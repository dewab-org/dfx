package mountinfo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePathMissingIsAnError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does", "not", "exist")
	_, err := ResolvePath(missing)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ResolvePath(%q) error = %v, want ErrNotExist", missing, err)
	}
	// The message names the operand as typed, as df does.
	if !strings.HasPrefix(err.Error(), missing+": ") {
		t.Errorf("error %q does not start with the path", err)
	}
}

func TestResolvePathIsServedByAListedMount(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link with space")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}

	mounts, err := List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, p := range []string{dir, link, "."} {
		got, err := ResolvePath(p)
		if err != nil {
			t.Fatalf("ResolvePath(%q): %v", p, err)
		}
		if !filepath.IsAbs(got) {
			t.Errorf("ResolvePath(%q) = %q, not absolute", p, got)
		}
		if targets := explicitTargets(mounts, []string{got}); len(targets) != 1 {
			t.Errorf("ResolvePath(%q) = %q matches %d mounts, want 1", p, got, len(targets))
		}
	}
}
