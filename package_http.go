package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

func (s *Studio) packageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/packages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		reply(w, s.collectedPackages(), nil)
	})
	mux.HandleFunc("/api/packages/preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		id := r.URL.Query().Get("id")
		s.packageMu.Lock()
		exists := false
		for _, p := range s.packageBook.Items {
			if p.ID == id && p.HasPreview {
				exists = true
				break
			}
		}
		s.packageMu.Unlock()
		if !exists || !validThumb(id+".png") {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(s.dir, "package-previews", id+".png")
		info, e := os.Lstat(p)
		if e != nil || !info.Mode().IsRegular() || info.Size() > 10<<20 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("/api/packages/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		// Collection is allowed without a connected library, including during scans.
		reader, e := r.MultipartReader()
		if e != nil {
			reply(w, nil, e)
			return
		}
		ids := []string{}
		reused, count := 0, 0
		seenIDs := map[string]bool{}
		for {
			part, er := reader.NextPart()
			if er == io.EOF {
				break
			}
			if er != nil {
				reply(w, nil, er)
				return
			}
			name := part.FileName()
			if name == "" || part.FormName() != "packages" {
				part.Close()
				reply(w, nil, errors.New("Choose .wlsave or .zip files"))
				return
			}
			p, duplicate, er := s.collectPackageStream(r.Context(), part, name, installByteLimit)
			part.Close()
			if er != nil {
				reply(w, nil, er)
				return
			}
			count++
			if duplicate {
				reused++
			}
			if !seenIDs[p.ID] {
				seenIDs[p.ID] = true
				ids = append(ids, p.ID)
			}
		}
		if count == 0 {
			reply(w, nil, errors.New("Choose at least one WL content file"))
			return
		}
		reply(w, map[string]any{"ids": ids, "reused": reused, "files": count}, nil)
	})
}
