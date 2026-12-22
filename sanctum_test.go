package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sanctumTestSite struct {
	server    *httptest.Server
	mu        sync.Mutex
	manifest  SanctumManifest
	content   []byte
	downloads atomic.Int32
}

func sanctumHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func sanctumSite(t *testing.T, s *Studio, kind, name string, b []byte) (*Sanctum, *sanctumTestSite) {
	t.Helper()
	site := &sanctumTestSite{content: b}
	site.server = httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		site.mu.Lock()
		m := site.manifest
		data := append([]byte{}, site.content...)
		site.mu.Unlock()
		switch r.URL.Path {
		case "/api/wilma/v1/releases/release-one/manifest/":
			out.Header().Set("Content-Type", "application/json")
			json.NewEncoder(out).Encode(m)
		case "/file":
			site.downloads.Add(1)
			http.ServeContent(out, r, "content", time.Time{}, bytes.NewReader(data))
		default:
			http.NotFound(out, r)
		}
	}))
	site.manifest = SanctumManifest{Schema: 1, Release: "release-one", Kind: kind, Title: "The quiet library", Creator: "Test creator", Version: "1", Page: site.server.URL + "/content/release-one/", Files: []SanctumFile{{ID: "file-one", Name: name, Size: int64(len(b)), SHA256: sanctumHash(b), URL: site.server.URL + "/file"}}}
	client := newSanctumClient(site.server.URL)
	client.Transport = site.server.Client().Transport
	w, e := newSanctumFor(s, site.server.URL, client)
	if e != nil {
		t.Fatal(e)
	}
	s.sanctum = w
	if e = w.setPreferences(SanctumPreferences{Enabled: true, Quick: true}); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		w.close()
		deadline := time.Now().Add(5 * time.Second)
		for w.anyTaskRunning() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		s.cancelScan()
		site.server.Close()
	})
	return w, site
}
func waitSanctum(t *testing.T, w *Sanctum, phase string) SanctumJob {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		v := w.snapshot()
		if j, ok := v["current"].(*SanctumJob); ok && j != nil {
			if j.Phase == phase {
				return *j
			}
			if j.Phase == "failed" || j.Phase == "cancelled" {
				t.Fatalf("waiting for %s: %s: %s", phase, j.Phase, j.Error)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("waiting for %s: %+v", phase, w.snapshot()["current"])
	return SanctumJob{}
}
func requestSanctum(t *testing.T, w *Sanctum, kind string) {
	t.Helper()
	action := "install"
	if kind == "media" {
		action = "save"
	}
	if e := w.offer(SanctumRequest{Action: action, Release: "release-one", Ticket: "temporary-secret"}); e != nil {
		t.Fatal(e)
	}
}
func waitSanctumIdle(t *testing.T, s *Studio) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		running := s.scan.Running
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan did not finish")
}

func TestSanctumGameInstallRepeatUpdateAndUndo(t *testing.T) {
	s := fixture(t)
	originalRoot := s.config.Library
	originalMedia := s.config.Media
	b, e := os.ReadFile(packageFixture(t, "Website Pack", "", "original asset"))
	if e != nil {
		t.Fatal(e)
	}
	w, site := sanctumSite(t, s, "game", "pack.wlsave", b)
	requestSanctum(t, w, "game")
	first := waitSanctum(t, w, "complete")
	if first.Added != 5 || first.Record == "" || !first.CanUndo || len(first.Paths) != 5 || first.ItemKind != "collections" {
		t.Fatalf("bad installation receipt: %+v", first)
	}
	if s.config.Library != originalRoot || s.config.Media != originalMedia {
		t.Fatal("website install replaced connected folders")
	}
	asset := filepath.Join(originalRoot, "CustomAssets/Website Pack/Models/mesh.obj")
	if got, _ := os.ReadFile(asset); string(got) != "original asset" {
		t.Fatal("wrong installed bytes")
	}
	requestSanctum(t, w, "game")
	repeat := waitSanctumDifferent(t, w, first.ID, "complete")
	if !repeat.Already || site.downloads.Load() != 1 || repeat.Record != first.Record {
		t.Fatalf("repeat was not verified and reused: %+v", repeat)
	}
	updated, _ := os.ReadFile(packageFixture(t, "Website Pack", "", "updated asset"))
	site.mu.Lock()
	site.content = updated
	site.manifest.Version = "2"
	site.manifest.Files[0].Size = int64(len(updated))
	site.manifest.Files[0].SHA256 = sanctumHash(updated)
	site.mu.Unlock()
	requestSanctum(t, w, "game")
	review := waitSanctumDifferent(t, w, repeat.ID, "update-review")
	if got, _ := os.ReadFile(asset); string(got) != "original asset" {
		t.Fatal("unconfirmed update changed a file")
	}
	if e = w.planGame(review.ID, true, true); e != nil {
		t.Fatal(e)
	}
	last := waitSanctum(t, w, "complete")
	if last.Changed != 1 || last.Reused != 4 || last.Record == first.Record {
		t.Fatalf("wrong update: %+v", last)
	}
	if got, _ := os.ReadFile(asset); string(got) != "updated asset" {
		t.Fatal("update did not publish")
	}
	if e = w.undoCurrent(); e != nil {
		t.Fatal(e)
	}
	waitSanctum(t, w, "undone")
	if got, _ := os.ReadFile(asset); string(got) != "original asset" {
		t.Fatal("undo did not restore original asset")
	}
	for _, file := range []string{"sanctum-history.json", "sanctum-preferences.json"} {
		data, e := os.ReadFile(filepath.Join(s.dir, file))
		if e != nil || bytes.Contains(data, []byte("temporary-secret")) || bytes.Contains(data, []byte("\"ticket\"")) {
			t.Fatal("secret persisted", file, e)
		}
	}
	s.packageMu.Lock()
	p := s.packageBook.Items[0]
	s.packageMu.Unlock()
	if p.Source != "Wild Sanctum" || p.SourceRelease != "release-one" {
		t.Fatal("lost package source")
	}
}
func waitSanctumDifferent(t *testing.T, w *Sanctum, prior, phase string) SanctumJob {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		v := w.snapshot()["current"].(*SanctumJob)
		if v != nil && v.ID != prior {
			if v.Phase == phase {
				return *v
			}
			if v.Phase == "failed" || v.Phase == "cancelled" {
				t.Fatalf("%s: %s", v.Phase, v.Error)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("waiting for new %s: %+v", phase, w.snapshot()["current"])
	return SanctumJob{}
}

func TestSanctumMediaComicWithoutGameAndUndo(t *testing.T) {
	s, e := newStudio(filepath.Join(t.TempDir(), "profile"))
	if e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	if e = s.connect("media", root); e != nil {
		t.Fatal(e)
	}
	imageFile := incomingPNG(t, t.TempDir(), "page.png", 16, 20)
	imageBytes, _ := os.ReadFile(imageFile)
	zpath := archiveFixture(t, map[string][]byte{"Chapter 1/page10.png": imageBytes, "Chapter 1/page2.png": imageBytes, "Chapter 1/page1.png": imageBytes})
	b, _ := os.ReadFile(zpath)
	w, site := sanctumSite(t, s, "media", "comic.zip", b)
	requestSanctum(t, w, "media")
	first := waitSanctum(t, w, "complete")
	if s.config.Library != "" || first.Added != 3 || first.ItemKind != "media" || first.Record == "" || !first.CanUndo {
		t.Fatalf("media-only install failed: %+v", first)
	}
	if len(first.Paths) != 3 || !strings.HasSuffix(first.Paths[0], "page1.png") || !strings.HasSuffix(first.Paths[1], "page2.png") || !strings.HasSuffix(first.Paths[2], "page10.png") {
		t.Fatal("comic page order lost", first.Paths)
	}
	for _, p := range first.Paths {
		got, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(got, imageBytes) || !strings.Contains(p, filepath.Join("The quiet library", "Chapter 1")) {
			t.Fatal("comic folder or bytes lost", p, e)
		}
	}
	requestSanctum(t, w, "media")
	repeat := waitSanctumDifferent(t, w, first.ID, "complete")
	if !repeat.Already || site.downloads.Load() != 1 {
		t.Fatal("comic was duplicated")
	}
	if e = w.undoCurrent(); e != nil {
		t.Fatal(e)
	}
	waitSanctum(t, w, "undone")
	for _, p := range first.Paths {
		if _, e = os.Stat(p); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("undo retained imported file", p, e)
		}
	}
	w.mu.Lock()
	for _, h := range w.history {
		if h.Record == first.Record && h.CanUndo {
			t.Error("an alias can undo an already undone installation")
		}
	}
	w.mu.Unlock()
	requestSanctum(t, w, "media")
	again := waitSanctumDifferent(t, w, repeat.ID, "complete")
	if again.Already || again.Added != 3 {
		t.Fatal("undone media was treated as installed", again)
	}
}

func TestSanctumManualReviewAndChangedDestination(t *testing.T) {
	s := fixture(t)
	b, _ := os.ReadFile(packageFixture(t, "Manual Pack", "", "mesh"))
	w, _ := sanctumSite(t, s, "game", "pack.wlsave", b)
	if e := w.setPreferences(SanctumPreferences{Enabled: true, Quick: false}); e != nil {
		t.Fatal(e)
	}
	requestSanctum(t, w, "game")
	j := waitSanctum(t, w, "review")
	if len(j.Paths) == 0 {
		t.Fatal("no destinations")
	}
	for _, p := range j.Paths {
		if _, e := os.Stat(p); e == nil {
			t.Fatal("review wrote destination", p)
		}
	}
	if s.mutationAllowed("connect") == nil || s.mutationAllowed("trash") == nil {
		t.Fatal("pending review did not protect destinations")
	}
	put(t, s.config.Library, "Collections/Manual Pack.json", []byte("saved after review"))
	if e := w.commit(j.ID); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur := w.snapshot()["current"].(*SanctumJob)
		if cur.Phase == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cur := w.snapshot()["current"].(*SanctumJob)
	if cur.Phase != "failed" {
		t.Fatal("changed destination was accepted", cur)
	}
	got, _ := os.ReadFile(filepath.Join(s.config.Library, "Collections/Manual Pack.json"))
	if string(got) != "saved after review" {
		t.Fatal("changed destination was overwritten")
	}
}

func TestSanctumURIAndNetworkBoundary(t *testing.T) {
	for _, raw := range []string{"wilma://install/release_1-2", "wilma://save/12?ticket=abc%2Bdef"} {
		if _, e := parseSanctumURI(raw); e != nil {
			t.Fatal(raw, e)
		}
	}
	for _, raw := range []string{"wilma://install/../file", "wilma://install/%2fetc", "wilma://user@install/id", "wilma://install/id#fragment", "wilma://install/id?url=https://evil.test", "wilma://save/id?ticket=one&ticket=two", "wilma://save/id?ticket=%0Asecret", "wilma://save/id/extra", "wilma-test://install/id", "wilma://install/-id"} {
		if _, e := parseSanctumURI(raw); e == nil {
			t.Fatal("accepted unsafe URI", raw)
		}
	}
	for _, raw := range []string{"http://beta.wild-sanctum.com/file", "https://127.0.0.1/file", "https://evil.test/file", "https://beta.wild-sanctum.com.evil.test/file", "https://user@beta.wild-sanctum.com/file", "https://beta.wild-sanctum.com:444/file"} {
		if _, e := allowedSanctumURL(sanctumOrigin, raw, true); e == nil {
			t.Fatal("accepted foreign address", raw)
		}
	}
	for _, raw := range []string{"/file", "https://f005.backblazeb2.com/file", "https://abc.r2.cloudflarestorage.com/file"} {
		if _, e := allowedSanctumURL(sanctumOrigin, raw, true); e != nil {
			t.Fatal(raw, e)
		}
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.1.1", "100.64.0.1", "::1", "fc00::1", "::ffff:192.168.0.1"} {
		if publicSanctumIP(net.ParseIP(ip)) {
			t.Fatal("accepted local IP", ip)
		}
	}
	if !publicSanctumIP(net.ParseIP("1.1.1.1")) {
		t.Fatal("rejected public IP")
	}
}

func TestSanctumDownloadResumeFallbackIntegrityAndCancel(t *testing.T) {
	data := bytes.Repeat([]byte("verified content"), 1000)
	for _, mode := range []string{"range", "no-range", "bad-hash", "bad-range", "truncated", "corrupt-cache", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			var sawRange atomic.Bool
			server := httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
				sawRange.Store(r.Header.Get("Range") == "bytes=123-")
				if mode == "cancel" {
					out.Header().Set("Content-Length", fmt.Sprint(len(data)))
					out.Write(data[:123])
					out.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				if mode == "range" || mode == "bad-range" {
					header := fmt.Sprintf("bytes 123-%d/%d", len(data)-1, len(data))
					if mode == "bad-range" {
						header = "bytes 122-200/300"
					}
					out.Header().Set("Content-Range", header)
					out.WriteHeader(206)
					out.Write(data[123:])
					return
				}
				if mode == "truncated" {
					out.Header().Set("Content-Length", fmt.Sprint(len(data)))
					out.Write(data[:123])
					return
				}
				out.Write(data)
			}))
			defer server.Close()
			f := SanctumFile{Name: "file.png", Size: int64(len(data)), SHA256: sanctumHash(data), URL: server.URL}
			if mode == "bad-hash" {
				f.SHA256 = strings.Repeat("0", 64)
			}
			cache := t.TempDir()
			if mode == "range" || mode == "no-range" || mode == "bad-range" {
				put(t, cache, f.SHA256+".download.part", data[:123])
			}
			if mode == "corrupt-cache" {
				put(t, cache, f.SHA256+".download", bytes.Repeat([]byte("!"), len(data)))
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p, e := downloadSanctumFile(ctx, server.Client(), f, cache, func(n int64) {
				if mode == "cancel" && n >= 123 {
					cancel()
				}
			})
			if mode == "bad-hash" || mode == "bad-range" || mode == "truncated" || mode == "cancel" {
				if e == nil {
					t.Fatal("accepted invalid or cancelled file")
				}
				if mode == "cancel" && !errors.Is(e, context.Canceled) {
					t.Fatal("cancellation lost", e)
				}
				if _, e = os.Stat(filepath.Join(cache, f.SHA256+".download")); e == nil {
					t.Fatal("published incomplete content")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			got, _ := os.ReadFile(p)
			if !bytes.Equal(got, data) {
				t.Fatal("wrong final bytes")
			}
			if (mode == "range" || mode == "no-range") && !sawRange.Load() {
				t.Fatal("partial download was not resumed")
			}
		})
	}
}

func TestSanctumMediaZIPGuards(t *testing.T) {
	for _, name := range []string{"../outside.png", "chapter/../../outside.png", "chapter/CON.png", "chapter/setup.exe"} {
		t.Run(strings.ReplaceAll(name, "/", "_"), func(t *testing.T) {
			p := archiveFixture(t, map[string][]byte{name: []byte("image")})
			if _, e := extractSanctumMediaZIP(context.Background(), p, t.TempDir()); e == nil {
				t.Fatal("accepted unsafe media archive", name)
			}
		})
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"Page.png", "page.png"} {
		f, _ := z.Create(name)
		f.Write([]byte("image"))
	}
	z.Close()
	p := filepath.Join(t.TempDir(), "duplicate.zip")
	os.WriteFile(p, b.Bytes(), 0600)
	if _, e := extractSanctumMediaZIP(context.Background(), p, t.TempDir()); e == nil {
		t.Fatal("accepted Windows filename collision")
	}
}

func TestSanctumIPCAndAuthenticatedUI(t *testing.T) {
	s := fixture(t)
	w, _ := sanctumSite(t, s, "media", "image.png", []byte("image"))
	if e := w.setPreferences(SanctumPreferences{}); e != nil {
		t.Fatal(e)
	}
	for _, attempt := range []struct {
		secret, origin string
		want           int
	}{{"", "", 403}, {w.endpoint.Secret, "https://foreign.test", 403}, {w.endpoint.Secret, "", 200}} {
		req, _ := http.NewRequest("POST", w.endpoint.URL, strings.NewReader(`{"uri":"wilma://save/release-one"}`))
		req.Header.Set("Authorization", "Bearer "+attempt.secret)
		req.Header.Set("Origin", attempt.origin)
		r, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		r.Body.Close()
		if r.StatusCode != attempt.want {
			t.Fatal("activation status", r.StatusCode, attempt.want)
		}
	}
	if e := forwardSanctum(s.dir, "wilma://save/release-one"); e != nil {
		t.Fatal(e)
	}
	w.mu.Lock()
	n := len(w.queue)
	if w.current != nil {
		n++
	}
	w.mu.Unlock()
	if n != 1 {
		t.Fatal("repeated activation queued duplicates", n)
	}
	url, srv, e := s.serve()
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	base := strings.Split(url, "/?")[0]
	r, e := http.Get(base + "/api/sanctum/state")
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("state accepted without app cookie", r.StatusCode)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	r, e = client.Get(url)
	if e != nil {
		t.Fatal(e)
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	r, e = client.Get(base + "/api/sanctum/state")
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatal("authenticated state blocked", r.StatusCode)
	}
	req, _ := http.NewRequest("POST", base+"/api/sanctum/action", strings.NewReader(`{"action":"preferences","enabled":false}`))
	req.Header.Set("Origin", "https://foreign.test")
	r, e = client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("foreign origin action accepted", r.StatusCode)
	}
}

