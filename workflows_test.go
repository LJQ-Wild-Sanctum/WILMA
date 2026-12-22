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
	"strings"
	"testing"
	"time"
)

func TestBatchPairedRenameUndoAndCollisions(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/Characters/Second.json", []byte(`{"n":2}`))
	put(t, s.config.Library, "Collections/Characters/Second.png", []byte("second preview"))
	s.doScan(s.config)
	ids := []string{"collections:Collections/Characters/Hero.json", "collections:Collections/Characters/Second.json"}
	names := map[string]string{ids[0]: "Hero_001", ids[1]: "Hero_002"}
	p, e := s.planNames("rename", ids, "", "", "", names)
	if e != nil || len(p.Steps) != 4 {
		t.Fatal(e, p)
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	for _, st := range p.Steps {
		h, e := fileHash(st.Dest)
		if e != nil || h != st.Hash {
			t.Fatal("paired bytes changed", e)
		}
	}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	s.doScan(s.config)
	if _, e = s.planNames("rename", ids, "", "", "", map[string]string{ids[0]: "Same", ids[1]: "Same"}); e == nil {
		t.Fatal("batch collision accepted")
	}
	if _, e = s.planNames("rename", ids, "", "", "", map[string]string{ids[0]: "One"}); e == nil {
		t.Fatal("partial naming accepted")
	}
}
func TestNumericCompareExactValuesAndNoRewrite(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "CustomPoses/Pose.json", []byte(`{"rotation":{"x":0.2},"large":9007199254740993,"same":5,"old":true}`))
	put(t, s.config.Library, "CustomPoses/PoseV2.json", []byte(`{"rotation":{"x":0.3},"large":9007199254740994,"same":5,"new":false}`))
	s.doScan(s.config)
	before, _ := fileHash(filepath.Join(s.config.Library, "CustomPoses/Pose.json"))
	r, e := s.compare([]string{"poses:CustomPoses/Pose.json", "poses:CustomPoses/PoseV2.json"})
	if e != nil {
		t.Fatal(e)
	}
	if r["total"] != 4 || r["numeric"] != 2 {
		t.Fatal(r)
	}
	ds := r["differences"].([]Difference)
	for _, d := range ds {
		if d.Path == "/large" && (d.Delta == nil || *d.Delta != 1) {
			t.Fatal("large number precision lost", d)
		}
	}
	after, _ := fileHash(filepath.Join(s.config.Library, "CustomPoses/Pose.json"))
	if before != after {
		t.Fatal("comparison rewrote JSON")
	}
	if _, e = s.compare([]string{"poses:CustomPoses/Pose.json", "scenes:MySaves/Showroom/Projects/Checkpoint.json"}); e == nil {
		t.Fatal("cross-module comparison accepted")
	}
}
func TestComicSequencePersistenceAndValidation(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Media, "Comic/A.png", []byte("A"))
	put(t, s.config.Media, "Comic/B.png", []byte("B"))
	s.doScan(s.config)
	a, b := "media:Comic/A.png", "media:Comic/B.png"
	key := s.metaKey("media", a)
	s.config.Metadata[key] = Meta{Tags: "ready", Notes: "keep", Favorite: true}
	if e := s.sequence([]string{a, a}, "Comic", "One", 1); e == nil {
		t.Fatal("duplicate sequence accepted")
	}
	if s.config.Metadata[key].Project != "" {
		t.Fatal("invalid sequence partly mutated metadata")
	}
	if e := s.sequence([]string{b, a}, "Comic", "Chapter 1", 3); e != nil {
		t.Fatal(e)
	}
	m := s.config.Metadata[key]
	if m.Order != 4 || m.Project != "Comic" || m.Chapter != "Chapter 1" || m.Notes != "keep" || m.Tags != "ready" || !m.Favorite {
		t.Fatal(m)
	}
	fresh, e := newStudio(s.dir)
	if e != nil || fresh.config.Metadata[key] != m {
		t.Fatal("sequence not persisted", e)
	}
	content, _ := os.ReadFile(filepath.Join(s.config.Media, "Comic/A.png"))
	if string(content) != "A" {
		t.Fatal("media content rewritten")
	}
}
func TestSequenceRejectsOccupiedPageWithinChapter(t *testing.T) {
	s := fixture(t)
	for _, name := range []string{"A", "B"} {
		put(t, s.config.Media, name+".png", []byte(name))
	}
	s.doScan(s.config)
	if e := s.sequence([]string{"media:A.png"}, "Comic", "One", 1); e != nil {
		t.Fatal(e)
	}
	if e := s.sequence([]string{"media:B.png"}, "Comic", "One", 1); e == nil {
		t.Fatal("occupied page number accepted")
	}
	if s.config.Metadata[s.metaKey("media", "media:B.png")].Project != "" {
		t.Fatal("collision mutated metadata")
	}
	if e := s.sequence([]string{"media:B.png"}, "Comic", "Two", 1); e != nil {
		t.Fatal("different chapter incorrectly blocked", e)
	}
}

