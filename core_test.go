package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) *Studio {
	t.Helper()
	s, e := newStudio(filepath.Join(t.TempDir(), "studio"))
	if e != nil {
		t.Fatal(e)
	}
	s.config.Library = filepath.Join(t.TempDir(), "SandboxSaveGames")
	s.config.Media = filepath.Join(t.TempDir(), "Media")
	for _, d := range []string{"Collections/Characters", "Collections/Props", "MySaves/Showroom/Projects", "MySaves/NewWildLifeMap", "MySaves/OldWildLifeMap", "CustomPoses", "CustomAssets/Pack/Models", "CustomAssets/Pack/Textures"} {
		os.MkdirAll(filepath.Join(s.config.Library, d), 0700)
	}
	os.MkdirAll(s.config.Media, 0700)
	put(t, s.config.Library, "Collections/Characters/Hero.json", []byte(`{"props":[{"MeshPath":"Pack/Models/test.obj"}],"characters":[{},{}]}`))
	put(t, s.config.Library, "Collections/Characters/Hero.PNG", []byte("preview bytes"))
	put(t, s.config.Library, "MySaves/Showroom/Projects/Checkpoint.json", []byte(`{"level":"Showroom"}`))
	put(t, s.config.Library, "MySaves/OldWildLifeMap/Legacy.json", []byte(`{}`))
	put(t, s.config.Library, "CustomPoses/Pose.json", []byte(`{"poseSettings":{}}`))
	put(t, s.config.Library, "CustomAssets/Pack/Models/test.obj", []byte("o mesh"))
	put(t, s.config.Library, "CustomAssets/Pack/Models/duplicate.obj", []byte("o mesh"))
	s.doScan(s.config)
	return s
}
func put(t *testing.T, root, rel string, b []byte) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0700)
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
}
func TestPairedRenameAndUndo(t *testing.T) {
	s := fixture(t)
	old := filepath.Join(s.config.Library, "Collections/Characters/Hero.json")
	want, _ := os.ReadFile(old)
	id := "collections:Collections/Characters/Hero.json"
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Favorite: true, Tags: "hero"}
	p, e := s.plan("rename", []string{id}, "New Hero", "", "")
	if e != nil || len(p.Steps) != 2 {
		t.Fatalf("plan %v %v", p, e)
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	newPath := filepath.Join(s.config.Library, "Collections/Characters/New Hero.json")
	b, e := os.ReadFile(newPath)
	if e != nil || !bytes.Equal(b, want) {
		t.Fatal("bytes changed")
	}
	if _, e = os.Stat(strings.TrimSuffix(newPath, ".json") + ".PNG"); e != nil {
		t.Fatal("missing preview")
	}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	b, _ = os.ReadFile(old)
	if !bytes.Equal(b, want) {
		t.Fatal("undo did not restore")
	}
	if !s.config.Metadata[s.metaKey("collections", id)].Favorite {
		t.Fatal("metadata not restored")
	}
}
func TestProtectionAndCollisions(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	put(t, s.config.Library, "Collections/Characters/taken.json", []byte("taken"))
	for _, c := range []struct{ action, id, name, folder string }{{"rename", id, "taken", ""}, {"rename", id, "CON", ""}, {"move", id, "", "CustomAssets"}, {"move", id, "", "Collections/../CustomAssets"}, {"move", "poses:CustomPoses/Pose.json", "", "CustomPoses/Sub"}, {"move", "scenes:MySaves/Showroom/Projects/Checkpoint.json", "", "MySaves/NewWildLifeMap"}, {"trash", "assets:CustomAssets/Pack/Models/test.obj", "", ""}} {
		if _, e := s.plan(c.action, []string{c.id}, c.name, c.folder, ""); e == nil {
			t.Fatalf("allowed forbidden operation %+v", c)
		}
	}
	for _, rel := range []string{"../outside", "CustomAssets/../outside", "Collections\\..\\CustomAssets\\asset", "C:/test"} {
		if _, e := safe(s.config.Library, rel); e == nil {
			t.Fatal("allowed path", rel)
		}
	}
}
func TestChangedSourceAndChangedUndo(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	p, _ := s.plan("rename", []string{id}, "Changed", "", "")
	put(t, s.config.Library, "Collections/Characters/Hero.json", []byte("new game save"))
	if _, e := s.commit(p.ID); e == nil {
		t.Fatal("changed source allowed")
	}
	s.doScan(s.config)
	p, _ = s.plan("duplicate", []string{id}, "Copy", "", "")
	if _, e := s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	put(t, s.config.Library, "Collections/Characters/Copy.json", []byte("edited copy"))
	if e := s.undo(p.ID); e == nil {
		t.Fatal("changed destination deleted")
	}
}
func TestTrashRestorationCollision(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	p, _ := s.plan("trash", []string{id}, "", "", "")
	if _, e := s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	put(t, s.config.Library, "Collections/Characters/Hero.json", []byte("occupied"))
	if e := s.undo(p.ID); e == nil {
		t.Fatal("overwrote occupied original")
	}
	os.Remove(filepath.Join(s.config.Library, "Collections/Characters/Hero.json"))
	if e := s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(s.config.Library, "Collections/Characters/Hero.PNG")); e != nil {
		t.Fatal(e)
	}
}
func TestInterruptedTransaction(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	p, _ := s.plan("rename", []string{id}, "Interrupted", "", "")
	p.Status = "applying"
	s.journal(p)
	for _, st := range p.Steps {
		if e := copyFile(st.Source, st.Dest); e != nil {
			t.Fatal(e)
		}
	}
	os.Remove(p.Steps[0].Source)
	if e := s.recoverInterrupted(); e != nil {
		t.Fatal(e)
	}
	for _, st := range p.Steps {
		if _, e := os.Stat(st.Source); e != nil {
			t.Fatal(e)
		}
		if _, e := os.Stat(st.Dest); !os.IsNotExist(e) {
			t.Fatal("copy not cleaned")
		}
	}
}
func TestSymlinkEscape(t *testing.T) {
	s := fixture(t)
	outside := t.TempDir()
	if e := os.Symlink(outside, filepath.Join(s.config.Library, "Collections", "Escape")); e != nil {
		t.Skip(e)
	}
	id := "collections:Collections/Characters/Hero.json"
	if _, e := s.plan("move", []string{id}, "", "Collections/Escape", ""); e == nil {
		t.Fatal("symlink escaped root")
	}
	p, _ := s.plan("rename", []string{id}, "Renamed", "", "")
	if _, e := s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	os.Rename(filepath.Join(s.config.Library, "Collections/Characters"), filepath.Join(s.config.Library, "Collections/Stored"))
	os.Symlink(outside, filepath.Join(s.config.Library, "Collections/Characters"))
	if e := s.undo(p.ID); e == nil {
		t.Fatal("recovery followed replaced folder")
	}
}
func TestSampleFormats(t *testing.T) {
	files, _ := filepath.Glob("../upload/*.json")
	if len(files) != 3 {
		t.Skip("samples not attached")
	}
	for _, p := range files {
		b, _ := os.ReadFile(p)
		d, e := decodeSave(b)
		if e != nil {
			t.Fatal(p, e)
		}
		if strings.Contains(p, "ShadyTalent") && len(references(d)) < 100 {
			t.Fatal("missing reference discovery")
		}
	}
	if _, e := decodeSave([]byte{255, 254, 1}); e == nil {
		t.Fatal("truncated UTF16 accepted")
	}
}
func TestScanScopeAndDuplicates(t *testing.T) {
	s := fixture(t)
	if s.scan.Counts["scenes"] != 2 || s.scan.Counts["poses"] != 1 {
		t.Fatal(s.scan.Counts)
	}
	d, e := s.duplicates()
	if e != nil {
		t.Fatal(e)
	}
	if len(d["groups"].([]Dup)) != 1 {
		t.Fatal(d)
	}
	a, e := s.audit()
	if e != nil {
		t.Fatal(e)
	}
	if len(a["issues"].([]AuditIssue)) != 0 {
		t.Fatal(a)
	}
}
func TestExportImportRoundtrip(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Tags: "test"}
	path, e := s.export([]string{id}, true)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.OpenReader(path)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, f := range z.File {
		if f.Name == "CustomAssets/Pack/Models/test.obj" {
			found = true
		}
	}
	z.Close()
	if !found {
		t.Fatal("dependency not included")
	}
	os.Remove(filepath.Join(s.config.Library, "Collections/Characters/Hero.json"))
	os.Remove(filepath.Join(s.config.Library, "Collections/Characters/Hero.PNG"))
	p, e := s.importPlan(path)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Steps) != 2 {
		t.Fatal("identical asset should be skipped", len(p.Steps))
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "CustomAssets/Pack/Models/test.obj")); e != nil {
		t.Fatal("existing asset removed by undo")
	}
}
func TestPackageTraversal(t *testing.T) {
	s := fixture(t)
	path := filepath.Join(t.TempDir(), "bad.zip")
	f, _ := os.Create(path)
	z := zip.NewWriter(f)
	w, _ := z.Create("WLStudio-manifest.json")
	json.NewEncoder(w).Encode(map[string]string{"format": "WLContentStudio-1"})
	w, _ = z.Create("CustomAssets/../bad.bat")
	w.Write([]byte("payload"))
	z.Close()
	f.Close()
	if _, e := s.importPlan(path); e == nil {
		t.Fatal("traversal archive accepted")
	}
}
func TestMetadataScope(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	key := s.metaKey("collections", id)
	s.config.Metadata[key] = Meta{Tags: "first library"}
	s.config.Library = t.TempDir()
	if s.config.Metadata[s.metaKey("collections", id)].Tags != "" {
		t.Fatal("metadata leaked across libraries")
	}
}
func TestScanCompletes(t *testing.T) {
	s := fixture(t)
	if e := s.startScan(); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		running := s.scan.Running
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatal("scan stuck")
}
