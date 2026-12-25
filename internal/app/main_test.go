package app

import (
	"os"
	"strings"
	"testing"
)

// The git commands of the tests must see only what the tests set up. The caller's
// git variables and config could point them at another repository, config file or
// remote.
func TestMain(m *testing.M) {
	// Windows ignores the case of variable names.
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			if err := os.Unsetenv(name); err != nil {
				panic(err)
			}
		}
	}
	setenv("GIT_CONFIG_NOSYSTEM", "1")
	setenv("GIT_CEILING_DIRECTORIES", os.TempDir()) // which can be inside a checkout
	setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	setenv("XDG_CONFIG_HOME", os.DevNull) // holds the default git/ignore
	// No test of this package may reach another repository.
	setenv("GIT_ALLOW_PROTOCOL", "none")
	os.Exit(m.Run())
}

func setenv(name, value string) {
	if err := os.Setenv(name, value); err != nil {
		panic(err)
	}
}
