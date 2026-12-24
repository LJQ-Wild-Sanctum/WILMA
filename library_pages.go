package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// Display transport only. Every write still resolves IDs against server state.
// The public shape of the older status response remains available to tests.
const libraryPageSize = 4096

type displayItem struct {
	Kind        string  `json:"k"`
	Path        string  `json:"p"`
	Size        int64   `json:"s,omitempty"`
	Modified    int64   `json:"m"`
	Preview     string  `json:"v,omitempty"`
	Ext         string  `json:"e"`
	Width       int     `json:"w,omitempty"`
	Height      int     `json:"h,omitempty"`
	Animation   string  `json:"a,omitempty"`
	Frames      int     `json:"f,omitempty"`
	Duration    float64 `json:"d,omitempty"`
	Generated   string  `json:"g,omitempty"`
	Orientation string  `json:"o,omitempty"`
	Resolution  string  `json:"r,omitempty"`
	Codec       string  `json:"c,omitempty"`
	Visual      bool    `json:"b,omitempty"`
	Thumbnail   string  `json:"t,omitempty"`
	Meta        *Meta   `json:"l,omitempty"`
	Name        string  `json:"n,omitempty"`
}

func packItem(it *Item) displayItem {
	v := displayItem{Kind: it.Kind, Path: it.Path, Size: it.Size, Modified: it.Modified, Preview: it.Preview, Ext: it.Ext, Width: it.Width, Height: it.Height, Animation: it.Animation, Frames: it.Frames, Duration: it.Duration, Generated: it.GeneratedPreview, Orientation: it.Orientation, Resolution: it.Resolution, Codec: it.Codec, Visual: it.VisualReady, Thumbnail: it.Thumbnail, Name: it.Name}
	if v.Preview == it.Path {
		v.Preview = "="
	}
	if it.Meta != (Meta{}) {
		m := it.Meta
		v.Meta = &m
	}
	return v
}

// Read under s.mu. A cancelled root switch never exposes the prior root.
func (s *Studio) displayVersion() string {
	origin := s.scan.At
	if origin == s.displayAt && s.displayOrigin != "" {
		origin = s.displayOrigin
	}
	return fmt.Sprintf("%s/%d/%d", origin, s.displayEdits.Load(), len(s.scan.Items))
}
func (s *Studio) libraryPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "GET required", 405)
		return
	}
	offset, err := strconv.Atoi(r.URL.Query().Get("offset"))
	if err != nil || offset < 0 {
		http.Error(w, "Invalid offset", 400)
		return
	}
	s.mu.Lock()
	version := s.displayVersion()
	if version != r.URL.Query().Get("version") || offset >= len(s.scan.Items) || (!s.scan.Cancelled && (s.scanLibrary != s.config.Library || s.scanMedia != s.config.Media)) {
		s.mu.Unlock()
		http.Error(w, "Refresh the library", 409)
		return
	}
	n := min(libraryPageSize, len(s.scan.Items)-offset)
	rows := make([]displayItem, n)
	for i := range rows {
		rows[i] = packItem(&s.scan.Items[offset+i])
	}
	s.mu.Unlock()
	reply(w, rows, nil)
}

func (s *Studio) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	scan := s.scan
	payload := map[string]any{"uiSettings": s.uiSettings, "startupRecovery": s.startupRecovery, "library": s.config.Library, "media": s.config.Media, "data": s.dir, "version": wilmaVersion, "renamers": s.config.Renamers, "labelCatalog": s.config.LabelCatalog, "mediaLibraries": s.config.MediaLibraries, "organizers": s.config.Organizers, "videoTools": mediaToolsAvailable(s.dir), "sounds": s.soundSettings(), "covers": s.coversForUI(), "shortcuts": s.config.Shortcuts, "installBusy": s.installBusy}
	if r.URL.Query().Get("summary") == "1" {
		key := s.displayVersion()
		if !s.scan.Cancelled && (s.scanLibrary != s.config.Library || s.scanMedia != s.config.Media) {
			scan.Items = nil
			scan.Folders = map[string][]string{}
			scan.Counts = map[string]int{}
			scan.Bytes = map[string]int64{}
			key = "switch/" + key
		}
		payload["revision"] = key
		payload["length"] = len(scan.Items)
		payload["batch"] = libraryPageSize
		scan.Items = nil
		if key == r.URL.Query().Get("known") {
			scan.Folders = nil
		}
	}
	payload["scan"] = scan
	b, err := json.Marshal(payload)
	s.mu.Unlock()
	if err != nil {
		reply(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}
