package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitFolderScan(t *testing.T, s *Studio) {
	t.Helper()
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		s.mu.Lock()
		running := s.scan.Running
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("scan timeout")
}
func TestFolderMoveCarriesWholeTreeAndUndo(t *testing.T) {
	s := fixture(t)
	os.MkdirAll(filepath.Join(s.config.Library, "Collections/Characters/Nested/Empty"), 0700)
	put(t, s.config.Library, "Collections/Characters/Nested/Notes.txt", []byte("unindexed"))
	s.doScan(s.config)
	p, e := s.folderChangeContext(context.Background(), "collections", "Collections/Characters", "Collections/Props", "foldermove", nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	if !existsFold(filepath.Join(s.config.Library, "Collections/Props/Characters/Nested/Empty")) {
		t.Fatal("empty folder lost")
	}
	readSame(t, s.config.Library, "Collections/Props/Characters/Nested/Notes.txt", "unindexed")
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	readSame(t, s.config.Library, "Collections/Characters/Nested/Notes.txt", "unindexed")
}
func TestFolderDeletionRestoreAndPurge(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(map[bool]string{false: "content", true: "empty"}[empty], func(t *testing.T) {
			s := fixture(t)
			from := "Collections/Characters"
			if empty {
				from = "Collections/Empty"
				os.MkdirAll(filepath.Join(s.config.Library, from, "Nested"), 0700)
				s.doScan(s.config)
			}
			p, e := s.folderChangeContext(context.Background(), "collections", from, "", "foldertrash", nil)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = s.commit(p.ID); e != nil {
				t.Fatal(e)
			}
			waitFolderScan(t, s)
			if existsFold(filepath.Join(s.config.Library, from)) {
				t.Fatal("deleted folder still exists")
			}
			if e = s.undo(p.ID); e != nil {
				t.Fatal(e)
			}
			waitFolderScan(t, s)
			if !existsFold(filepath.Join(s.config.Library, from)) {
				t.Fatal("folder not restored")
			}
			p, e = s.folderChangeContext(context.Background(), "collections", from, "", "foldertrash", nil)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = s.commit(p.ID); e != nil {
				t.Fatal(e)
			}
			waitFolderScan(t, s)
			review, e := s.purgePreview([]string{p.ID})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = s.purgeCommit(review.ID); e != nil {
				t.Fatal(e)
			}
			if existsFold(filepath.Join(s.config.Library, filepath.FromSlash(p.FolderMove.To))) {
				t.Fatal("recovery tree not removed")
			}
			if e = s.undo(p.ID); e == nil {
				t.Fatal("purged folder restored")
			}
		})
	}
}
func TestFolderOperationsProtectRootsDescendantsAndChangedBackups(t *testing.T) {
	s := fixture(t)
	for _, c := range []struct{ kind, from, to, action string }{{"collections", "Collections", "", "foldertrash"}, {"assets", "CustomAssets/Pack", "", "foldertrash"}, {"collections", "Collections/Characters", "Collections/Characters/Nested", "foldermove"}, {"scenes", "MySaves/Showroom/Projects", "MySaves/NewWildLifeMap", "foldermove"}, {"scenes", "MySaves/OldWildLifeMap", "", "foldertrash"}} {
		if _, e := s.folderChangeContext(context.Background(), c.kind, c.from, c.to, c.action, nil); e == nil {
			t.Fatal("protected operation accepted", c)
		}
	}
	p, e := s.folderChangeContext(context.Background(), "collections", "Collections/Characters", "", "foldertrash", nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	waitFolderScan(t, s)
	put(t, s.config.Library, p.FolderMove.To+"/Unexpected.txt", []byte("new backup file"))
	if _, e = s.purgePreview([]string{p.ID}); e == nil {
		t.Fatal("changed backup accepted for purge")
	}
	if e = s.undo(p.ID); e == nil {
		t.Fatal("changed backup accepted for restore")
	}
}
