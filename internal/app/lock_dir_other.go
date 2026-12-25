//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package app

import "os"

func lockDir(string) (*os.File, error) { return nil, nil }

func unlockDir(*os.File) {}
