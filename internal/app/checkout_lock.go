package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
)

// errDirLocked is the error of lockDir for a directory that is already locked.
var errDirLocked = errors.New("already locked")

// checkoutLock marks a checkout as in use by one command.
type checkoutLock struct {
	// path is the checkout's directory without symlinks. The command must use it for
	// every step, because a symlink could lead to another checkout by then.
	path   string
	action string // what is running, for the status line
	// dir is that directory, open, and locked against other grove processes where the
	// file system can do that. Git commands that change the checkout get it as well.
	dir *os.File
}

// done passes on the result of the command that held the lock and releases it.
func (l *checkoutLock) done(result tea.Msg) tea.Msg {
	return checkoutDoneMsg{lock: l, result: result}
}

// checkoutDoneMsg releases lock and passes on the result of the command that
// held it.
type checkoutDoneMsg struct {
	lock   *checkoutLock
	result tea.Msg
}

// lockCheckout reserves the checkout at path for a pull, a push or a lazygit
// session. These must not overlap: a branch switch during a pull or push makes it
// act on the other branch. If the checkout is in use, also by another grove, or
// cannot be locked, it says so in the status line and returns nil.
//
// The command must end with the message that the lock's done returns for its
// result, which releases the checkout. For lazygit that is after the original
// branch is restored.
func (m *Model) lockCheckout(path, action string) *checkoutLock {
	name := repoBaseName(path)
	path, err := physicalPath(path)
	if err != nil {
		m.statusMsg = fmt.Sprintf("%s cannot be locked: %v", name, err)
		return nil
	}
	for _, lock := range m.locks {
		if sameCheckout(lock.path, path) {
			m.statusMsg = fmt.Sprintf("%s is busy: %s has not finished", name, lock.action)
			return nil
		}
	}
	dir, err := lockDir(path)
	if errors.Is(err, errDirLocked) {
		m.statusMsg = fmt.Sprintf("%s is busy: another grove, or git started by one, is using it", name)
		return nil
	}
	if err != nil {
		m.statusMsg = fmt.Sprintf("%s cannot be locked: %v", name, err)
		return nil
	}
	lock := &checkoutLock{path: path, action: action, dir: dir}
	m.locks = append(m.locks[:len(m.locks):len(m.locks)], lock)
	return lock
}

// physicalPath returns the absolute path without symlinks.
func physicalPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func (m *Model) unlockCheckout(lock *checkoutLock) {
	var held []*checkoutLock
	for _, l := range m.locks {
		if l != lock {
			held = append(held, l)
		}
	}
	m.locks = held
	unlockDir(lock.dir)
}

// sameCheckout reports whether two paths lead to the same directory. A repo can be
// listed by its own path and through a symlink.
func sameCheckout(a, b string) bool {
	if a == b {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}
