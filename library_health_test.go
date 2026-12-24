package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryHealthCombined(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	a := wsPut(t, root, "CustomAssets/Copy/Models/test.obj", "o mesh")
	wsPut(t, root, "CustomAssets/Copy/Models/duplicate.obj", "o mesh")
	reviewErr(t, os.MkdirAll(filepath.Join(root, "CustomAssets", "Copy", "Textures"), 0700))
	wsPut(t, root, "Collections/Props/Incomplete.json", `{"MeshPath":"Pack/Models/test.obj","Texture":"Sky/missing.png"}`)
	bad := wsPut(t, root, "Collections/Props/Invalid.json", "{broken")
	s.doScan(s.config)
	snap := s.snapshot()
	r, e := s.checkLibrary(context.Background(), snap, snap.at, wsQuiet)
	reviewErr(t, e)
	if r.Generation != snap.at || r.Links.Checked != 6 || len(r.Links.Issues) != 2 || len(r.Links.Skipped) != 1 || len(r.Pairs) != 1 || r.Pairs[0].Bytes != 12 || r.FolderWarning != "" {
		t.Fatal(r)
	}
	if len(r.Links.consumers["customassets/pack/models/test.obj"]) != 2 {
		t.Fatal(r.Links)
	}
	_, e = s.usedBy("assets:CustomAssets/Pack/Models/test.obj")
	reviewErr(t, e)
	if wsGet(t, bad) != "{broken" || wsGet(t, a) != "o mesh" {
		t.Fatal("check edited files")
	}
	again, e := s.checkLibrary(context.Background(), snap, snap.at, wsQuiet)
	reviewErr(t, e)
	if again.Links.Reused != 5 || len(again.Links.Skipped) != 1 {
		t.Fatal(again)
	}
}

func TestLibraryHealthRejectsStaleAndStopped(t *testing.T) {
	s := fixture(t)
	snap := s.snapshot()
	for _, at := range []string{"", "expired"} {
		if _, err := s.checkLibrary(context.Background(), snap, at, wsQuiet); err == nil {
			t.Fatal("accepted stale request")
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	r, err := s.checkLibrary(ctx, snap, snap.at, func(msg string) {
		if strings.HasPrefix(msg, "Comparing asset") {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || r.Generation != "" {
		t.Fatal(err)
	}
	changed := false
	r, err = s.checkLibrary(context.Background(), snap, snap.at, func(msg string) {
		if !changed && strings.HasPrefix(msg, "Comparing asset") {
			changed = true
			s.doScan(s.config)
		}
	})
	if err == nil || !changed || r.Generation != "" {
		t.Fatal("returned stale report", err)
	}
}

func TestLibraryHealthUnknownAndAbsentFolders(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	// A newly connected library can have saves without CustomAssets.
	reviewErr(t, os.Rename(filepath.Join(root, "CustomAssets"), filepath.Join(root, "Inactive")))
	snap := s.snapshot()
	if _, e := s.checkLibrary(context.Background(), snap, snap.at, wsQuiet); e == nil {
		t.Fatal("reported absent assets on a stale scan")
	}
	s.doScan(s.config)
	snap = s.snapshot()
	r, e := s.checkLibrary(context.Background(), snap, snap.at, wsQuiet)
	reviewErr(t, e)
	if len(r.Links.Issues) != 1 || r.Pairs == nil || len(r.Pairs) != 0 || r.FolderWarning != "" {
		t.Fatal(r)
	}
	// A file in place of an assets directory is not a clean result.
	wsPut(t, root, "CustomAssets", "incorrect")
	r, e = s.checkLibrary(context.Background(), snap, snap.at, wsQuiet)
	reviewErr(t, e)
	if r.FolderWarning == "" || r.Pairs != nil || len(r.Links.Issues) != 1 {
		t.Fatal(r)
	}
}
