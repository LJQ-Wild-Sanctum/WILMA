package main

import (
	"bytes"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPosterChecksScope(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Media, "movie.mp4", []byte("original"))
	s.doScan(s.config)
	s.uiSettings.HidePreviews = false
	id, at := "media:movie.mp4", s.scan.At
	if _, _, ok := s.posterSource(id, at); !ok {
		t.Fatal("missing valid media path")
	}
	for _, q := range [][2]string{{id, ""}, {id, "old"}, {"media:../movie.mp4", at}, {"assets:CustomAssets/Pack/Models/test.obj", at}, {"collections:Collections/Characters/Hero.json", at}} {
		if _, _, ok := s.posterSource(q[0], q[1]); ok {
			t.Fatal("unexpected preview", q)
		}
	}
	s.uiSettings.HidePreviews = true
	if _, _, ok := s.posterSource(id, at); ok {
		t.Fatal("privacy setting ignored")
	}
	s.uiSettings.HidePreviews = false
	root := s.config.Media
	s.config.Media = t.TempDir()
	if _, _, ok := s.posterSource(id, at); ok {
		t.Fatal("stale library")
	}
	s.config.Media = root
	put(t, s.config.Media, "movie.mp4", []byte("replaced file"))
	if _, _, ok := s.posterSource(id, at); ok {
		t.Fatal("file changed")
	}
}
func TestPosterLocalFallback(t *testing.T) {
	s := fixture(t)
	tool, err := mediaTool(s.dir, "ffmpeg")
	if err != nil {
		t.Skip("optional video tools not present")
	}
	for _, ext := range []string{"mp4", "webm", "avi"} {
		f := "movie." + ext
		if data, err := exec.Command(tool, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=480x270:rate=2:duration=1", "-an", "-threads", "1", filepath.Join(s.config.Media, f)).CombinedOutput(); err != nil {
			t.Fatal(err, string(data))
		}
	}
	s.doScan(s.config)
	s.uiSettings.HidePreviews = false
	mux := http.NewServeMux()
	s.mediaEditorRoutes(mux)
	for _, ext := range []string{"mp4", "webm", "avi"} {
		req := httptest.NewRequest(http.MethodGet, "/api/media-poster?id=media:movie."+ext+"&at="+url.QueryEscape(s.scan.At), nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		cfg, e := jpeg.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
		if w.Code != 200 || e != nil || cfg.Width != 384 || cfg.Height != 216 {
			t.Fatalf("%s: %d / %v / %v", ext, w.Code, e, cfg)
		}
	}
}
