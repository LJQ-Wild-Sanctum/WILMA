package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLearningCatalogAndSafeDestinations(t *testing.T) {
	c, e := learningCatalog()
	if e != nil {
		t.Fatal(e)
	}
	if len(c.Basics) != 2 || len(c.Advanced) != 7 || len(c.FAQ) < 12 {
		t.Fatal("incomplete learning catalogue")
	}
	for _, id := range []string{"lua", "sanctum", "creator", "wlmm", "performance-guide", "events"} {
		u, e := resourceURL(id)
		if e != nil || !strings.HasPrefix(u, "https://") {
			t.Fatal(id, u, e)
		}
	}
	if u, _ := resourceURL("events"); u != "https://www.youtube.com/watch?v=fxLIaP41nVs" {
		t.Fatal("wrong official event tutorial")
	}
	for _, bad := range []string{"https://example.com", "../custom-characters", "file:///C:/Windows", "", "lua?url=other"} {
		if _, e := resourceURL(bad); e == nil {
			t.Fatal("accepted arbitrary link", bad)
		}
	}
}
func TestBundledLessonRangeMissingAndTraversal(t *testing.T) {
	root := t.TempDir()
	if e := os.Mkdir(filepath.Join(root, "Tutorials"), 0700); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(root, "Tutorials", "custom-characters.mp4")
	data := []byte("0123456789abcdefghij")
	if e := os.WriteFile(p, data, 0600); e != nil {
		t.Fatal(e)
	}
	handler := lessonVideoHandler(root)
	for _, tc := range []struct {
		method, id, rang string
		code             int
		body             string
	}{{"GET", "custom-characters", "bytes=5-9", 206, "56789"}, {"HEAD", "custom-characters", "", 200, ""}, {"GET", "custom-props", "", 404, ""}, {"GET", "../custom-characters", "", 404, ""}, {"GET", p, "", 404, ""}, {"POST", "custom-characters", "", 405, ""}, {"GET", "custom-characters", "bytes=99-100", 416, ""}} {
		q := httptest.NewRequest(tc.method, "/api/lesson-video?id="+tc.id, nil)
		if tc.rang != "" {
			q.Header.Set("Range", tc.rang)
		}
		w := httptest.NewRecorder()
		handler(w, q)
		if w.Code != tc.code {
			t.Fatal(tc, w.Code, w.Body.String())
		}
		if tc.body != "" && w.Body.String() != tc.body {
			t.Fatal("range body", w.Body.String())
		}
		if tc.method == "HEAD" && w.Body.Len() != 0 {
			t.Fatal("HEAD returned body")
		}
	}
	if e := os.Remove(p); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(p, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := lessonPath(root, "custom-characters"); e == nil {
		t.Fatal("accepted directory as video")
	}
}
func TestLearningAndPCStayReadOnlyDuringBusyAndRecovery(t *testing.T) {
	s, e := newStudio(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	s.installBusy = true
	s.scan.Running = true
	s.startupRecovery = []StartupRecovery{{ID: "interrupted", Status: "applying"}}
	for _, a := range []string{"pcCheckup", "openResource"} {
		if e := s.mutationAllowed(a); e != nil {
			t.Fatal(a, e)
		}
	}
	if e := s.mutationAllowed("connect"); e == nil {
		t.Fatal("mutation safeguards bypassed")
	}
	before := []byte(`{"metadata":{"keep":{"notes":"do not change"}}}`)
	cache := []byte(`{"saved-analysis":{"size":42,"samplesRead":true}}`)
	for n, b := range map[string][]byte{"settings.json": before, "media-details-cache.json": cache} {
		if e := os.WriteFile(filepath.Join(s.dir, n), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	_, _ = learningCatalog()
	_ = checkPC(PCHardware{}, PCCheckupOptions{})
	_ = readPCHardware()
	for n, b := range map[string][]byte{"settings.json": before, "media-details-cache.json": cache} {
		got, e := os.ReadFile(filepath.Join(s.dir, n))
		if e != nil || !bytes.Equal(got, b) {
			t.Fatal("checkup rewrote user data", n, e)
		}
	}
}
func TestLearningRoutesRequireTheExistingSessionAndOrigin(t *testing.T) {
	s, e := newStudio(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	u, srv, e := s.serve()
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	origin := strings.Split(u, "/?")[0]
	c := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := c.Get(origin + "/api/learning")
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatal("anonymous catalogue allowed", resp.StatusCode)
	}
	resp, e = c.Get(u)
	if e != nil {
		t.Fatal(e)
	}
	cookies := resp.Cookies()
	resp.Body.Close()
	if len(cookies) == 0 {
		t.Fatal("missing session")
	}
	get := func(method, path, body string, validOrigin bool) *http.Response {
		q, e := http.NewRequest(method, origin+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		q.AddCookie(cookies[0])
		if validOrigin {
			q.Header.Set("Origin", origin)
		}
		r, e := c.Do(q)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	resp = get("GET", "/api/learning", "", false)
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	var catalog LearningCatalog
	if e := json.NewDecoder(resp.Body).Decode(&catalog); e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if len(catalog.Basics) != 2 {
		t.Fatal("wrong catalogue")
	}
	resp = get("POST", "/api/action", `{"action":"pcCheckup"}`, false)
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatal("bad origin allowed")
	}
	resp = get("POST", "/api/action", `{"action":"pcCheckup"}`, true)
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatal(resp.StatusCode, string(b))
	}
	resp = get("HEAD", "/api/lesson-video?id=custom-characters", "", false)
	resp.Body.Close()
	if resp.StatusCode == 403 {
		t.Fatal("safe video HEAD was blocked")
	}
}

// Optional fixture export for browser checks; never enabled by the app.
func TestExportPCFixtureForBrowser(t *testing.T) {
	p := os.Getenv("WL_QA_PC_REPORT")
	if p == "" {
		t.Skip("browser fixture export not requested")
	}
	h := PCHardware{Supported: true, OS: "Windows 11 (10.0, build 26200)", CPU: "13th Gen Intel(R) Core(TM) i7-13700KF", Cores: 16, Threads: 24, RAM: 318 * gib / 10, AvailableRAM: 108 * gib / 10, ScreenWidth: 3840, ScreenHeight: 2160, GPUs: []PCGPU{{ID: "shared", Name: "Intel UHD Graphics 770", Shared: 159 * gib / 10, MemoryKnown: true}, {ID: "card", Name: "NVIDIA GeForce RTX 4090", Dedicated: 236 * gib / 10, Shared: 159 * gib / 10, MemoryKnown: true}}, Notes: []string{}}
	reports := map[string]PCReport{"flagship": checkPC(h, PCCheckupOptions{}), "shared": checkPC(h, PCCheckupOptions{GPU: "shared"})}
	h.GPUs = []PCGPU{{ID: "card", Name: "NVIDIA GeForce RTX 3070", Dedicated: 78 * gib / 10, Shared: 16 * gib, MemoryKnown: true}}
	reports["eightGB"] = checkPC(h, PCCheckupOptions{})
	b, e := json.MarshalIndent(reports, "", "  ")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
}
