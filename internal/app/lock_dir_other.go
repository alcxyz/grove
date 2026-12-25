//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package app

import "os"

func lockDir(string) (dir *os.File, busy bool) { return nil, false }

func unlockDir(*os.File) {}
