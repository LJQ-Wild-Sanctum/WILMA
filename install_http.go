package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Studio) installRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/install/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		s.mu.Lock()
		ready := s.config.Library != "" && !s.scan.Running && !s.installBusy
		s.mu.Unlock()
		if !ready {
			reply(w, nil, errors.New("Connect the game library and finish indexing first"))
			return
		}
		reader, e := r.MultipartReader()
		if e != nil {
			reply(w, nil, e)
			return
		}
		u := InstallUpload{ID: uid(), Sources: []PackageSource{}}
		u.Dir = filepath.Join(s.dir, "install-upload", u.ID)
		ok := false
		defer func() {
			if !ok {
				os.RemoveAll(u.Dir)
			}
		}()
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
				reply(w, nil, errors.New("Drop .wlsave or .zip files"))
				return
			}
			if !archiveNameValid(name) {
				part.Close()
				reply(w, nil, errors.New("Choose .wlsave or .zip files"))
				return
			}
			target := filepath.Join(u.Dir, fmt.Sprintf("%d%s", len(u.Sources), strings.ToLower(filepath.Ext(name))))
			_, _, er = writeInstallStream(r.Context(), part, target, installByteLimit, nil)
			part.Close()
			if er != nil {
				reply(w, nil, er)
				return
			}
			u.Sources = append(u.Sources, PackageSource{Path: target, Name: name})
		}
		if len(u.Sources) == 0 {
			reply(w, nil, errors.New("Choose at least one WL content file"))
			return
		}
		if e = r.Context().Err(); e != nil {
			return
		}
		s.mu.Lock()
		if s.uploads == nil {
			s.uploads = map[string]InstallUpload{}
		}
		s.uploads[u.ID] = u
		s.mu.Unlock()
		ok = true
		reply(w, map[string]any{"uploadID": u.ID, "files": len(u.Sources)}, nil)
	})
	mux.HandleFunc("/api/install/preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		s.mu.Lock()
		session := s.installs[r.URL.Query().Get("id")]
		preview := ""
		if session != nil {
			for _, p := range session.Packages {
				if p.ID == r.URL.Query().Get("package") && p.HasPreview {
					preview = p.Preview
					break
				}
			}
		}
		s.mu.Unlock()
		if preview == "" {
			http.NotFound(w, r)
			return
		}
		info, e := os.Stat(preview)
		if e != nil || info.Size() > 10<<20 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		http.ServeFile(w, r, preview)
	})
}

func (s *Studio) installationHistory() []map[string]any {
	s.mu.Lock()
	root := s.config.Library
	s.mu.Unlock()
	out := []map[string]any{}
	for _, p := range s.history() {
		if p.Install != nil && p.Install.Root == root {
			out = append(out, map[string]any{"id": p.ID, "at": p.At, "status": p.Status, "error": p.Error, "install": installSummary(p.Install), "keptAssets": p.Install.KeptAssets})
		}
	}
	return out
}
func (s *Studio) mutationAllowed(action string) error {
	s.mu.Lock()
	busy := s.installBusy
	pending := len(s.startupRecovery) > 0
	s.mu.Unlock()
	websiteBusy := s.sanctum != nil && s.sanctum.reservesFiles()
	if pending {
		switch action {
		case "pcCheckup", "openResource", "backups", "openSupport", "startuprecovery", "startupbrowse", "sounds", "tutorial", "privacy", "cardcolours", "guests", "job", "canceljob", "history", "installhistory", "openShortcut", "reveal", "usedby", "installactive", "packagereveal", "shortcuticon":
		default:
			return errors.New("An interrupted operation needs attention. Open Recovery before making another change")
		}
	}
	if !busy && !websiteBusy {
		return nil
	}
	switch action {
	case "pcCheckup", "openResource", "backups", "openSupport", "inboxqueue", "inboxfolder", "inboxdefault", "inboxreveal", "assetfolder", "sounds", "tutorial", "privacy", "cardcolours", "guests", "job", "canceljob", "history", "installhistory", "openShortcut", "pickcompanion", "reveal", "usedby", "installactive", "packagereveal", "packagefolder", "saveshortcuts", "shortcuticon", "pick":
		return nil
	}
	if websiteBusy {
		return errors.New("Finish or cancel the current Wild Sanctum installation before making another change")
	}
	return errors.New("A file operation is running. Finish it or cancel it before another change")
}
func (s *Studio) activeInstall() *Job {
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	for _, j := range s.jobs {
		if strings.HasPrefix(j.Kind, "install") && j.Status == "running" {
			copy := *j
			return &copy
		}
	}
	return nil
}
