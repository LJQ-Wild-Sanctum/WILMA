package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func pageView(t *testing.T, s *Studio, key string, offset int) ([]displayItem, int) {
	t.Helper()
	q := httptest.NewRequest("GET", fmt.Sprintf("/api/library-page?offset=%d&version=%s", offset, url.QueryEscape(key)), nil)
	w := httptest.NewRecorder()
	s.libraryPage(w, q)
	var data []displayItem
	if w.Code == 200 {
		if e := json.Unmarshal(w.Body.Bytes(), &data); e != nil {
			t.Fatal(e)
		}
	}
	return data, w.Code
}
func TestLibraryPageBoundedAndRevisionLocked(t *testing.T) {
	s := fixture(t)
	for i := 0; i < libraryPageSize+7; i++ {
		s.scan.Items = append(s.scan.Items, Item{ID: fmt.Sprint(i), Path: "one.png", Preview: "one.png", Meta: Meta{Notes: "ø"}})
	}
	key := s.displayVersion()
	rows, code := pageView(t, s, key, 0)
	if code != 200 || len(rows) != libraryPageSize {
		t.Fatal(code, len(rows))
	}
	rows, code = pageView(t, s, key, libraryPageSize)
	if code != 200 || len(rows) != len(s.scan.Items)-libraryPageSize || rows[0].Meta.Notes != "ø" || rows[0].Preview != "=" {
		t.Fatal(code)
	}
	for _, off := range []int{-1, len(s.scan.Items)} {
		if _, code = pageView(t, s, key, off); code == 200 {
			t.Fatal("out of range")
		}
	}
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	if _, code = pageView(t, s, key, 0); code != http.StatusConflict {
		t.Fatal("stale metadata accepted", code)
	}
	key = s.displayVersion()
	s.config.Media = t.TempDir()
	if _, code = pageView(t, s, key, 0); code != http.StatusConflict {
		t.Fatal("returned rows from old media root")
	}
}
func TestLibraryPageIncremental(t *testing.T) {
	s := fixture(t)
	f := filepath.Join(s.dir, "image-index-cache.json")
	put(t, s.config.Media, "Test.png", dimensionPNG(t, 20, 20))
	s.doScan(s.config)
	first, _ := os.Stat(f)
	if first == nil {
		t.Fatal("image cache missing")
	}
	key := s.displayVersion()
	at := s.scan.At
	s.doScan(s.config)
	second, _ := os.Stat(f)
	if second == nil || !os.SameFile(first, second) || s.displayVersion() != key || at == s.scan.At || s.scan.Delta == nil || *s.scan.Delta != (ScanDelta{}) {
		t.Fatalf("incorrect refresh: cache=%v revision=%v generation=%v delta=%+v", second != nil && os.SameFile(first, second), s.displayVersion() == key, at != s.scan.At, s.scan.Delta)
	}
	w := httptest.NewRecorder()
	s.status(w, httptest.NewRequest("GET", "/api/status?summary=1&known="+url.QueryEscape(key), nil))
	var result struct {
		Revision string
		Scan     Scan
		Length   int
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Revision != key || result.Scan.Folders != nil || result.Scan.Items != nil || result.Length != len(s.scan.Items) {
		t.Fatal("repeated full payload")
	}
	put(t, s.config.Media, "new.png", dimensionPNG(t, 5, 10))
	put(t, s.config.Library, "CustomPoses/Next.json", []byte("{}"))
	s.doScanMode(s.config, true)
	if s.scan.Delta == nil || !s.scan.Delta.MediaOnly || s.scan.Delta.Added != 1 || s.scan.Counts["poses"] != 1 || s.displayVersion() == key {
		t.Fatal("selective media scan", s.scan.Delta)
	}
	s.doScan(s.config)
	if s.scan.Counts["poses"] != 2 || s.scan.Delta.Added != 1 {
		t.Fatal("full refresh did not pick up change")
	}
}
func TestFreshReviewAfterRefreshAndMetadata(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	makeplan := func() Plan {
		p, e := s.plan("rename", []string{id}, "Hero v2", "", "")
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	p := makeplan()
	s.doScan(s.config)
	if _, e := s.commit(p.ID); e == nil {
		t.Fatal("accepted approval from before a refresh")
	}
	p = makeplan()
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Notes: "new edit"}
	if _, e := s.commit(p.ID); e == nil {
		t.Fatal("accepted stale labels")
	}
	for _, st := range p.Steps {
		if existsFold(st.Dest) || !existsFold(st.Source) {
			t.Fatal("file changed before new review")
		}
	}
}
func TestLargeImportMoveUndoRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("batch")
	}
	runBatchImport(t, 120)
}
func runBatchImport(t *testing.T, n int) {
	t.Helper()
	s := inboxFixture(t)
	dir := t.TempDir()
	paths := []string{}
	before := map[string]string{}
	for i := 0; i < n; i++ {
		path := incomingPNG(t, dir, fmt.Sprintf("source%03d.png", i), 10+i%32, 10)
		paths = append(paths, path)
		var e error
		if before[path], e = fileHash(path); e != nil {
			t.Fatal(e)
		}
	}
	q := importRequestFor(t, s, paths...)
	q.Mode = "move"
	v := previewImport(t, s, q)
	if v.Ready != n {
		t.Fatal(v.Ready)
	}
	done := commitImport(t, s, v)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	for _, r := range v.Rows {
		got, e := fileHash(r.Destination)
		if e != nil || got != before[r.File.Path] || existsFold(r.File.Path) {
			t.Fatal("mismatch on move")
		}
	}
	reopened, e := newStudio(s.dir, true)
	if e != nil {
		t.Fatal(e)
	}
	j, e := reopened.startMediaImportUndo(done.Result["undo"].(string))
	if e != nil {
		t.Fatal(e)
	}
	if result := waitEditorJob(t, reopened, j); result.Status != "complete" {
		t.Fatal(result.Error)
	}
	for _, r := range v.Rows {
		got, e := fileHash(r.File.Path)
		if e != nil || got != before[r.File.Path] || existsFold(r.Destination) {
			t.Fatal("mismatch after undo")
		}
	}
}
func TestFreshMediaIdentitySameStamp(t *testing.T) {
	s := inboxFixture(t)
	path := incomingPNG(t, t.TempDir(), "Test.png", 20, 40)
	q := importRequestFor(t, s, path)
	v := previewImport(t, s, q)
	original, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(path, path+".keep"); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(path, original.ModTime(), original.ModTime()); e != nil {
		t.Fatal(e)
	}
	if done := commitImport(t, s, v); done.Status != "failed" || existsFold(v.Rows[0].Destination) {
		t.Fatal("replaced incoming source accepted")
	}
}
func TestFreshLabelsAtOldLocation(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	p, e := s.plan("rename", []string{id}, "Temporary", "", "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	k := s.metaKey("collections", id)
	s.config.Metadata[k] = Meta{Notes: "later edit"}
	if e = s.undo(p.ID); e == nil {
		t.Fatal("overwrote changed labels")
	}
	if s.config.Metadata[k].Notes != "later edit" {
		t.Fatal("edit lost")
	}
	for _, st := range p.Steps {
		if existsFold(st.Source) || !existsFold(st.Dest) {
			t.Fatal("file changed before review")
		}
	}
}

func TestScanGenerationClockCollision(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	previous := now.Format(time.RFC3339Nano)
	for _, tick := range []time.Time{now, now, now.Add(-time.Hour)} {
		next := nextScanStamp(previous, tick)
		if next == previous {
			t.Fatal("stale review after clock collision")
		}
		previous = next
	}
}