func awaitJob(t *testing.T, s *Studio, id string) Job {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		j, e := s.getJob(id, false)
		if e != nil {
			t.Fatal(e)
		}
		if j.Status != "running" {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("job timeout")
	return Job{}
}
func TestBackgroundAuditReverseLookupAndInvalidation(t *testing.T) {
	s := fixture(t)
	j, e := s.startJob("audit", "assets")
	if e != nil {
		t.Fatal(e)
	}
	done := awaitJob(t, s, j.ID)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if _, ok := done.Result["consumers"]; ok {
		t.Fatal("large reverse index leaked into polling result")
	}
	r, e := s.usedBy("assets:CustomAssets/Pack/Models/test.obj")
	if e != nil || len(r["consumers"].([]Item)) != 1 {
		t.Fatal(r, e)
	}
	if done.Result["unreferencedCount"].(int) < 1 {
		t.Fatal("review candidates missing")
	}
	s.doScan(s.config)
	if _, e = s.usedBy("assets:CustomAssets/Pack/Models/test.obj"); e == nil {
		t.Fatal("stale reverse index accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = runAudit(ctx, s.snapshot(), func(int, int, string) error { return ctx.Err() }); e != context.Canceled {
		t.Fatal("cancel ignored", e)
	}
	j, e = s.startJob("duplicates", "assets")
	if e != nil {
		t.Fatal(e)
	}
	done = awaitJob(t, s, j.ID)
	if done.Status != "complete" || len(done.Result["groups"].([]Dup)) != 1 {
		t.Fatal(done)
	}
}
func TestPackageInspectorDoesNotExtract(t *testing.T) {
	s := fixture(t)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("Textures/diffuse.png")
	f.Write([]byte("texture"))
	f, _ = z.Create("../escape.txt")
	f.Write([]byte("blocked"))
	z.Close()
	put(t, s.config.Library, "CustomAssets/Pack.wlsave", b.Bytes())
	s.doScan(s.config)
	path := filepath.Join(s.config.Library, "CustomAssets/Pack.wlsave")
	h, _ := fileHash(path)
	r, e := s.inspectPackage("assets:CustomAssets/Pack.wlsave")
	if e != nil || r["count"] != 2 || r["unsafeCount"] != 1 {
		t.Fatal(r, e)
	}
	h2, _ := fileHash(path)
	if h != h2 {
		t.Fatal("package changed")
	}
	if _, e = os.Stat(filepath.Join(s.dir, "escape.txt")); !os.IsNotExist(e) {
		t.Fatal("inspector extracted entry")
	}
}
func TestContactSheetValidationAndExport(t *testing.T) {
	s := fixture(t)
	im := image.NewRGBA(image.Rect(0, 0, 200, 100))
	im.Set(2, 2, color.White)
	var b bytes.Buffer
	png.Encode(&b, im)
	p, e := s.saveContactSheet("Chapter 1", base64.StdEncoding.EncodeToString(b.Bytes()))
	if e != nil || !strings.HasPrefix(p, filepath.Join(s.dir, "exports")) {
		t.Fatal(p, e)
	}
	f, e := os.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	cfg, e := png.DecodeConfig(f)
	if e != nil || cfg.Width != 200 || cfg.Height != 100 {
		t.Fatal(cfg, e)
	}
	if _, e = s.saveContactSheet("../outside", base64.StdEncoding.EncodeToString(b.Bytes())); e == nil {
		t.Fatal("sheet traversal accepted")
	}
	if _, e = s.saveContactSheet("Bad", base64.StdEncoding.EncodeToString([]byte("not PNG"))); e == nil {
		t.Fatal("non-image accepted")
	}
}
