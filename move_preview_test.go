package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMovePreviewLeavesStatusResponsive(t *testing.T) {
	s := fixture(t)
	url, srv, e := s.serve()
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 2 * time.Second}
	r, e := client.Get(url)
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	t.Cleanup(func() {
		close(release)
		if e := <-done; e != nil {
			t.Error(e)
		}
	})
	var once sync.Once
	go func() {
		_, e := s.planNamesContext(context.Background(), "move", []string{"collections:Collections/Characters/Hero.json"}, "", "Collections/Props", "", nil, func(int, int, string) error {
			once.Do(func() { close(entered); <-release })
			return nil
		})
		done <- e
	}()
	<-entered
	// A slow file check must not hold the mutex used by the real status route.
	r, e = client.Get(strings.Split(url, "/?")[0] + "/api/status")
	if e != nil {
		t.Fatal("status blocked during preview:", e)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatal("status unavailable", r.StatusCode)
	}
}

func TestMovePreviewCancellationAndByteProgress(t *testing.T) {
	s := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bytesShown := false
	_, e := s.planNamesContext(ctx, "move", []string{"collections:Collections/Characters/Hero.json"}, "", "Collections/Props", "", nil, func(_, _ int, msg string) error {
		if strings.Contains(msg, " MB") {
			bytesShown = true
			cancel()
		}
		return ctx.Err()
	})
	if !errors.Is(e, context.Canceled) || !bytesShown {
		t.Fatal("cancellation or byte progress failed", e)
	}
	if len(s.plans) != 0 {
		t.Fatal("cancelled preview was published")
	}
	if _, e := os.Stat(filepath.Join(s.config.Library, "Collections/Characters/Hero.json")); e != nil {
		t.Fatal("preview changed source", e)
	}
	if _, e := os.Stat(filepath.Join(s.config.Library, "Collections/Props/Hero.json")); !os.IsNotExist(e) {
		t.Fatal("preview moved a file")
	}
}

func TestMovePreviewRejectsChangedIndexAndLabels(t *testing.T) {
	for _, change := range []string{"index", "labels"} {
		t.Run(change, func(t *testing.T) {
			s := fixture(t)
			id := "collections:Collections/Characters/Hero.json"
			var once sync.Once
			_, e := s.planNamesContext(context.Background(), "move", []string{id}, "", "Collections/Props", "", nil, func(int, int, string) error {
				once.Do(func() {
					s.mu.Lock()
					defer s.mu.Unlock()
					if change == "index" {
						s.scan.At = "a newer index"
					} else {
						s.config.Metadata[s.metaKey("collections", id)] = Meta{Notes: "changed while checking"}
					}
				})
				return nil
			})
			if e == nil || len(s.plans) != 0 {
				t.Fatal("stale preview was published")
			}
		})
	}
}

func TestMovePreviewChecksAllCollisionsBeforeHashing(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/Characters/Second.json", []byte("second"))
	put(t, s.config.Library, "Collections/Props/sEcOnD.JsOn", []byte("occupied"))
	s.doScan(s.config)
	reads := 0
	_, e := s.planNamesContext(context.Background(), "move", []string{"collections:Collections/Characters/Hero.json", "collections:Collections/Characters/Second.json"}, "", "Collections/Props", "", nil, func(_, _ int, msg string) error {
		if strings.HasPrefix(msg, "Verifying ") {
			reads++
		}
		return nil
	})
	if e == nil || !strings.Contains(e.Error(), "Destination already exists") || reads != 0 {
		t.Fatal("collision required unnecessary file reads", reads, e)
	}
}

func TestBulkMovePreviewSkipsItemsAtDestinationAndPreservesPairs(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/Props/Second.json", []byte("second json"))
	put(t, s.config.Library, "Collections/Props/Second.PNG", []byte("second preview"))
	s.doScan(s.config)
	ids := []string{"collections:Collections/Characters/Hero.json", "collections:Collections/Props/Second.json"}
	j, e := s.startMovePreview(ids, "Collections/Characters")
	if e != nil {
		t.Fatal(e)
	}
	done := awaitJob(t, s, j.ID)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	p := done.Result["plan"].(Plan)
	if p.Skipped != 1 || len(p.Items) != 1 || len(p.Steps) != 2 || p.Steps[0].Hash == "" {
		t.Fatal("invalid paired move preview", p)
	}
	if _, e := s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	if s.scan.Running {
		t.Fatal("move unnecessarily started a complete asset scan")
	}
	if moved, e := s.get("collections:Collections/Characters/Second.json"); e != nil || moved.Preview != "Collections/Characters/Second.PNG" {
		t.Fatal("moved pair was not reflected in the live index", moved, e)
	}
	for _, st := range p.Steps {
		h, e := fileHash(st.Dest)
		if e != nil || h != st.Hash {
			t.Fatal("moved pair bytes changed", e)
		}
	}
	if e := s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(s.config.Library, "Collections/Characters/Hero.json")); e != nil {
		t.Fatal("already placed file was affected", e)
	}
}

