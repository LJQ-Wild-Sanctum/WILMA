package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRC3GameLocationIsForSavesOnly(t *testing.T) {
	s := fixture(t)
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	p := filepath.Join(local, "WildLifeC", "Saved", "SandboxSaveGames")
	if e := os.MkdirAll(filepath.Join(p, "Collections"), 0700); e != nil {
		t.Fatal(e)
	}
	if !detectGameFolder().Found {
		t.Fatal("usual location was not detected")
	}
	if s.connect("library", p) != nil || s.config.Library != p {
		t.Fatal("could not connect default location")
	}
	if s.connect("media", filepath.Join(p, "Collections")) == nil || s.setInboxFolder(p, false) == nil {
		t.Fatal("connected live subtree")
	}
	if checkGameOverlap(p+" - Copy", true) != nil {
		t.Fatal("blocked separate test copy")
	}
	if checkGameOverlap(filepath.Dir(p), true) == nil || checkGameOverlap(filepath.Join(p, "Collections"), true) == nil || checkGameOverlap(p, false) == nil {
		t.Fatal("accepted overlap")
	}
	alias := filepath.Join(local, "Alias")
	if os.Symlink(p, alias) == nil && s.connect("library", alias) == nil {
		t.Fatal("accepted linked root")
	}
}
