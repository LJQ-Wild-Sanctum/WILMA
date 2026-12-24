package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type MediaLibrary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

func (s *Studio) migrateMediaLibraries() {
	if s.config.Media != "" {
		s.rememberMediaLibrary(s.config.Media, "")
	}
}
func (s *Studio) rememberMediaLibrary(path, name string) {
	for i, l := range s.config.MediaLibraries {
		if strings.EqualFold(filepath.Clean(l.Path), filepath.Clean(path)) {
			if name != "" {
				s.config.MediaLibraries[i].Name = name
			}
			return
		}
	}
	if name == "" {
		name = filepath.Base(path)
		if name == "." || name == string(os.PathSeparator) {
			name = "Media library"
		}
	}
	s.config.MediaLibraries = append(s.config.MediaLibraries, MediaLibrary{uid(), name, path})
}
func pathsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a = strings.ToLower(filepath.Clean(a))
	b = strings.ToLower(filepath.Clean(b))
	r, e := filepath.Rel(a, b)
	return e == nil && (r == "." || r != ".." && !strings.HasPrefix(r, ".."+string(os.PathSeparator)))
}
func (s *Studio) setMediaLibrary(l MediaLibrary, action string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running || s.installBusy {
		return errors.New("Finish the current scan or installation first")
	}
	old := s.config
	next := old
	next.MediaLibraries = append([]MediaLibrary{}, old.MediaLibraries...)
	idx := -1
	for i, v := range next.MediaLibraries {
		if v.ID == l.ID {
			idx = i
			l.Path = v.Path
			break
		}
	}
	if action == "remove" {
		if idx < 0 {
			return errors.New("Choose a saved media library")
		}
		removed := next.MediaLibraries[idx]
		next.MediaLibraries = append(next.MediaLibraries[:idx], next.MediaLibraries[idx+1:]...)
		if strings.EqualFold(next.Media, removed.Path) {
			next.Media = ""
			if len(next.MediaLibraries) > 0 {
				next.Media = next.MediaLibraries[0].Path
			}
		}
	} else if action == "select" {
		if idx < 0 {
			return errors.New("Choose a saved media library")
		}
		if i, e := os.Stat(l.Path); e != nil || !i.IsDir() {
			return errors.New("This media drive or folder is unavailable")
		}
		next.Media = l.Path
	} else {
		l.Name = strings.TrimSpace(l.Name)
		if l.Name == "" || len(l.Name) > 80 {
			return errors.New("Give the library a name of up to 80 characters")
		}
		if idx >= 0 {
			next.MediaLibraries[idx].Name = l.Name
		} else {
			if len(next.MediaLibraries) >= 30 {
				return errors.New("Add up to 30 media libraries")
			}
			p, e := filepath.Abs(strings.TrimSpace(l.Path))
			if e != nil {
				return e
			}
			p, e = filepath.EvalSymlinks(p)
			if e != nil {
				return errors.New("Choose an available media folder")
			}
			if i, e := os.Stat(p); e != nil || !i.IsDir() {
				return errors.New("Choose an existing media folder")
			}
			if e = checkGameOverlap(p, false); e != nil {
				return e
			}
			if pathsOverlap(next.Library, p) || pathsOverlap(p, next.Library) || pathsOverlap(s.dir, p) || pathsOverlap(p, s.dir) {
				return errors.New("Keep media libraries separate from game content and WILMA's profile")
			}
			if e = s.checkInboxTargetLocked(p); e != nil {
				return e
			}
			for _, other := range next.MediaLibraries {
				if pathsOverlap(other.Path, p) || pathsOverlap(p, other.Path) {
					return errors.New("This folder overlaps an existing media library; use its existing entry")
				}
			}
			l.ID = uid()
			l.Path = p
			next.MediaLibraries = append(next.MediaLibraries, l)
			next.Media = p
		}
	}
	s.config = next
	if e := s.save(); e != nil {
		s.config = old
		return e
	}
	if old.Media != next.Media {
		s.plans = map[string]Plan{}
		s.beginScanLocked(next, true)
	}
	return nil
}
