package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func collectionSite(t *testing.T, s *Studio) (*Sanctum, *atomic.Int32) {
	t.Helper()
	game, err := os.ReadFile(packageFixture(t, "Collection Pack", "", "collection asset"))
	if err != nil {
		t.Fatal(err)
	}
	var files atomic.Int32
	var site *httptest.Server
	site = httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/wilma/v1/releases/collection-one/manifest/":
			if r.Header.Get("Authorization") != "Bearer root-secret" {
				http.Error(out, "denied", 403)
				return
			}
			json.NewEncoder(out).Encode(SanctumManifest{Schema: 2, Release: "collection-one", Kind: "collection", Action: "install", Title: "A mixed collection", Page: site.URL + "/collections/mixed/", Items: []SanctumCollectionItem{
				{Release: "game-one", Action: "install", Kind: "game", Title: "A game entry", Ticket: "game-secret", Bytes: int64(len(game))},
				{Release: "broken-one", Action: "install", Kind: "game", Title: "Unavailable entry", Ticket: "broken-secret", Bytes: 10},
				{Release: "game-two", Action: "install", Kind: "game", Title: "Another game entry", Ticket: "second-secret", Bytes: int64(len(game))},
			}, Notes: []SanctumCollectionNote{{Title: "A mirrored guide", Page: site.URL + "/content/guide/", Reason: "Use the mirror on its content page."}}})
		case "/api/wilma/v1/releases/game-one/manifest/", "/api/wilma/v1/releases/game-two/manifest/":
			release := "game-one"
			ticket := "game-secret"
			if strings.Contains(r.URL.Path, "game-two") {
				release = "game-two"
				ticket = "second-secret"
			}
			if r.Header.Get("Authorization") != "Bearer "+ticket {
				http.Error(out, "denied", 403)
				return
			}
			json.NewEncoder(out).Encode(SanctumManifest{Schema: 1, Release: release, Action: "install", Kind: "game", Title: release, Creator: "Actual creator", Version: "one", Page: site.URL + "/content/" + release + "/", Files: []SanctumFile{{ID: "main", Name: "collection.wlsave", Size: int64(len(game)), SHA256: sanctumHash(game), URL: site.URL + "/file"}}})
		case "/api/wilma/v1/releases/broken-one/manifest/":
			http.Error(out, "unavailable", 410)
		case "/file":
			files.Add(1)
			http.ServeContent(out, r, "collection.wlsave", time.Time{}, bytes.NewReader(game))
		default:
			http.NotFound(out, r)
		}
	}))
	client := newSanctumClient(site.URL)
	client.Transport = site.Client().Transport
	w, err := newSanctumFor(s, site.URL, client)
	if err != nil {
		t.Fatal(err)
	}
	s.sanctum = w
	if err = w.setPreferences(SanctumPreferences{Enabled: true, Quick: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		w.close()
		deadline := time.Now().Add(5 * time.Second)
		for w.anyTaskRunning() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		s.cancelScan()
		site.Close()
	})
	return w, &files
}