func TestSanctumManifestValidationAndMissingWebsiteEndpoint(t *testing.T) {
	for _, mode := range []string{"valid", "wrong-release", "wrong-kind", "unsafe-name", "unsafe-url", "wrong-hash", "wrong-page", "duplicate", "unknown-schema", "not-enabled", "expired"} {
		t.Run(mode, func(t *testing.T) {
			var origin string
			server := httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer scoped-ticket" {
					t.Error("site ticket missing")
				}
				if mode == "not-enabled" {
					out.WriteHeader(404)
					return
				}
				if mode == "expired" {
					out.WriteHeader(410)
					return
				}
				m := SanctumManifest{Schema: 1, Release: "test", Kind: "game", Title: "A creation", Page: origin + "/content/test/", Files: []SanctumFile{{ID: "file", Name: "game.wlsave", Size: 5, SHA256: strings.Repeat("a", 64), URL: origin + "/file"}}}
				switch mode {
				case "wrong-release":
					m.Release = "other"
				case "wrong-kind":
					m.Kind = "media"
				case "unsafe-name":
					m.Files[0].Name = "../outside.wlsave"
				case "unsafe-url":
					m.Files[0].URL = "https://foreign.test/file"
				case "wrong-hash":
					m.Files[0].SHA256 = "bad"
				case "wrong-page":
					m.Page = "https://foreign.test/content"
				case "duplicate":
					m.Files = append(m.Files, m.Files[0])
				case "unknown-schema":
					m.Schema = 2
				}
				json.NewEncoder(out).Encode(m)
			}))
			defer server.Close()
			origin = server.URL
			_, e := fetchSanctumManifest(context.Background(), server.Client(), origin, SanctumRequest{Action: "install", Release: "test", Ticket: "scoped-ticket"})
			if (mode == "valid") != (e == nil) {
				t.Fatalf("%s: %v", mode, e)
			}
			if mode == "not-enabled" && !strings.Contains(e.Error(), "normal Download") {
				t.Fatal("missing actionable website fallback", e)
			}
			if mode == "expired" && !strings.Contains(e.Error(), "WILMA button again") {
				t.Fatal("missing expired-ticket instructions", e)
			}
		})
	}
	client := newSanctumClient(sanctumOrigin)
	r, _ := http.NewRequest("GET", "https://foreign.test/file", nil)
	prior, _ := http.NewRequest("GET", sanctumOrigin+"/file", nil)
	if client.CheckRedirect(r, []*http.Request{prior}) == nil {
		t.Fatal("foreign redirect accepted")
	}
	r, _ = http.NewRequest("GET", "https://f005.backblazeb2.com/file", nil)
	r.Header.Set("Authorization", "Bearer scoped-ticket")
	if e := client.CheckRedirect(r, []*http.Request{prior}); e != nil || r.Header.Get("Authorization") != "" {
		t.Fatal("ticket crossed file-host boundary", e)
	}
}

