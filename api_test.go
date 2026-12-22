package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalAPIIsolation(t *testing.T) {
	s := fixture(t)
	url, srv, e := s.serve()
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	origin := strings.Split(url, "/?")[0]
	r, e := http.Get(origin + "/api/status")
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("unauthed status", r.StatusCode)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	r, e = client.Get(url)
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	r, e = client.Get(origin + "/api/status")
	if e != nil {
		t.Fatal(e)
	}
	var d map[string]any
	if e = json.NewDecoder(r.Body).Decode(&d); e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if d["library"] != s.config.Library {
		t.Fatal(d)
	}
	r, e = client.Post(origin+"/api/action", "application/json", strings.NewReader(`{"action":"scan"}`))
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("cross-site write allowed")
	}
	req, _ := http.NewRequest("POST", origin+"/api/action", strings.NewReader(`{"action":"inspect","id":"collections:Collections/Characters/Hero.json"}`))
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	r, e = client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || !strings.Contains(string(b), "references") {
		t.Fatal(r.StatusCode, string(b))
	}
	req, _ = http.NewRequest("GET", origin+"/api/status", nil)
	req.Host = "malicious.example"
	r, e = client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("DNS rebinding host accepted")
	}
}
func TestDuplicateUndoPreservesOriginalNotes(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	key := s.metaKey("collections", id)
	s.config.Metadata[key] = Meta{Notes: "before"}
	p, e := s.plan("duplicate", []string{id}, "Copy", "", "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	s.config.Metadata[key] = Meta{Notes: "new notes"}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if s.config.Metadata[key].Notes != "new notes" {
		t.Fatal("undo overwrote original notes")
	}
}
func TestBulkMetadataAndMediaMove(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Media, "Comic/Page.jpg", []byte("image"))
	s.doScan(s.config)
	id := "media:Comic/Page.jpg"
	p, e := s.plan("move", []string{id}, "", "Series/Chapter", "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.commit(p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(s.config.Media, "Series/Chapter/Page.jpg")); e != nil {
		t.Fatal(e)
	}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.connect("media", filepath.Join(s.config.Library, "Collections")); e == nil {
		t.Fatal("media root overlapped game root")
	}
}
