package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Allow the actual SandboxSaveGames root as a game library only.
// Reject accidental selection of its parent or nested folders. Downloads
// and Media must always stay outside the usual game library.
func checkGameOverlap(path string, game bool) error {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" || path == "" {
		return nil
	}
	usual := filepath.Join(local, "WildLifeC", "Saved", "SandboxSaveGames")
	if game && strings.EqualFold(filepath.Clean(path), filepath.Clean(usual)) {
		return nil
	}
	if pathsOverlap(path, usual) || pathsOverlap(usual, path) {
		return errors.New("Choose SandboxSaveGames itself for game content. Keep Downloads and Media outside that folder")
	}
	return nil
}