func TestSanctumConnectedProfileUnavailableFolderAndCancelledReview(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	s.mu.Lock()
	s.config.Metadata["existing"] = Meta{Creator: "Existing creator", Favorite: true}
	e := s.save()
	s.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	loaded, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	if loaded.config.Library != root || !loaded.config.Metadata["existing"].Favorite {
		t.Fatal("profile did not survive update startup")
	}
	b, _ := os.ReadFile(packageFixture(t, "First launch", "", "new mesh"))
	w, _ := sanctumSite(t, loaded, "game", "file.wlsave", b)
	if e = w.setPreferences(SanctumPreferences{Enabled: true, Quick: false}); e != nil {
		t.Fatal(e)
	}
	requestSanctum(t, w, "game")
	review := waitSanctum(t, w, "review")
	if loaded.config.Library != root || loaded.scan.Progress != 0 {
		t.Fatal("website required a prerequisite full scan or replaced saved connection")
	}
	w.mu.Lock()
	w.current.cancelWanted = true
	w.mu.Unlock()
	w.failPhase(review.ID, "cancelled", "Cancelled before installation")
	for _, p := range review.Paths {
		if _, e = os.Stat(p); e == nil {
			t.Fatal("cancelled review installed a file")
		}
	}
	loaded.mu.Lock()
	sessions := len(loaded.installs)
	loaded.mu.Unlock()
	if sessions != 0 {
		t.Fatal("cancelled review retained extracted staging")
	}
	if _, e = os.Stat(filepath.Join(loaded.dir, "settings.json")); e != nil {
		t.Fatal(e)
	}
	loaded.mu.Lock()
	loaded.config.Library = filepath.Join(t.TempDir(), "disconnected-drive")
	saved := loaded.config.Library
	loaded.mu.Unlock()
	if e = w.retry(); e != nil {
		t.Fatal(e)
	}
	time.Sleep(300 * time.Millisecond)
	state := w.snapshot()
	if state["destinationError"] == "" || loaded.config.Library != saved {
		t.Fatal("unavailable folder was not kept and reported")
	}
}