func TestMovePreviewCancelJobAndSelectionLimit(t *testing.T) {
	s := fixture(t)
	path := filepath.Join(s.config.Library, "Collections/Characters/Hero.json")
	if e := os.Truncate(path, 256<<20); e != nil {
		t.Fatal(e)
	}
	s.doScan(s.config)
	j, e := s.startMovePreview([]string{"collections:Collections/Characters/Hero.json"}, "Collections/Props")
	if e != nil {
		t.Fatal(e)
	}
	cancelled, e := s.getJob(j.ID, true)
	if e != nil || cancelled.Status != "cancelled" || cancelled.Result != nil {
		t.Fatal("cancellation was not immediate", cancelled, e)
	}
	if _, e := s.startMovePreview(make([]string, 501), "Collections/Props"); e == nil {
		t.Fatal("oversized selection accepted")
	}
}

func TestCreatedFoldersAreImmediatelyReadyForMoves(t *testing.T) {
	s := fixture(t)
	at, assetCount, assetBytes := s.scan.At, s.scan.Counts["assets"], s.scan.Bytes["assets"]
	created, e := s.createFolders("collections", "Collections", []string{"New folder"})
	if e != nil || len(created) != 1 || s.scan.Running || s.scan.At == at {
		t.Fatal("folder was not ready immediately", created, e)
	}
	found := false
	for _, folder := range s.scan.Folders["collections"] {
		if folder == "Collections/New folder" {
			found = true
		}
	}
	if !found || s.scan.Counts["assets"] != assetCount || s.scan.Bytes["assets"] != assetBytes {
		t.Fatal("folder creation changed the asset index or omitted the folder")
	}
	if _, e := s.plan("move", []string{"collections:Collections/Characters/Hero.json"}, "", "Collections/New folder", ""); e != nil {
		t.Fatal("new folder could not be used for a move", e)
	}
	if len(s.scan.Folders["media"]) == 0 || s.scan.Folders["media"][0] != "" {
		t.Fatal("media root was not normalised")
	}
	if _, e := s.createFolders("media", "", []string{"Album"}); e != nil {
		t.Fatal(e)
	}
	if len(s.scan.Folders["media"]) != 2 || s.scan.Folders["media"][1] != "Album" {
		t.Fatal("new media folder was not indexed")
	}
}

func BenchmarkBulkMovePreview(b *testing.B) {
	s, e := newStudio(filepath.Join(b.TempDir(), "profile"))
	if e != nil {
		b.Fatal(e)
	}
	s.config.Library = filepath.Join(b.TempDir(), "library")
	source := filepath.Join(s.config.Library, "Collections", "Unsorted")
	dest := filepath.Join(s.config.Library, "Collections", "Organised")
	os.MkdirAll(source, 0700)
	os.MkdirAll(dest, 0700)
	ids := make([]string, 100)
	body := make([]byte, 64<<10)
	for i := range ids {
		name := fmt.Sprintf("Item%03d", i)
		for _, ext := range []string{".json", ".png"} {
			if e := os.WriteFile(filepath.Join(source, name+ext), body, 0600); e != nil {
				b.Fatal(e)
			}
		}
		ids[i] = "collections:Collections/Unsorted/" + name + ".json"
	}
	for i := 0; i < 6248; i++ {
		if e := os.WriteFile(filepath.Join(dest, fmt.Sprintf("Existing%05d.json", i)), []byte("{}"), 0600); e != nil {
			b.Fatal(e)
		}
	}
	s.doScan(s.config)
	b.SetBytes(int64(len(body) * len(ids) * 2))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p, e := s.plan("move", ids, "", "Collections/Organised", "")
		if e != nil {
			b.Fatal(e)
		}
		s.mu.Lock()
		delete(s.plans, p.ID)
		s.mu.Unlock()
	}
}
