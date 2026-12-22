package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Small interface preferences live separately from the potentially large
// settings/metadata file. Toggling a tutorial never rewrites library analysis.
type UISettings struct {
	TutorialEnabled bool `json:"tutorialEnabled"`
}

func (s *Studio) loadUISettings() {
	b, err := os.ReadFile(filepath.Join(s.dir, "ui-settings.json"))
	if err != nil {
		return
	}
	var prefs UISettings
	if json.Unmarshal(b, &prefs) == nil {
		s.uiSettings = prefs
	}
}

func (s *Studio) setTutorial(enabled *bool) (UISettings, error) {
	if enabled == nil {
		return UISettings{}, errors.New("Choose whether Wilma's tutorial tips are on or off")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.uiSettings
	next.TutorialEnabled = *enabled
	if err := atomicJSON(filepath.Join(s.dir, "ui-settings.json"), next); err != nil {
		return s.uiSettings, err
	}
	s.uiSettings = next
	return next, nil
}
