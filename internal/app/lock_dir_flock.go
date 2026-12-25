//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package app

import (
	"errors"
	"os"
	"syscall"
)

// lockDir locks the directory at path against other grove processes and reports
// whether one of them holds it. The lock belongs to the open directory it returns.
// A git command that is given that directory keeps the lock until it ends, however
// grove ends. Where the file system has no such locks, dir is nil and only this
// process is protected.
func lockDir(path string) (dir *os.File, busy bool) {
	dir, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = dir.Close()
		return nil, errors.Is(err, syscall.EWOULDBLOCK)
	}
	return dir, false
}

// unlockDir releases the lock also for processes that still have the directory
// open, such as a daemon that git left running.
func unlockDir(dir *os.File) {
	_ = syscall.Flock(int(dir.Fd()), syscall.LOCK_UN)
	_ = dir.Close()
}
