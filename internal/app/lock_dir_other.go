//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package app

import "os"

// lockDir only opens the directory at path, which does not keep other processes out.
func lockDir(path string) (*os.File, error) { return os.Open(path) }

func unlockDir(dir *os.File) { _ = dir.Close() }