func TestSanctumCollectionExplicitConfirmationPartialFailureAndIndividualUndo(t *testing.T) {
	s := fixture(t)
	w, downloads := collectionSite(t, s)
	if err := w.offer(SanctumRequest{Release: "collection-one", Action: "install", Ticket: "root-secret"}); err != nil {
		t.Fatal(err)
	}
	waitSanctum(t, w, "collection-review")
	if downloads.Load() != 0 {
		t.Fatal("download started before native collection confirmation")
	}
	raw, _ := json.Marshal(w.snapshot())
	if strings.Contains(string(raw), "secret") {
		t.Fatal("UI state leaked bearer tickets")
	}
	if err := w.confirmCollection(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		b := w.snapshot()["batch"].(*SanctumCollection)
		if b.State == "partial" {
			if b.Completed != 2 || b.Failed != 1 || b.Cancelled != 0 {
				t.Fatalf("wrong partial result: %+v", b)
			}
			if b.Items[0].JobID == "" || b.Items[2].JobID == "" {
				t.Fatal("missing individual receipts")
			}
			w.mu.Lock()
			history := append([]SanctumJob{}, w.history...)
			w.mu.Unlock()
			found := false
			for _, job := range history {
				if job.BatchID == b.ID && job.Phase == "complete" && job.Creator == "Actual creator" && job.CanUndo {
					found = true
				}
			}
			if !found {
				t.Fatal("completed entry lost author or undo record")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("collection did not finish: %+v", w.snapshot()["batch"])
}

func TestSanctumCollectionCancelKeepsCompletedEntryAndOtherRequests(t *testing.T) {
	w := &Sanctum{done: make(chan struct{}), batch: &SanctumCollection{ID: "collection-a", State: "running", Items: []SanctumCollectionItem{{Status: "complete"}, {Status: "queued"}}}}
	w.current = &SanctumJob{ID: "finished", Phase: "complete", BatchID: "collection-a", BatchIndex: 0}
	w.queue = []SanctumRequest{{Release: "second", Action: "install", BatchID: "collection-a", BatchIndex: 1}, {Release: "unrelated", Action: "store"}}
	if err := w.cancelCollection(); err != nil {
		t.Fatal(err)
	}
	if w.current.Phase != "complete" || w.batch.Completed != 1 || w.batch.Cancelled != 1 || w.batch.State != "partial" || len(w.queue) != 1 || w.queue[0].Release != "unrelated" {
		t.Fatal("cancellation touched completed or unrelated content")
	}
}

func TestSanctumCollectionRejectsNestedUntrustedAndDuplicateRequests(t *testing.T) {
	q := SanctumRequest{Release: "collection-a", Action: "store"}
	base := SanctumManifest{Schema: 2, Release: q.Release, Action: "store", Kind: "collection", Title: "A set", Page: sanctumOrigin + "/collections/a/", Items: []SanctumCollectionItem{{Release: "one", Action: "store", Kind: "game", Title: "One", Ticket: "scoped-secret", Bytes: 100}}}
	if _, err := validateSanctumCollection(sanctumOrigin, q, base); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []func(*SanctumManifest){
		func(m *SanctumManifest) { m.Page = "https://evil.example/" },
		func(m *SanctumManifest) { m.Items = append(m.Items, m.Items[0]) },
		func(m *SanctumManifest) { m.Items[0].Release = "collection-nested" },
		func(m *SanctumManifest) { m.Items[0].Action = "install" },
		func(m *SanctumManifest) { m.Items[0].Ticket = "bad\r\nheader" },
	} {
		m := base
		m.Items = append([]SanctumCollectionItem{}, base.Items...)
		mutation(&m)
		if _, err := validateSanctumCollection(sanctumOrigin, q, m); err == nil {
			t.Fatal("accepted unsafe collection")
		}
	}
}

func TestSanctumCollectionManifestNetworkUsesRootBearerOnce(t *testing.T) {
	s := fixture(t)
	w, _ := collectionSite(t, s)
	m, err := fetchSanctumManifest(context.Background(), w.client, w.origin, SanctumRequest{Release: "collection-one", Action: "install", Ticket: "root-secret"})
	if err != nil || len(m.Items) != 3 {
		t.Fatalf("manifest: %v %+v", err, m)
	}
}

func TestSanctumCollectionStoreAndMediaWithoutGameFolder(t *testing.T) {
	s, err := newStudio(filepath.Join(t.TempDir(), "profile"))
	if err != nil {
		t.Fatal(err)
	}
	media := t.TempDir()
	if err = s.connect("media", media); err != nil {
		t.Fatal(err)
	}
	game, err := os.ReadFile(packageFixture(t, "Stored Collection", "", "mesh"))
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(incomingPNG(t, t.TempDir(), "page.png", 16, 20))
	if err != nil {
		t.Fatal(err)
	}
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/wilma/v1/releases/collection-mixed/manifest/" {
			json.NewEncoder(out).Encode(SanctumManifest{Schema: 2, Release: "collection-mixed", Action: "store", Kind: "collection", Title: "A mixed set", Page: server.URL + "/collections/mixed/", Items: []SanctumCollectionItem{
				{Release: "game", Action: "store", Kind: "game", Title: "Game package", Ticket: "game-ticket", Bytes: int64(len(game))},
				{Release: "media", Action: "save", Kind: "media", Title: "Artwork", Ticket: "media-ticket", Bytes: int64(len(image))},
			}})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/wilma/") {
			id, kind, action, name, data := "game", "game", "store", "package.wlsave", game
			if strings.Contains(r.URL.Path, "/media/") {
				id = "media"
				kind = "media"
				action = "save"
				name = "page.png"
				data = image
			}
			json.NewEncoder(out).Encode(SanctumManifest{Schema: 1, Release: id, Action: action, Kind: kind, Title: id, Creator: "Original artist", Version: "one", Page: server.URL + "/content/" + id, Files: []SanctumFile{{ID: "main", Name: name, Size: int64(len(data)), SHA256: sanctumHash(data), URL: server.URL + "/files/" + id}}})
			return
		}
		data := game
		if strings.HasSuffix(r.URL.Path, "media") {
			data = image
		}
		http.ServeContent(out, r, "file", time.Time{}, bytes.NewReader(data))
	}))
	client := newSanctumClient(server.URL)
	client.Transport = server.Client().Transport
	w, err := newSanctumFor(s, server.URL, client)
	if err != nil {
		t.Fatal(err)
	}
	s.sanctum = w
	t.Cleanup(func() {
		w.close()
		deadline := time.Now().Add(5 * time.Second)
		for w.anyTaskRunning() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		s.cancelScan()
		server.Close()
	})
	if err = w.setPreferences(SanctumPreferences{Enabled: true, Quick: true}); err != nil {
		t.Fatal(err)
	}
	if err = w.offer(SanctumRequest{Release: "collection-mixed", Action: "store", Ticket: "root"}); err != nil {
		t.Fatal(err)
	}
	waitSanctum(t, w, "collection-review")
	if err = w.confirmCollection(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		batch := w.snapshot()["batch"].(*SanctumCollection)
		if batch.State == "complete" {
			if batch.Completed != 2 || s.config.Library != "" {
				t.Fatal("wrong destinations or collection result")
			}
			files, err := os.ReadDir(filepath.Join(media, "media"))
			if err != nil || len(files) != 1 {
				t.Fatalf("media not saved: %v", err)
			}
			return
		}
		if batch.State == "partial" {
			t.Fatalf("mixed collection failed: %+v", batch)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("mixed collection did not finish: %+v", w.snapshot()["batch"])
}
