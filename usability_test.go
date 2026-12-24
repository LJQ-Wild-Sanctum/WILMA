package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoveryPurgeBoundariesAndChangedCopy(t *testing.T) {
	s := fixture(t)
	p, e := s.plan("trash", []string{"collections:Collections/Characters/Hero.json"}, "", "", "")
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.commit(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	preview, e := s.purgePreview([]string{p.ID})
	if e != nil || len(preview.Files) != 2 {
		t.Fatalf("preview: %v %v", preview, e)
	}
	original, _ := os.ReadFile(p.Steps[0].Dest)
	os.WriteFile(p.Steps[0].Dest, []byte("changed recovery"), 0600)
	if _, e = s.purgeCommit(preview.ID); e == nil {
		t.Fatal("purged changed recovery copy")
	}
	if _, e = os.Stat(p.Steps[1].Dest); e != nil {
		t.Fatal("partially deleted before preflight completed")
	}
	os.WriteFile(p.Steps[0].Dest, original, 0600)
	outside := filepath.Join(t.TempDir(), "outside.json")
	os.WriteFile(outside, original, 0600)
	p.Steps[0].Dest = outside
	s.journal(p)
	if _, e = s.purgePreview([]string{p.ID}); e == nil {
		t.Fatal("allowed out-of-bound recovery record")
	}
	if _, e = os.Stat(outside); e != nil {
		t.Fatal("outside file touched")
	}
}
func TestPermanentDeleteAndPurgeUndoBlocked(t *testing.T) {
	s := fixture(t)
	p, e := s.permanentPlan([]string{"collections:Collections/Characters/Hero.json"})
	if e != nil || !p.Permanent {
		t.Fatal(e)
	}
	p, e = s.commitReviewed(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	for _, st := range p.Steps {
		if _, e = os.Stat(st.Source); !os.IsNotExist(e) {
			t.Fatal("original retained")
		}
		if _, e = os.Stat(st.Dest); !os.IsNotExist(e) {
			t.Fatal("recovery retained")
		}
	}
	if e = s.undo(p.ID); e == nil {
		t.Fatal("permanent deletion offered undo")
	}
	if p.Status != "permanently deleted" {
		t.Fatal(p.Status)
	}
	if _, e = s.permanentPlan([]string{"assets:CustomAssets/Pack/Models/test.obj"}); e == nil {
		t.Fatal("allowed permanent asset removal")
	}
}
func TestRecoveryPurgeLinkAndPartialResume(t *testing.T) {
	s := fixture(t)
	p, _ := s.plan("trash", []string{"collections:Collections/Characters/Hero.json"}, "", "", "")
	p, e := s.commit(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	os.Remove(p.Steps[0].Dest)
	p.Status = "purge incomplete"
	s.journal(p)
	preview, e := s.purgePreview([]string{p.ID})
	if e != nil || len(preview.Files) != 1 {
		t.Fatal(preview, e)
	}
	if _, e = s.purgeCommit(preview.ID); e != nil {
		t.Fatal(e)
	}
	s = fixture(t)
	p, _ = s.plan("trash", []string{"collections:Collections/Characters/Hero.json"}, "", "", "")
	p, _ = s.commit(p.ID)
	saved, _ := os.ReadFile(p.Steps[0].Dest)
	outside := filepath.Join(t.TempDir(), "foreign")
	os.WriteFile(outside, saved, 0600)
	os.Remove(p.Steps[0].Dest)
	if e = os.Symlink(outside, p.Steps[0].Dest); e != nil {
		t.Skip(e)
	}
	if _, e = s.purgePreview([]string{p.ID}); e == nil {
		t.Fatal("allowed linked recovery file")
	}
	if _, e = os.Stat(outside); e != nil {
		t.Fatal("outside touched")
	}
}
func sampleThumbnail(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	img.Set(0, 0, color.RGBA{R: 90, G: 170, A: 255})
	var b bytes.Buffer
	if e := png.Encode(&b, img); e != nil {
		t.Fatal(e)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}
func TestPoseThumbnailAndFolderCoverPersistence(t *testing.T) {
	s := fixture(t)
	data := sampleThumbnail(t)
	id := "poses:CustomPoses/Pose.json"
	before, _ := os.ReadFile(filepath.Join(s.config.Library, "CustomPoses/Pose.json"))
	name, e := s.saveThumbnail(id, "", "", data)
	if e != nil {
		t.Fatal(e)
	}
	if !validThumb(name) {
		t.Fatal("invalid stored name")
	}
	it, _ := s.get(id)
	if it.Thumbnail != name {
		t.Fatal("thumbnail not indexed")
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "CustomPoses/Pose.png")); !os.IsNotExist(e) {
		t.Fatal("thumbnail wrote to game files")
	}
	after, _ := os.ReadFile(filepath.Join(s.config.Library, "CustomPoses/Pose.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("pose mutated")
	}
	cover, e := s.saveThumbnail("", "collections", "Collections/Characters", data)
	if e != nil {
		t.Fatal(e)
	}
	fresh, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	fresh.doScan(fresh.config)
	if fresh.coversForUI()["collections:Collections/Characters"] != cover {
		t.Fatal("cover not persisted")
	}
	it, _ = fresh.get(id)
	if it.Thumbnail != name {
		t.Fatal("pose thumbnail not persisted")
	}
	if _, e = s.saveThumbnail("assets:CustomAssets/Pack/Models/test.obj", "", "", data); e == nil {
		t.Fatal("asset thumbnail edited")
	}
	if _, e = s.saveThumbnail("", "collections", "../outside", data); e == nil {
		t.Fatal("outside cover allowed")
	}
	if e = s.clearThumbnail(id, "", ""); e != nil {
		t.Fatal(e)
	}
	it, _ = s.get(id)
	if it.Thumbnail != "" || it.Meta.Thumbnail != "" {
		t.Fatal("thumbnail not cleared")
	}
}
func TestTemplateBatchValidationAndExistingFolders(t *testing.T) {
	s := fixture(t)
	if _, e := s.createFolders("collections", "Collections", []string{"Outfits", "../bad"}); e == nil {
		t.Fatal("bad template allowed")
	}
	if _, e := os.Stat(filepath.Join(s.config.Library, "Collections/Outfits")); !os.IsNotExist(e) {
		t.Fatal("partial template created")
	}
	rows, e := s.createFolders("collections", "Collections", []string{"Characters", "Outfits", "Hairstyles"})
	if e != nil || len(rows) != 2 {
		t.Fatal(rows, e)
	}
	if _, e = s.createFolders("assets", "CustomAssets", []string{"Reorganised"}); e == nil {
		t.Fatal("asset template allowed")
	}
}
func TestReferenceLabelsSeparateOriginalSourcesAndIgnoreCase(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/Characters/References.json", []byte(`{"characters":[{}],"props":[{"mesh":"customassets/pack/models/TEST.OBJ"},{"mesh":"Pack/missing.obj"},{"mesh":"C:\\Original\\test.obj"}]}`))
	s.doScan(s.config)
	d, e := s.inspect("collections:Collections/Characters/References.json")
	if e != nil {
		t.Fatal(e)
	}
	if len(d["available"].([]map[string]string)) != 1 || len(d["missing"].([]string)) != 1 || len(d["sourcePaths"].([]string)) != 1 {
		t.Fatalf("wrong labels: %v", d)
	}
	r, e := runInsights(context.Background(), s.snapshot(), func(int, int, string) error { return nil })
	if e != nil || r["characters"].(int) != 3 || r["props"].(int) != 4 {
		t.Fatal(r, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = s.inspectContext(ctx, "collections:Collections/Characters/Hero.json"); e != context.Canceled {
		t.Fatal("inspection ignored cancellation", e)
	}
}
func TestBackgroundInspectionPackageAndComparison(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "CustomPoses/Other.json", []byte(`{"poseSettings":{"value":1}}`))
	p := filepath.Join(s.config.Library, "CustomAssets/Pack/example.wlsave")
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("textures/example.png")
	w.Write([]byte("fixture"))
	z.Close()
	f.Close()
	s.doScan(s.config)
	for _, task := range []struct {
		kind string
		ids  []string
	}{{"inspect", []string{"collections:Collections/Characters/Hero.json"}}, {"compare", []string{"poses:CustomPoses/Pose.json", "poses:CustomPoses/Other.json"}}, {"package", []string{"assets:CustomAssets/Pack/example.wlsave"}}} {
		j, e := s.startTask(task.kind, "assets", task.ids)
		if e != nil {
			t.Fatal(e)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			j, e = s.getJob(j.ID, false)
			if e != nil {
				t.Fatal(e)
			}
			if j.Status != "running" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("job hung")
			}
			time.Sleep(time.Millisecond)
		}
		if j.Status != "complete" || j.Result == nil {
			t.Fatal(j)
		}
	}
}

func TestCustomThumbnailBackupRoundtrip(t *testing.T) {
	s := fixture(t)
	id := "poses:CustomPoses/Pose.json"
	name, e := s.saveThumbnail(id, "", "", sampleThumbnail(t))
	if e != nil {
		t.Fatal(e)
	}
	path, e := s.export([]string{id}, false)
	if e != nil {
		t.Fatal(e)
	}
	target := fixture(t)
	os.Remove(filepath.Join(target.config.Library, "CustomPoses/Pose.json"))
	target.doScan(target.config)
	plan, e := target.importPlan(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = target.commit(plan.ID); e != nil {
		t.Fatal(e)
	}
	target.doScan(target.config)
	it, e := target.get(id)
	if e != nil || it.Thumbnail != name {
		t.Fatal("thumbnail metadata lost", it, e)
	}
	if _, e = os.Stat(filepath.Join(target.dir, "thumbnails", name)); e != nil {
		t.Fatal("thumbnail bytes lost", e)
	}
	if e = target.undo(plan.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(target.dir, "thumbnails", name)); !os.IsNotExist(e) {
		t.Fatal("undo retained imported thumbnail")
	}
	// Existing identical saves can gain their missing thumbnail on restore.
	target = fixture(t)
	plan, e = target.importPlan(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = target.commit(plan.ID); e != nil {
		t.Fatal(e)
	}
	target.doScan(target.config)
	it, _ = target.get(id)
	if it.Thumbnail != name {
		t.Fatal("identical save did not regain thumbnail")
	}
	if e = target.undo(plan.ID); e != nil {
		t.Fatal(e)
	}
	target.doScan(target.config)
	it, _ = target.get(id)
	if it.Thumbnail != "" {
		t.Fatal("undo did not clear imported metadata")
	}
}
func TestDuplicateCleanupRejectsStaleReport(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	hash, e := fileHash(filepath.Join(s.config.Library, "Collections/Characters/Hero.json"))
	if e != nil {
		t.Fatal(e)
	}
	keeper := "collections:Collections/Characters/Other.json"
	if _, e = s.duplicateCleanup([]string{id}, map[string]string{id: hash}, nil); e == nil {
		t.Fatal("missing keeper accepted")
	}
	if e = copyFile(filepath.Join(s.config.Library, "Collections/Characters/Hero.json"), filepath.Join(s.config.Library, "Collections/Characters/Other.json")); e != nil {
		t.Fatal(e)
	}
	s.doScan(s.config)
	if _, e = s.duplicateCleanup([]string{id}, map[string]string{id: hash}, map[string]string{id: keeper}); e != nil {
		t.Fatal(e)
	}
	put(t, s.config.Library, "Collections/Characters/Hero.json", []byte(`{"edited":true}`))
	s.doScan(s.config)
	if _, e = s.duplicateCleanup([]string{id}, map[string]string{id: hash}, map[string]string{id: keeper}); e == nil {
		t.Fatal("changed save removed from stale duplicate report")
	}
}
func TestPurgeResumesAfterLastDirectoryRemoved(t *testing.T) {
	s := fixture(t)
	p, _ := s.plan("trash", []string{"collections:Collections/Characters/Hero.json"}, "", "", "")
	p, e := s.commit(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	for _, st := range p.Steps {
		os.Remove(st.Dest)
	}
	os.RemoveAll(filepath.Join(s.dir, "recovery", p.ID))
	p.Status = "purging"
	s.journal(p)
	preview, e := s.purgePreview([]string{p.ID})
	if e != nil || len(preview.Files) != 0 {
		t.Fatal(preview, e)
	}
	if _, e = s.purgeCommit(preview.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.undo(p.ID); e == nil {
		t.Fatal("resumed purge remained restorable")
	}
}
