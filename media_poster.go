package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Local fallback for videos the embedded browser cannot decode. Only indexed
// movie containers are permitted. Never delegate arbitrary playlists or URLs to
// a player, and never write a file or launch an installer during thumbnailing.
func (s *Studio) videoPosterRoute(mux *http.ServeMux) {
	slots := make(chan struct{}, 2)
	mux.HandleFunc("/api/media-poster", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		path, file, ok := s.posterSource(q.Get("id"), q.Get("at"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		ext := strings.ToLower(filepath.Ext(path))
		demux := "mov"
		switch ext {
		case ".avi":
			demux = "avi"
		case ".mkv", ".webm":
			demux = "matroska"
		}
		frame, err := mediaCommand(ctx, s.dir, "ffmpeg", "-v", "error", "-nostdin", "-max_alloc", "67108864", "-threads", "1",
			"-protocol_whitelist", "file", "-f", demux, "-i", path, "-an", "-sn", "-dn", "-map", "0:v:0", "-frames:v", "1",
			"-vf", "scale=384:384:force_original_aspect_ratio=decrease,setsar=1", "-threads", "1", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
		if err != nil || len(frame) < 3 || frame[0] != 0xff || frame[1] != 0xd8 {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		p, st, ok := s.posterSource(q.Get("id"), q.Get("at"))
		if !ok || p != path || !os.SameFile(file, st) || !file.ModTime().Equal(st.ModTime()) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(frame)
	})
}
func (s *Studio) posterSource(id, at string) (string, os.FileInfo, bool) {
	s.mu.Lock()
	root := s.config.Media
	ready := !s.uiSettings.HidePreviews && root != "" && s.scanMedia == root && at != "" && at == s.scan.At
	var it Item
	if n, ok := s.itemIndex[id]; ready && ok && n >= 0 && n < len(s.scan.Items) {
		it = s.scan.Items[n]
	}
	s.mu.Unlock()
	if it.ID != id || it.Kind != "media" || !videoExt(it.Ext) || !strings.EqualFold(filepath.Ext(it.Path), it.Ext) {
		return "", nil, false
	}
	p, err := safe(root, it.Path)
	if err != nil {
		return "", nil, false
	}
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() != it.Size || st.ModTime().UnixMilli() != it.Modified {
		return "", nil, false
	}
	return p, st, true
}