func TestSanctumSaveGameForLaterLeavesGameUntouched(t *testing.T) {
	s := fixture(t)
	originalRoot := s.config.Library
	b, e := os.ReadFile(packageFixture(t, "Later Pack", "", "later asset"))
	if e != nil {
		t.Fatal(e)
	}
	w, site := sanctumSite(t, s, "game", "later.wlsave", b)
	_ = site
	s.mu.Lock()
	s.config.Library = ""
	s.mu.Unlock()
	if _, e = parseSanctumURI("wilma://store/release-one?ticket=test"); e != nil {
		t.Fatal(e)
	}
	if e = w.offer(SanctumRequest{Action: "store", Release: "release-one", Ticket: "temporary-secret"}); e != nil {
		t.Fatal(e)
	}
	job := waitSanctum(t, w, "complete")
	if job.Record != "" || job.CanUndo || job.ItemKind != "packages" || job.Added != 1 {
		t.Fatalf("bad save receipt: %+v", job)
	}
	if _, e = os.Stat(filepath.Join(originalRoot, "CustomAssets/Later Pack/Models/mesh.obj")); !os.IsNotExist(e) {
		t.Fatal("saving installed game assets")
	}
	s.inboxMu.Lock()
	defer s.inboxMu.Unlock()
	if len(s.packageBook.Items) != 1 || s.packageBook.Items[0].Source != "Wild Sanctum" {
		t.Fatal("Content Pile or source attribution missing")
	}
}

func TestSanctumRejectsChangingSignedIntent(t *testing.T) {
	s := fixture(t)
	b, e := os.ReadFile(packageFixture(t, "Intent Pack", "", "asset"))
	if e != nil {
		t.Fatal(e)
	}
	w, site := sanctumSite(t, s, "game", "intent.wlsave", b)
	site.mu.Lock()
	site.manifest.Action = "store"
	site.mu.Unlock()
	if _, e = fetchSanctumManifest(context.Background(), w.client, w.origin, SanctumRequest{Action: "install", Release: "release-one", Ticket: "test"}); e == nil {
		t.Fatal("save permission was used for installation")
	}
}
