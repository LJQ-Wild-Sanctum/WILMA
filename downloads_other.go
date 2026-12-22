//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

func defaultDownloadsFolder() (string, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(home, "Downloads"), nil
}
