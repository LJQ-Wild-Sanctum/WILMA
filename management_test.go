package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func moveResolved(t *testing.T, s *Studio, ids []string, folder string, choices map[string]string) Plan {
	t.Helper()
	j, e := s.startMovePreview(ids, folder, choices)
	if e != nil {
		t.Fatal(e)
	}
	job := awaitJob(t, s, j.ID)
	if job.Status != "complete" {
		t.Fatal(job.Error)
	}
	return job.Result["plan"].(Plan)
}
func readSame(t *testing.T, root, rel, want string) {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if e != nil || string(b) != want {
		t.Fatalf("%s changed or missing: %q %v", rel, b, e)
	}
}
func TestMoveCollisionChoicesAndPairedSuffix(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	id := "collections:Collections/Characters/Hero.json"
	original, _ := os.ReadFile(filepath.Join(root, "Collections/Characters/Hero.json"))
	put(t, root, "Collections/Props/hErO.JsOn", []byte("existing save"))
	put(t, root, "Collections/Props/Hero (2).PNG", []byte("existing orphan preview"))
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Favorite: true, Tags: "keep labels"}
	s.doScan(s.config)
	p := moveResolved(t, s, []string{id}, "Collections/Props", nil)
	if p.Status != "conflicts" || len(p.Conflicts) != 1 || len(p.Steps) != 0 || p.ID != "" || len(s.plans) != 0 {
		t.Fatal("collision was not a read-only choice result", p)
	}
	readSame(t, root, "Collections/Characters/Hero.json", string(original))
	p = moveResolved(t, s, []string{id}, "Collections/Props", map[string]string{id: "keepboth"})
	if p.Status != "planned" || len(p.Steps) != 2 || !strings.HasSuffix(p.Steps[0].Dest, "Hero (3).json") || !strings.HasSuffix(p.Steps[1].Dest, "Hero (3).PNG") {
		t.Fatal("pair did not share the next available name", p)
	}
	if _, e := s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	readSame(t, root, "Collections/Props/Hero (3).json", string(original))
	readSame(t, root, "Collections/Props/Hero (3).PNG", "preview bytes")
	readSame(t, root, "Collections/Props/hErO.JsOn", "existing save")
	readSame(t, root, "Collections/Props/Hero (2).PNG", "existing orphan preview")
	if !s.config.Metadata[s.metaKey("collections", "collections:Collections/Props/Hero (3).json")].Favorite {
		t.Fatal("labels were lost")
	}
	if e := s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	readSame(t, root, "Collections/Characters/Hero.json", string(original))
	readSame(t, root, "Collections/Props/hErO.JsOn", "existing save")
}
func TestMoveSkipAndIncomingSameNames(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	put(t, root, "Collections/Other/Hero.json", []byte("second hero"))
	put(t, root, "Collections/Other/Hero.PNG", []byte("second preview"))
	s.doScan(s.config)
	first, second := "collections:Collections/Characters/Hero.json", "collections:Collections/Other/Hero.json"
	p := moveResolved(t, s, []string{first, second}, "Collections/Props", nil)
	if p.Status != "conflicts" || len(p.Conflicts) != 1 || p.Conflicts[0].ID != second {
		t.Fatal("incoming batch collision was missed", p)
	}
	p = moveResolved(t, s, []string{first, second}, "Collections/Props", map[string]string{second: "skip"})
	if p.Skipped != 1 || len(p.Items) != 1 || len(p.Steps) != 2 {
		t.Fatal("skip decision was not paired", p)
	}
	if _, e := s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	readSame(t, root, "Collections/Other/Hero.json", "second hero")
	readSame(t, root, "Collections/Other/Hero.PNG", "second preview")
}
func TestAllConflictsSkippedAndInvalidChoices(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	put(t, s.config.Library, "Collections/Props/Hero.json", []byte("occupied"))
	p := moveResolved(t, s, []string{id}, "Collections/Props", map[string]string{id: "skip"})
	if p.Status != "noop" || p.Skipped != 1 || p.ID != "" || len(s.plans) != 0 {
		t.Fatal("all-skip created a write plan", p)
	}
	for _, choice := range []map[string]string{{id: "replace"}, {"not selected": "keepboth"}} {
		if _, e := s.startMovePreview([]string{id}, "Collections/Props", choice); e == nil {
			t.Fatal("invalid move resolution accepted")
		}
	}
}
func TestResolvedMoveRechecksPairDestination(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	put(t, s.config.Library, "Collections/Props/Hero.json", []byte("occupied"))
	p := moveResolved(t, s, []string{id}, "Collections/Props", map[string]string{id: "keepboth"})
	put(t, s.config.Library, "Collections/Props/Hero (2).png", []byte("new collision"))
	if _, e := s.commit(p.ID); e == nil {
		t.Fatal("a new paired-thumbnail collision was overwritten")
	}
	readSame(t, s.config.Library, "Collections/Props/Hero (2).png", "new collision")
	readSame(t, s.config.Library, "Collections/Characters/Hero.PNG", "preview bytes")
}
func TestFolderRenameProtectsRootsAndCollisions(t *testing.T) {
	s := fixture(t)
	for _, c := range []struct{ kind, from, name string }{{"collections", "Collections", "Renamed"}, {"collections", "", "Renamed"}, {"scenes", "MySaves", "Renamed"}, {"scenes", "MySaves/Showroom", "Renamed"}, {"scenes", "MySaves/NewWildLifeMap", "Renamed"}, {"scenes", "MySaves/OldWildLifeMap/Folder", "Renamed"}, {"assets", "CustomAssets/Pack", "Renamed"}, {"poses", "CustomPoses", "Renamed"}, {"media", "", "Renamed"}, {"collections", "Collections/../CustomAssets/Pack", "Renamed"}, {"collections", "Collections/Characters", "CON"}, {"collections", "Collections/Characters", "../CustomAssets"}, {"collections", "Collections/Characters", "Props"}} {
		if _, e := s.folderRenameContext(context.Background(), c.kind, c.from, c.name, nil); e == nil {
			t.Fatalf("protected rename accepted: %+v", c)
		}
	}
	if _, e := os.Stat(filepath.Join(s.config.Library, "CustomAssets/Pack/Models/test.obj")); e != nil {
		t.Fatal(e)
	}
}
func TestFolderRenameWholeSubtreeAndUndo(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	put(t, root, "Collections/Characters/Nested/Readme.txt", []byte("unindexed content"))
	os.MkdirAll(filepath.Join(root, "Collections/Characters/Nested/Empty"), 0700)
	id := "collections:Collections/Characters/Hero.json"
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Favorite: true, Tags: "folder labels", Thumbnail: strings.Repeat("a", 32) + ".png"}
	cover := s.coverKey("collections", "Collections/Characters/Nested")
	s.config.Covers[cover] = strings.Repeat("b", 32) + ".png"
	s.doScan(s.config)
	p, e := s.folderRenameContext(context.Background(), "collections", "Collections/Characters", "Cast", nil)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Steps) != 3 {
		t.Fatal("unindexed files were excluded", p)
	}
	counts := s.scan.Counts["collections"]
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	readSame(t, root, "Collections/Cast/Nested/Readme.txt", "unindexed content")
	readSame(t, root, "Collections/Cast/Hero.PNG", "preview bytes")
	if _, e = os.Stat(filepath.Join(root, "Collections/Cast/Nested/Empty")); e != nil {
		t.Fatal("empty subfolder lost", e)
	}
	if s.scan.Running || s.scan.Counts["collections"] != counts {
		t.Fatal("rename required a scan or changed counts")
	}
	it, e := s.get("collections:Collections/Cast/Hero.json")
	if e != nil || it.Preview != "Collections/Cast/Hero.PNG" || !it.Meta.Favorite || it.Thumbnail == "" {
		t.Fatal("live index or item metadata not moved", it, e)
	}
	if s.config.Covers[s.coverKey("collections", "Collections/Cast/Nested")] == "" {
		t.Fatal("folder cover was lost")
	}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.get(id); e != nil {
		t.Fatal("undo did not update index", e)
	}
	readSame(t, root, "Collections/Characters/Nested/Readme.txt", "unindexed content")
	if s.config.Covers[cover] == "" {
		t.Fatal("undo did not restore cover")
	}
}
func TestFolderRenameEmptyScenesAndMedia(t *testing.T) {
	for _, kind := range []string{"collections", "scenes", "media"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture(t)
			root := s.root(kind)
			from := "Empty"
			if kind == "collections" {
				from = "Collections/Empty"
			}
			if kind == "scenes" {
				from = "MySaves/Showroom/Empty"
			}
			os.MkdirAll(filepath.Join(root, filepath.FromSlash(from), "NestedEmpty"), 0700)
			s.doScan(s.config)
			p, e := s.folderRenameContext(context.Background(), kind, from, "NewName", nil)
			if e != nil {
				t.Fatal(e)
			}
			if len(p.Steps) != 0 {
				t.Fatal("not empty")
			}
			if _, e = s.commit(p.ID); e != nil {
				t.Fatal(e)
			}
			if _, e = os.Stat(filepath.Join(root, filepath.FromSlash(p.FolderMove.To), "NestedEmpty")); e != nil {
				t.Fatal(e)
			}
			if e = s.undo(p.ID); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestFolderRenameAndUndoRejectChangedContents(t *testing.T) {
	for _, change := range []string{"added", "same-size edit", "undo edit", "undo occupied"} {
		t.Run(change, func(t *testing.T) {
			s := fixture(t)
			p, e := s.folderRenameContext(context.Background(), "collections", "Collections/Characters", "Cast", nil)
			if e != nil {
				t.Fatal(e)
			}
			if strings.HasPrefix(change, "undo") {
				if _, e = s.commit(p.ID); e != nil {
					t.Fatal(e)
				}
				if change == "undo edit" {
					put(t, s.config.Library, "Collections/Cast/Hero.json", []byte("edited save"))
				} else {
					os.MkdirAll(filepath.Join(s.config.Library, "Collections/Characters"), 0700)
				}
				if e = s.undo(p.ID); e == nil {
					t.Fatal("unsafe undo succeeded")
				}
				if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Cast/Hero.json")); e != nil {
					t.Fatal("changed file lost", e)
				}
				return
			}
			if change == "added" {
				put(t, s.config.Library, "Collections/Characters/Added.txt", []byte("new file"))
			} else {
				path := filepath.Join(s.config.Library, "Collections/Characters/Hero.json")
				info, _ := os.Stat(path)
				b, _ := os.ReadFile(path)
				b[0] = 'x'
				os.WriteFile(path, b, 0600)
				os.Chtimes(path, info.ModTime(), info.ModTime())
			}
			if _, e = s.commit(p.ID); e == nil {
				t.Fatal("changed folder was renamed")
			}
			if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Characters/Hero.json")); e != nil {
				t.Fatal("source folder lost", e)
			}
		})
	}
}
func TestFolderRenameRejectsLinks(t *testing.T) {
	s := fixture(t)
	target := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(target, []byte("outside"), 0600)
	if e := os.Symlink(target, filepath.Join(s.config.Library, "Collections/Characters/linked.txt")); e != nil {
		t.Skip(e)
	}
	if _, e := s.folderRenameContext(context.Background(), "collections", "Collections/Characters", "Cast", nil); e == nil {
		t.Fatal("folder containing link was accepted")
	}
	readSame(t, filepath.Dir(target), "outside.txt", "outside")
}
func TestFolderRenamePreviewCancellationAndStaleLabels(t *testing.T) {
	for _, change := range []string{"cancel", "labels"} {
		t.Run(change, func(t *testing.T) {
			s := fixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			changed := false
			_, e := s.folderRenameContext(ctx, "collections", "Collections/Characters", "Cast", func(int, int, string) error {
				if !changed {
					changed = true
					if change == "cancel" {
						cancel()
					} else {
						s.mu.Lock()
						s.config.Metadata[s.metaKey("collections", "collections:Collections/Characters/Hero.json")] = Meta{Notes: "new label"}
						s.mu.Unlock()
					}
				}
				return ctx.Err()
			})
			if e == nil || len(s.plans) != 0 {
				t.Fatal("cancelled or stale preview published")
			}
			if change == "cancel" && !errors.Is(e, context.Canceled) {
				t.Fatal("cancel not propagated", e)
			}
		})
	}
}
func TestInterruptedFolderRenameRecoversWholeFolder(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Notes: "original labels"}
	s.config.Covers[s.coverKey("collections", "Collections/Characters")] = strings.Repeat("a", 32) + ".png"
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	p, e := s.folderRenameContext(context.Background(), "collections", "Collections/Characters", "Cast", nil)
	if e != nil {
		t.Fatal(e)
	}
	p.Status = "applying"
	if e = s.journal(p); e != nil {
		t.Fatal(e)
	}
	if e = renameDirectoryNoReplace(filepath.Join(s.config.Library, "Collections/Characters"), filepath.Join(s.config.Library, "Collections/Cast")); e != nil {
		t.Fatal(e)
	}
	for k := range p.MetaBefore {
		delete(s.config.Metadata, k)
	}
	for k, v := range p.MetaAfter {
		s.config.Metadata[k] = v
	}
	for k := range p.CoversBefore {
		delete(s.config.Covers, k)
	}
	for k, v := range p.CoversAfter {
		s.config.Covers[k] = v
	}
	s.save()
	recovered, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Characters/Hero.json")); e != nil {
		t.Fatal("interrupted folder rename not restored", e)
	}
	if recovered.config.Metadata[recovered.metaKey("collections", id)].Notes != "original labels" || recovered.config.Covers[recovered.coverKey("collections", "Collections/Characters")] == "" {
		t.Fatal("recovery labels or covers lost")
	}
	if rows := recovered.history(); len(rows) != 1 || rows[0].Status != "rolled back" {
		t.Fatal("recovery journal incorrect", rows)
	}
}
func TestDirectoryRenameNeverReplacesExistingFolder(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "Source"), filepath.Join(root, "Existing")
	os.Mkdir(src, 0700)
	os.Mkdir(dst, 0700)
	if e := renameDirectoryNoReplace(src, dst); e == nil {
		t.Fatal("occupied empty folder replaced")
	}
	if _, e := os.Stat(src); e != nil {
		t.Fatal("source lost", e)
	}
	if _, e := os.Stat(dst); e != nil {
		t.Fatal("destination lost", e)
	}
}
