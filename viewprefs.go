package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// WebView storage belongs to the current loopback port, which changes at
// launch. Keep only appearance choices here, never a path, selection or job.
func validViewPref(name, value string) bool {
	switch name {
	case "wl-folder-size", "wl-intake-added-density", "wl-intake-downloads-density":
		return value == "small" || value == "medium" || value == "large"
	case "wl-intake-added-view", "wl-intake-downloads-view":
		return value == "cards" || value == "list"
	case "wl-intake-added-size", "wl-intake-downloads-size":
		if value == "all" {
			return true
		}
		n, err := strconv.ParseUint(value, 10, 53)
		return err == nil && n > 0 && strconv.FormatUint(n, 10) == value
	}
	return false
}

func (s *Studio) readOrUpdateViewPrefs(change map[string]string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file := filepath.Join(s.dir, "view-prefs.json")
	prefs := map[string]string{}
	info, err := os.Lstat(file)
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() > 4096 {
			return nil, errors.New("Unexpected view preferences file")
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &prefs); err != nil || prefs == nil {
			return nil, errors.New("Unreadable view preferences")
		}
		for k, v := range prefs {
			if !validViewPref(k, v) {
				delete(prefs, k)
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if change == nil {
		return prefs, nil
	}
	for k, v := range change {
		if !validViewPref(k, v) {
			return nil, errors.New("Unknown view preference")
		}
		prefs[k] = v
	}
	return prefs, atomicJSON(file, prefs)
}

func (s *Studio) viewPrefs(w http.ResponseWriter, r *http.Request) {
	var change map[string]string
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&change); err != nil || len(change) != 1 {
			reply(w, nil, errors.New("Choose one view preference"))
			return
		}
	default:
		http.Error(w, "GET or POST required", http.StatusMethodNotAllowed)
		return
	}
	prefs, err := s.readOrUpdateViewPrefs(change)
	reply(w, prefs, err)
}
