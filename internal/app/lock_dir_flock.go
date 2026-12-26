//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package app

import (
	"errors"
	"os"
	"syscall"
)

var flock = syscall.Flock

// lockDir opens and locks the directory at path against other grove processes. The error is
// errDirLocked if one of them holds it. The lock belongs to the open directory it
// returns. A git command that is given that directory keeps the lock until it ends,
// however grove ends. Where the file system has no such locks, dir is only open, and
// other processes are not kept out.
func lockDir(path string) (dir *os.File, err error) {
	dir, err = os.Open(path)
	if err != nil {
		return nil, err
	}
	err = flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	switch {
	case err == nil:
		return dir, nil
	// NFS reports EBADF, because it needs a file that is open for writing.
	case errors.Is(err, syscall.ENOTSUP), errors.Is(err, syscall.EOPNOTSUPP), errors.Is(err, syscall.ENOSYS),
		errors.Is(err, syscall.EINVAL), errors.Is(err, syscall.EBADF):
		return dir, nil
	case errors.Is(err, syscall.EWOULDBLOCK):
		err = errDirLocked
	}
	_ = dir.Close()
	return nil, err
}

// unlockDir releases the lock also for processes that still have the directory
// open, such as a daemon that git left running.
func unlockDir(dir *os.File) {
	_ = flock(int(dir.Fd()), syscall.LOCK_UN)
	_ = dir.Close()
}
