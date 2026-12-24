//go:build !windows

package main

import (
	"fmt"
	"os"
)

func removeWithSurvivor(remove, keep, want string) error {
	a, e := verifyVersion(remove, want)
	if e != nil {
		return e
	}
	b, e := verifyVersion(keep, want)
	if e != nil {
		return e
	}
	if os.SameFile(a, b) || !sameVersion(remove, a) || !sameVersion(keep, b) {
		return fmt.Errorf("File identity changed. Retained %s and %s", remove, keep)
	}
	return os.Remove(remove)
}
