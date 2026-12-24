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
	NoCardColours   bool `json:"noCardColours"`
	HideGuests      bool `json:"hideGuests"`
	HidePreviews    bool `json:"hidePreviews"`
	TutorialEnabled bool `json:"tutorialEnabled"`
}

func (s *Studio) loadUISettings() {
	s.uiSettings = UISettings{}
	b, err := os.ReadFile(filepath.Join(s.dir, "ui-settings.json"))
	if err != nil {
		if !os.IsNotExist(err) {
			s.uiSettings.HidePreviews = true
		}
		return
	}
	s.uiSettings.HidePreviews = true
	prefs := UISettings{}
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

func (s *Studio) setPrivacy(hidden *bool) (UISettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hidden == nil {
		return s.uiSettings, errors.New("Select a preview preference")
	}
	next := s.uiSettings
	next.HidePreviews = *hidden
	if e := atomicJSON(filepath.Join(s.dir, "ui-settings.json"), next); e != nil {
		s.uiSettings.HidePreviews = true
		return s.uiSettings, e
	}
	s.uiSettings = next
	return next, nil
}

func (s *Studio) setGuestVisibility(hidden *bool) (UISettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hidden == nil {
		return s.uiSettings, errors.New("Choose whether to hide side comments")
	}
	next := s.uiSettings
	next.HideGuests = *hidden
	if err := atomicJSON(filepath.Join(s.dir, "ui-settings.json"), next); err != nil {
		return s.uiSettings, err
	}
	s.uiSettings = next
	return next, nil
}

func (s *Studio) setCardColours(hidden *bool) (UISettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hidden == nil {
		return s.uiSettings, errors.New("Choose whether to hide card colours")
	}
	next := s.uiSettings
	next.NoCardColours = *hidden
	if err := atomicJSON(filepath.Join(s.dir, "ui-settings.json"), next); err != nil {
		return s.uiSettings, err
	}
	s.uiSettings = next
	return next, nil
}
