//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package app

import (
	"os"
	"strings"
	"syscall"
	"testing"

	gitpkg "github.com/alcxyz/grove/internal/git"
)

// Without file locks, as on NFS, a command must still notice that the directory of
// its checkout was replaced.
func TestLockDirWithoutFileLocksStillIdentifiesTheDirectory(t *testing.T) {
	flock = func(int, int) error { return syscall.EBADF }
	t.Cleanup(func() { flock = syscall.Flock })

	path := lockTestModel(t).repos[0].Path
	dir, err := lockDir(path)
	if err != nil || dir == nil {
		t.Fatalf("lockDir = %v, %v, want the open directory", dir, err)
	}
	defer unlockDir(dir)
	if err := gitpkg.Checkout(path, "feature", dir); err != nil {
		t.Errorf("checkout in the same directory: %v", err)
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(path, os.DirFS(path+".old")); err != nil {
		t.Fatal(err)
	}
	if err := gitpkg.Checkout(path, "main", dir); err == nil || !strings.Contains(err.Error(), "was replaced") {
		t.Errorf("checkout in a replaced directory: %v, want a refusal", err)
	}
	if head := headOf(t, path); !strings.Contains(head, "feature") {
		t.Errorf("the other directory is on %s", head)
	}
}
