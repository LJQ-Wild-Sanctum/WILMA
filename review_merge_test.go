package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reviewErr(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func reviewDelete(t *testing.T, s snapshot, id string) {
	t.Helper()
	bs, e := backupList(s)
	reviewErr(t, e)
	for _, b := range bs {
		if b.ID == id {
			n, e := deleteBackup(context.Background(), s, workshopReq{ID: id, Token: b.Token, Closed: true, Verified: true}, wsQuiet)
			if e == nil || n != 0 {
				t.Fatal("unsafe cleanup permitted")
			}
			return
		}
	}
	t.Fatal("missing record")
}
func TestReviewFolderUndoAfterMerge(t *testing.T) {
	s := fixture(t)
	r := s.config.Library
	rel := "Collections/Characters/Hero.json"
	a := "CustomAssets/Bay (1)/chair.obj"
	wsPut(t, r, a, "o chair")
	wsPut(t, r, "CustomAssets/Bay/chair.obj", "o chair")
	save := `{"props":[{"MeshPath":"Bay (1)/chair.obj"}]}`
	wsPut(t, r, rel, save)
	wsPut(t, r, "MySaves/Showroom/Projects/Checkpoint.json", save)
	s.doScan(s.config)
	fp, e := s.folderChangeContext(context.Background(), "collections", "Collections/Characters", "", "foldertrash", nil)
	reviewErr(t, e)
	_, e = s.commit(fp.ID)
	reviewErr(t, e)
	waitFolderScan(t, s)
	p, e := wsReview(context.Background(), r, "Bay (1)", "Bay", wsQuiet)
	reviewErr(t, e)
	t.Logf("merge review with trashed folder: affected saves=%d, blockers=%v", len(p.Changes), p.Reasons)
	p.ID = uid()
	if wsApply(s.dir, p, wsQuiet) == nil {
		t.Fatal("ignored recoverable dependency")
	}
	s.doScan(s.config)
	reviewErr(t, s.undo(fp.ID))
	waitFolderScan(t, s)
	if wsGet(t, filepath.Join(r, rel)) != save {
		t.Fatal("bad restore")
	}
	if _, e = os.Stat(filepath.Join(r, a)); e != nil {
		t.Fatal(e)
	}
}
func TestReviewNonEmptyDamage(t *testing.T) {
	s, p, b, q := sampleBackup(t)
	save := wsPut(t, s.root, p.Changes[0].Path, "{")
	kept := wsPut(t, s.root, "CustomAssets/Bay/Textures/A.png", "!")
	n, e := deleteBackup(context.Background(), s, q, wsQuiet)
	if e == nil || n != 0 || auditGone(b.Folder) || wsGet(t, kept) != "!" || wsGet(t, save) != "{" {
		t.Fatal("damaged live backup was removed")
	}
}
func TestReviewUnknownField(t *testing.T) {
	root, dir, f, _ := wsStart(t)
	before := `{"title":"Bay (1)/Textures/A.png","notes":"not a model"}`
	wsPut(t, root, "MySaves/Showroom/House.json", before)
	p, e := wsReview(context.Background(), root, "Bay (1)", "Bay", wsQuiet)
	reviewErr(t, e)
	p.ID = uid()
	if wsApply(dir, p, wsQuiet) == nil {
		t.Fatal("title rewritten")
	}
	t.Logf("title only: refs=%d blockers=%v after=%s", p.Refs, p.Reasons, wsGet(t, f))
	if wsGet(t, f) != before {
		t.Fatal("unexpected")
	}
}
func TestReviewSuffix(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	for _, n := range []string{"Bay", "SouthBay"} {
		wsPut(t, root, "CustomAssets/"+n+"/chair.obj", "o chair")
	}
	save := `{"MeshPath":"Bay/chair.obj"}`
	path := wsPut(t, root, "MySaves/Showroom/Room.json", save)
	p, e := wsReview(context.Background(), root, "Bay", "SouthBay", wsQuiet)
	reviewErr(t, e)
	p.ID = uid()
	e = wsApply(dir, p, wsQuiet)
	t.Logf("swap to SouthBay: review refs=%d blockers=%v, apply=%v, unchanged=%v", p.Refs, p.Reasons, e, wsGet(t, path) == save)
	if e != nil || !strings.Contains(wsGet(t, path), "SouthBay/chair.obj") {
		t.Fatal(e)
	}
}
func reviewTexture(t *testing.T, root, rel string, w int) string {
	c := image.NewNRGBA(image.Rect(0, 0, w, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < w; x++ {
			c.SetNRGBA(x, y, color.NRGBA{uint8(255 * (x % 2)), 0, 255, uint8(255 * (x % 2))})
		}
	}
	return wsPut(t, root, rel, string(fixtureStill(t, c)))
}
func reviewTextures(t *testing.T, root, dir string, limit int, rels ...string) (snapshot, resizeRecord) {
	s := snapshot{root: root, dir: dir}
	q := workshopReq{Action: "resize", Format: "same", Closed: true, Limit: limit, Quality: 92}
	for _, rel := range rels {
		f := filepath.Join(root, rel)
		st, e := os.Stat(f)
		reviewErr(t, e)
		cfg, e := png.DecodeConfig(strings.NewReader(wsGet(t, f)))
		reviewErr(t, e)
		s.items = append(s.items, Item{Kind: "assets", ID: "assets:" + rel, Path: rel, Name: strings.TrimSuffix(filepath.Base(rel), ".png"), Ext: ".png", Width: cfg.Width, Height: cfg.Height, Size: st.Size(), Modified: st.ModTime().UnixMilli()})
		q.IDs = append(q.IDs, "assets:"+rel)
	}
	x, e := resizeRun(context.Background(), s, q, wsQuiet)
	reviewErr(t, e)
	if x.Count != len(rels) {
		t.Fatalf("unexpected resize result %+v", x)
	}
	records, e := resizeHistory(s)
	reviewErr(t, e)
	for _, r := range records {
		if r.hold() == x.Folder {
			return s, r
		}
	}
	t.Fatal("no record")
	return s, resizeRecord{}
}
func TestReviewLostChain(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	rel := "CustomAssets/Chair/Seat_BaseColor.png"
	reviewTexture(t, root, rel, 4096)
	_, a := reviewTextures(t, root, dir, 2048, rel)
	s, b := reviewTextures(t, root, dir, 1024, rel)
	reviewDelete(t, s, b.ID)
	reviewErr(t, b.restore(s, wsQuiet))
	reviewErr(t, a.restore(s, wsQuiet))
}
func TestReviewRestoreCrashSimulation(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	a := "CustomAssets/Chair/Seat_BaseColor.png"
	b := "CustomAssets/Chair/Leg_BaseColor.png"
	fa := reviewTexture(t, root, a, 2048)
	fb := reviewTexture(t, root, b, 2048)
	s, r := reviewTextures(t, root, dir, 1024, a, b)
	func() {
		defer func() {
			if recover() != "simulated interruption" {
				t.Fatal("expected interruption")
			}
		}()
		_ = r.restore(s, func(step string) {
			if step == "Restoring · "+b {
				panic("simulated interruption")
			}
		})
	}()
	for _, f := range []string{fa, fb} {
		cfg, e := png.DecodeConfig(strings.NewReader(wsGet(t, f)))
		reviewErr(t, e)
		t.Logf("after interruption: %s=%dpx", filepath.Base(f), cfg.Width)
	}
	reviewErr(t, atomicJSON(filepath.Join(dir, "settings.json"), Config{Library: root}))
	s2, e := newStudio(dir)
	reviewErr(t, e)
	if s2.config.Library != root {
		t.Fatal("reopen failed")
	}
	s2.refreshStartupRecovery()
	t.Logf("startup recovery rows=%d", len(s2.startupRecovery))
	reviewDelete(t, s2.snapshot(), r.ID)
	for i := 0; i < 2; i++ {
		s2, e = newStudio(dir, true)
		reviewErr(t, e)
		if len(s2.startupRecovery) != 1 || s2.mutationAllowed("move") == nil {
			t.Fatal("missing resize lock")
		}
	}
	job, e := s2.startStartupRecovery(r.ID)
	reviewErr(t, e)
	if done := waitEditorJob(t, s2, job); done.Status != "complete" {
		t.Fatal(done)
	}
	waitFolderScan(t, s2)
	for i, path := range []string{fa, fb} {
		if _, e = verifyVersion(path, r.Changes[i].Before); e != nil {
			t.Fatal(e)
		}
	}

}
func TestReviewMaterial(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	rel := "CustomAssets/Chair/Fabric_RMAO.png"
	f := reviewTexture(t, root, rel, 2048)
	st, e := os.Stat(f)
	reviewErr(t, e)
	before := wsGet(t, f)
	snap := snapshot{root: root, dir: dir, items: []Item{{Kind: "assets", ID: "test", Path: rel, Name: "Fabric_RMAO", Ext: ".png", Width: 2048, Height: 8, Size: st.Size(), Modified: st.ModTime().UnixMilli()}}}
	out, _ := resizeRun(context.Background(), snap, workshopReq{IDs: []string{"test"}, Action: "resize", Format: "same", Limit: 1024, Quality: 92, Closed: true}, wsQuiet)
	if out.Count != 0 || wsGet(t, f) != before || !technical.MatchString(rel) || technical.MatchString("CustomAssets/Metallica/Seat_Albedo.png") {
		t.Fatal("material classification")
	}

}
func TestReviewCorruptJournal(t *testing.T) {
	s, p, _, _ := sampleBackup(t)
	reviewErr(t, os.WriteFile(wsJournal(s.dir, p.ID), []byte("{"), 0600))
	studio, e := newStudio(s.dir, true)
	reviewErr(t, e)
	if len(studio.startupRecovery) == 0 || studio.mutationAllowed("move") == nil {
		t.Fatal("damaged record invisible")
	}
	bs, e := backupList(s)
	reviewErr(t, e)
	records, e := wsList(s.dir, s.root)
	reviewErr(t, e)
	if _, e = os.Stat(filepath.Join(wsHold(p), "manifest.json")); e != nil {
		t.Fatal(e)
	}
	t.Logf("truncated profile journal, valid sibling manifest: backup rows=%d, merge history rows=%d", len(bs), len(records))
}
func TestReviewSameStamp(t *testing.T) {
	root, dir, _, _ := wsStart(t)
	rel := "MySaves/Showroom/House.json"
	before := `{"texture":"Bay (1)/Textures/A.png"}`
	f := wsPut(t, root, rel, before)
	st, e := os.Stat(f)
	reviewErr(t, e)
	s := snapshot{root: root, dir: dir, items: []Item{{Kind: "scenes", ID: "s", Path: rel, Size: st.Size(), Modified: st.ModTime().UnixMilli()}, {Kind: "assets", ID: "1", Path: "CustomAssets/Bay (1)/Textures/A.png"}, {Kind: "assets", ID: "2", Path: "CustomAssets/Bay (2)/Textures/A.png"}}}
	for _, force := range []bool{false, false, true} {
		r, e := wsLinkCache(context.Background(), s, wsQuiet, force)
		reviewErr(t, e)
		t.Logf("force=%v reused=%d result=%v", force, r.Reused, r.BySave["s"])
		wsPut(t, root, rel, strings.Replace(before, "(1)", "(2)", 1))
		reviewErr(t, os.Chtimes(f, st.ModTime(), st.ModTime()))
	}
	p, e := wsReview(context.Background(), root, "Bay (1)", "Bay", wsQuiet)
	reviewErr(t, e)
	t.Logf("fresh merge review blockers=%v", p.Reasons)
}
func TestReviewMapVsBackup(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	save := "MySaves/Showroom/Projects/Checkpoint.json"
	wsPut(t, root, save, `{"MeshPath":"Sofa/chair.glb","file":"Sofa/seat.wav"}`)
	wsPut(t, root, "CustomAssets/Sofa/chair.glb", "stub mesh")
	wsPut(t, root, "CustomAssets/Sofa/seat.wav", "stub sound")
	s.doScan(s.config)
	id := "scenes:" + save
	links, e := wsLinkCache(context.Background(), s.snapshot(), wsQuiet, true)
	reviewErr(t, e)
	assetID := "assets:CustomAssets/Sofa/chair.glb"
	_, e = s.usedBy(assetID)
	t.Logf("where used after map: %v", e)
	job, e := s.startJob("audit", "assets")
	reviewErr(t, e)
	complete := awaitJob(t, s, job.ID)
	if complete.Status != "complete" {
		t.Fatal(complete.Error)
	}
	result, e := s.usedBy(assetID)
	reviewErr(t, e)
	t.Logf("where used after second audit: consumers=%d", len(result["consumers"].([]Item)))
	f, e := s.export([]string{id}, true)
	reviewErr(t, e)
	z, e := zip.OpenReader(f)
	reviewErr(t, e)
	defer z.Close()
	var files []string
	var data map[string]any
	for _, f := range z.File {
		files = append(files, f.Name)
		if f.Name == "WLStudio-manifest.json" {
			d, e := f.Open()
			reviewErr(t, e)
			raw, e := io.ReadAll(d)
			reviewErr(t, e)
			reviewErr(t, json.Unmarshal(raw, &data))
			d.Close()
		}
	}
	t.Logf("map=%v actual zip=%v reported missing=%v", links.BySave[id], files, data["missingDependencies"])
}
func TestReviewUTF16(t *testing.T) {
	s := fixture(t)
	save := "Collections/Characters/Hero.json"
	path := filepath.Join(s.config.Library, save)
	raw := []byte{255, 254}
	for _, b := range []byte(wsGet(t, path)) {
		raw = append(raw, b, 0)
	}
	put(t, s.config.Library, save, raw)
	s.doScan(s.config)
	links, e := wsLinkCache(context.Background(), s.snapshot(), wsQuiet, true)
	reviewErr(t, e)
	job, e := s.startJob("audit", "assets")
	reviewErr(t, e)
	complete := awaitJob(t, s, job.ID)
	if complete.Status != "complete" {
		t.Fatal(complete.Error)
	}
	result, e := s.usedBy("assets:CustomAssets/Pack/Models/test.obj")
	reviewErr(t, e)
	t.Logf("UTF-16LE JSON with BOM. Optimise skipped %v, Where used? consumers=%d", links.Skipped, len(result["consumers"].([]Item)))
}
func TestReviewInterruptedMergeSkip(t *testing.T) {
	root, dir, f, p := wsStart(t)
	reviewErr(t, atomicJSON(filepath.Join(dir, "settings.json"), Config{Library: root}))
	func() {
		defer func() {
			if recover() != "simulated interruption" {
				t.Fatal("expected interruption")
			}
		}()
		_ = wsApply(dir, p, func(step string) {
			if strings.HasPrefix(step, "Checking dependencies") {
				panic("simulated interruption")
			}
		})
	}()
	s, e := newStudio(dir)
	reviewErr(t, e)
	s.doScan(s.config)
	s.refreshStartupRecovery()
	bs, e := backupList(s.snapshot())
	reviewErr(t, e)
	if len(bs) != 1 || bs[0].State != "incomplete" {
		t.Fatal(bs)
	}
	if wsGet(t, f) == wsExample {
		t.Fatal("unexpected")
	}
	plan, e := s.plan("rename", []string{"scenes:MySaves/Showroom/House.json"}, "Renamed", "", "")
	reviewErr(t, e)
	_, e = s.commit(plan.ID)
	if e == nil || len(s.startupRecovery) != 1 {
		t.Fatal("interrupted merge did not block rename")
	}
	for i := 0; i < 2; i++ {
		s, e = newStudio(dir, true)
		reviewErr(t, e)
		if len(s.startupRecovery) != 1 {
			t.Fatal("missing merge notice")
		}
	}
	job, e := s.startStartupRecovery(p.ID)
	reviewErr(t, e)
	if done := waitEditorJob(t, s, job); done.Status != "complete" {
		t.Fatal(done)
	}
	waitFolderScan(t, s)
	if wsGet(t, f) != wsExample {
		t.Fatal("recovery bytes")
	}

}
