package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreationReadScope(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	request := func(method, id, stamp string) *httptest.ResponseRecorder {
		v := url.Values{"id": {id}, "at": {stamp}}
		w := httptest.NewRecorder()
		s.creationInfo(w, httptest.NewRequest(method, "/api/creation?"+v.Encode(), nil))
		return w
	}
	response := request("GET", id, s.scan.At)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "assets:CustomAssets/Pack/Models/test.obj") {
		t.Fatalf("missing link: %s", response.Body.String())
	}
	if request("POST", id, s.scan.At).Code != http.StatusMethodNotAllowed || request("GET", "assets:CustomAssets/Pack/Models/test.obj", s.scan.At).Code == 200 || request("GET", id, "stale").Code == 200 {
		t.Fatal("request accepted for stale or unsupported item")
	}
	old := s.scan.At
	s.scan.Cancelled = true
	if request("GET", id, old).Code == 200 {
		t.Fatal("cancelled scan accepted")
	}
	s.scan.Cancelled = false
	s.config.Library = t.TempDir()
	if request("GET", id, old).Code == 200 {
		t.Fatal("stale library switch accepted")
	}
}

func TestCreationVerifiedSource(t *testing.T) {
	s := fixture(t)
	const path = "Collections/Characters/Hero.json"
	id := itemID("collections", path)
	file := filepath.Join(s.config.Library, path)
	hash, err := fileHash(file)
	auditOK(t, err)
	add := func(when, root, status string, reuse bool) {
		p := Plan{ID: uid(), At: when, Action: "install", Status: status, Install: &InstallChange{Root: root, Packages: []InstallPackage{{ItemID: id, FileName: "C:\\User\\Private\\Hero.zip"}}, Files: []InstallFile{{Rel: path, Hash: hash}}}}
		if reuse {
			p.Install.ReusedFiles = p.Install.Files
			p.Install.Files = nil
		}
		auditOK(t, s.journal(p))
	}
	read := func() creationInstall {
		raw, e := s.readCreation(context.Background(), id, s.scan.At, true)
		auditOK(t, e)
		return raw.(creationInstall)
	}
	add("2026-09-11T00:00:00Z", t.TempDir(), "complete", false)
	add("2026-09-12T00:00:00Z", s.config.Library, "undone", false)
	add("2026-09-13T00:00:00Z", s.config.Library, "complete", true)
	if read().When != "" {
		t.Fatal("foreign, reused or undone save was attributed")
	}
	add("2026-09-10T00:00:00Z", s.config.Library, "complete", false)
	r := read()
	if len(r.Packages) != 1 || r.Packages[0] != "Hero.zip" || r.Changed || r.Incomplete {
		t.Fatalf("bad package result: %#v", r)
	}
	payload, e := os.ReadFile(file)
	auditOK(t, e)
	st, e := os.Stat(file)
	auditOK(t, e)
	changed := strings.Replace(string(payload), "test.obj", "tint.obj", 1)
	put(t, s.config.Library, path, []byte(changed))
	auditOK(t, os.Chtimes(file, st.ModTime(), st.ModTime()))
	if r = read(); !r.Changed || len(r.Packages) != 0 {
		t.Fatal("changed file incorrectly attributed despite same size and timestamp")
	}
	put(t, s.dir, "journal/incomplete.json", []byte("{"))
	if !read().Incomplete {
		t.Fatal("unreadable journal not flagged")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = s.readCreation(ctx, id, s.scan.At, true); e == nil {
		t.Fatal("cancel ignored")
	}
	put(t, s.config.Library, path, []byte("{"))
	if _, e = s.readCreation(context.Background(), id, s.scan.At, true); e == nil {
		t.Fatal("size change accepted")
	}
	s.doScan(s.config)
	raw, e := s.readCreation(context.Background(), id, s.scan.At, false)
	auditOK(t, e)
	b, _ := json.Marshal(raw)
	if !strings.Contains(string(b), "parseError") {
		t.Fatal("unreadable save passed")
	}
}

func TestCreationIndexedReferenceFallback(t *testing.T) {
	s := fixture(t)
	root, at := s.config.Library, s.scan.At
	refs := []string{"Pack/Models/test.obj", "PACK/MODELS/DUPLICATE.OBJ", "C:/archive/source.obj", "Missing/texture.png"}
	found, e := s.resolveSaveLinks(context.Background(), refs, "collections", root, at)
	auditOK(t, e)
	if len(found) != 2 || found["pack/models/test.obj"] != "assets:CustomAssets/Pack/Models/test.obj" || found["pack/models/duplicate.obj"] != "assets:CustomAssets/Pack/Models/duplicate.obj" {
		t.Fatal("incorrect direct or fallback associations", found)
	}
	if _, e = s.resolveSaveLinks(context.Background(), refs, "collections", root, "old"); e == nil {
		t.Fatal("stale index used")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = s.resolveSaveLinks(ctx, refs, "collections", root, at); e != context.Canceled {
		t.Fatal("interrupted check continued")
	}
}
