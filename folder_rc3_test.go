package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFolderRC3StaleMove(t *testing.T) {
	for _, reason := range []string{"rescan", "replaced parent", "saved cover", "same name"} {
		t.Run(reason, func(t *testing.T) {
			s := fixture(t)
			root := s.config.Library
			p, err := s.folderChangeContext(context.Background(), "collections", "Collections/Characters", "Collections/Props", "foldermove", nil)
			requireNil(t, err)
			parent := filepath.Join(root, "Collections/Props")
			switch reason {
			case "rescan":
				s.doScan(s.config)
			case "replaced parent":
				requireNil(t, os.Rename(parent, parent+" old"))
				requireNil(t, os.MkdirAll(parent, 0700))
			case "saved cover":
				s.config.Covers[s.coverKey("collections", "Collections/Props/Characters")] = "other.png"
			case "same name":
				requireNil(t, os.MkdirAll(filepath.Join(parent, "Characters"), 0700))
			}
			if _, err = s.commit(p.ID); err == nil {
				t.Fatalf("move should stop for %s", reason)
			}
			readSame(t, root, "Collections/Characters/Hero.PNG", "preview bytes")
		})
	}
}

func TestFolderRC3RejectsUnindexedMove(t *testing.T) {
	s := fixture(t)
	requireNil(t, os.MkdirAll(filepath.Join(s.config.Library, "Collections/External"), 0700))
	for _, parent := range []string{"Collections/External", "Collections/Other/../Props", "Collections/Props/"} {
		if _, err := s.folderChangeContext(context.Background(), "collections", "Collections/Characters", parent, "foldermove", nil); err == nil {
			t.Fatalf("invalid parent %q accepted", parent)
		}
	}
}

func TestFolderRC3PreserveLabelsAndCovers(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	from := "Collections/Characters"
	to := "Collections/Props/Characters"
	key := func(f string) string { return s.metaKey("collections", "collections:"+f+"/Hero.json") }
	cover := func(f string) string { return s.coverKey("collections", f) }
	s.config.Covers[cover(from)] = "custom.png"
	s.config.Metadata[key(from)] = Meta{Notes: "original label"}
	p, err := s.folderChangeContext(context.Background(), "collections", from, "Collections/Props", "foldermove", nil)
	requireNil(t, err)
	_, err = s.commit(p.ID)
	requireNil(t, err)
	readSame(t, root, to+"/Hero.PNG", "preview bytes")
	if s.config.Covers[cover(to)] != "custom.png" || s.config.Metadata[key(to)].Notes != "original label" {
		t.Fatal("cover or labels lost during move")
	}
	s.config.Covers[cover(from)] = "replacement.png"
	if err = s.undo(p.ID); err == nil {
		t.Fatal("unexpected overwrite of replacement cover")
	}
	if s.config.Covers[cover(from)] != "replacement.png" {
		t.Fatal("replacement cover changed")
	}
	delete(s.config.Covers, cover(from))
	requireNil(t, s.undo(p.ID))
	readSame(t, root, from+"/Hero.PNG", "preview bytes")
	if s.config.Covers[cover(from)] != "custom.png" || s.config.Metadata[key(from)].Notes != "original label" {
		t.Fatal("cover or labels lost during undo")
	}
}

func TestFolderRC3MoveToTopLevel(t *testing.T) {
	for _, move := range []struct{ kind, parent, from string }{
		{"collections", "Collections", "Collections/Characters/Recent"},
		{"scenes", "MySaves/Showroom", "MySaves/Showroom/Projects/Recent"},
		{"media", "", "Projects/Recent"},
	} {
		t.Run(move.kind, func(t *testing.T) {
			s := fixture(t)
			root := s.root(move.kind)
			put(t, root, move.from+"/.note", []byte("private"))
			s.doScan(s.config)
			p, err := s.folderChangeContext(context.Background(), move.kind, move.from, move.parent, "foldermove", nil)
			requireNil(t, err)
			_, err = s.commit(p.ID)
			requireNil(t, err)
			readSame(t, root, filepath.Join(move.parent, "Recent", ".note"), "private")
			requireNil(t, s.undo(p.ID))
			readSame(t, root, move.from+"/.note", "private")
		})
	}
}
