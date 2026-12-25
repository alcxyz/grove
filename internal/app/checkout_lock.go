package app

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

// checkoutLock marks a checkout as in use by one command.
type checkoutLock struct {
	path   string
	action string // what is running, for the status line
}

// checkoutDoneMsg releases lock and passes on the result of the command that
// held it.
type checkoutDoneMsg struct {
	lock   *checkoutLock
	result tea.Msg
}

// lockCheckout reserves the checkout at path for a pull, a push or a lazygit
// session. These must not overlap: a branch switch during a pull or push makes it
// act on the other branch. If the checkout is in use, it says so in the status
// line and returns false.
//
// The command must end with the message that done returns for its result, which
// releases the checkout. For lazygit that is after the original branch is
// restored.
func (m *Model) lockCheckout(path, action string) (done func(tea.Msg) tea.Msg, ok bool) {
	for _, lock := range m.locks {
		if sameCheckout(lock.path, path) {
			m.statusMsg = fmt.Sprintf("%s is busy: %s has not finished", repoBaseName(path), lock.action)
			return nil, false
		}
	}
	lock := &checkoutLock{path: path, action: action}
	m.locks = append(m.locks[:len(m.locks):len(m.locks)], lock)
	return func(result tea.Msg) tea.Msg {
		return checkoutDoneMsg{lock: lock, result: result}
	}, true
}

func (m *Model) unlockCheckout(lock *checkoutLock) {
	var held []*checkoutLock
	for _, l := range m.locks {
		if l != lock {
			held = append(held, l)
		}
	}
	m.locks = held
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
