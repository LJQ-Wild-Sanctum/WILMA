package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func awaitScan(t *testing.T, s *Studio) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		running := s.scan.Running
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("scan did not finish")
}

func TestScanCancellationKeepsSavedWorkAndRestarts(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "CustomAssets/Pack/Textures/Cached.png", dimensionPNG(t, 13, 17))
	s.doScan(s.config)
	id := "collections:Collections/Characters/Hero.json"
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Notes: "Keep these notes"}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	settingsBefore, _ := os.ReadFile(filepath.Join(s.dir, "settings.json"))
	cacheBefore, _ := os.ReadFile(filepath.Join(s.dir, "image-index-cache.json"))
	before := s.scan
	// Model a filesystem read that has not returned yet. Cancellation must not
	// wait for that read, and its worker must be harmless when it eventually runs.
	s.mu.Lock()
	old := s.newScanLocked()
	s.mu.Unlock()
	put(t, s.config.Library, "Collections/Characters/New.json", []byte(`{}`))
	if !s.cancelScan() || s.scan.Running || !s.scan.Cancelled {
		t.Fatal("scan did not stop")
	}
	if s.scan.At != before.At || len(s.scan.Items) != len(before.Items) {
		t.Fatal("cancellation replaced completed results")
	}
	settingsAfter, _ := os.ReadFile(filepath.Join(s.dir, "settings.json"))
	cacheAfter, _ := os.ReadFile(filepath.Join(s.dir, "image-index-cache.json"))
	if !bytes.Equal(settingsBefore, settingsAfter) || !bytes.Equal(cacheBefore, cacheAfter) {
		t.Fatal("cancellation changed saved profile or image cache")
	}
	if err := s.startScan(); err != nil {
		t.Fatal(err)
	}
	awaitScan(t, s)
	if s.scan.Cancelled || s.scan.Counts["collections"] != before.Counts["collections"]+1 || s.scan.CachedImages != 1 {
		t.Fatal("restart did not finish with the cached image and newly added save", s.scan.Counts, s.scan.CachedImages)
	}
	completedAt := s.scan.At
	cacheCompleted, _ := os.ReadFile(filepath.Join(s.dir, "image-index-cache.json"))
	s.scanFiles(s.config, false, old)
	cacheAfterStaleWorker, _ := os.ReadFile(filepath.Join(s.dir, "image-index-cache.json"))
	if s.scan.At != completedAt || !bytes.Equal(cacheCompleted, cacheAfterStaleWorker) {
		t.Fatal("cancelled worker replaced a newer scan")
	}
	if s.config.Metadata[s.metaKey("collections", id)].Notes != "Keep these notes" {
		t.Fatal("saved notes were lost")
	}
}

func TestScanCancelAfterMediaSwitchCannotReuseOldPaths(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Media, "old.mp4", []byte("old media"))
	s.doScan(s.config)
	gameCount := s.scan.Counts["collections"]
	s.config.Media = t.TempDir()
	s.mu.Lock()
	run := s.newScanLocked()
	s.mu.Unlock()
	if !s.cancelScan() {
		t.Fatal("cancel failed")
	}
	for _, it := range s.scan.Items {
		if it.Kind == "media" {
			t.Fatal("old media path escaped into the newly selected library", it.Path)
		}
	}
	if s.scan.Counts["media"] != 0 || s.scan.Counts["collections"] != gameCount {
		t.Fatal("unrelated game results were lost")
	}
	s.scanFiles(s.config, true, run)
	if s.scan.Running || !s.scan.Cancelled {
		t.Fatal("late media worker revived the cancelled scan")
	}
}

func TestScanCancelAPIAndRestart(t *testing.T) {
	s := fixture(t)
	url, srv, err := s.serve()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	response, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	origin := strings.Split(url, "/?")[0]
	s.mu.Lock()
	old := s.newScanLocked()
	s.mu.Unlock()
	request, _ := http.NewRequest("POST", origin+"/api/action", strings.NewReader(`{"action":"cancelscan"}`))
	request.Header.Set("Origin", origin)
	request.Header.Set("Content-Type", "application/json")
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]bool
	err = json.NewDecoder(response.Body).Decode(&result)
	response.Body.Close()
	if err != nil || response.StatusCode != 200 || !result["cancelled"] || old.ctx.Err() == nil {
		t.Fatal("cancel API failed", result, err)
	}
	response, err = client.Get(origin + "/api/progress")
	if err != nil {
		t.Fatal(err)
	}
	var progress struct {
		Running   bool `json:"running"`
		Cancelled bool `json:"cancelled"`
	}
	err = json.NewDecoder(response.Body).Decode(&progress)
	response.Body.Close()
	if err != nil || progress.Running || !progress.Cancelled {
		t.Fatal("cancelled state missing from progress", progress, err)
	}
	if s.cancelScan() {
		t.Fatal("repeat cancel should be harmless")
	}
	if err := s.startScan(); err != nil {
		t.Fatal(err)
	}
	awaitScan(t, s)
	s.scanFiles(s.config, false, old)
	if s.scan.Cancelled || s.scan.Running {
		t.Fatal("scan could not be restarted")
	}
}
