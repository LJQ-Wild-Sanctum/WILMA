package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestTutorialSettingPersistsWithoutRewritingMetadata(t *testing.T) {
	s, err := newStudio(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.uiSettings.TutorialEnabled {
		t.Fatal("tutorial should be opt-in")
	}
	settings := []byte(`{"metadata":{"keep":{"notes":"Keep my labels"}}}`)
	cache := []byte(`{"saved-analysis":{"size":42,"width":1920,"samplesRead":true}}`)
	if err = os.WriteFile(filepath.Join(s.dir, "settings.json"), settings, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(s.dir, "media-details-cache.json"), cache, 0600); err != nil {
		t.Fatal(err)
	}
	on := true
	if got, err := s.setTutorial(&on); err != nil || !got.TutorialEnabled {
		t.Fatal(got, err)
	}
	again, err := newStudio(s.dir)
	if err != nil || !again.uiSettings.TutorialEnabled {
		t.Fatal("preference did not survive restart", err)
	}
	off := false
	if _, err = again.setTutorial(&off); err != nil {
		t.Fatal(err)
	}
	third, err := newStudio(s.dir)
	if err != nil || third.uiSettings.TutorialEnabled {
		t.Fatal("off preference did not survive restart", err)
	}
	for name, want := range map[string][]byte{"settings.json": settings, "media-details-cache.json": cache} {
		got, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("tutorial rewrote existing profile data", name, err)
		}
	}
}

func TestTutorialSettingValidationAndWriteFailure(t *testing.T) {
	s, err := newStudio(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.setTutorial(nil); err == nil {
		t.Fatal("missing choice accepted")
	}
	// An unavailable write must leave the running setting untouched.
	if err = os.Mkdir(filepath.Join(s.dir, "ui-settings.json.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err = s.setTutorial(&on); err == nil || s.uiSettings.TutorialEnabled {
		t.Fatal("failed write changed tutorial preference", err)
	}
}

func TestUnreadableTutorialSettingDoesNotBlockStartup(t *testing.T) {
	dir := t.TempDir()
	bad := []byte(`{"tutorialEnabled":`)
	if err := os.WriteFile(filepath.Join(dir, "ui-settings.json"), bad, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := newStudio(dir)
	if err != nil || s.uiSettings.TutorialEnabled {
		t.Fatal("bad interface preference prevented startup", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "ui-settings.json"))
	if err != nil || !bytes.Equal(got, bad) {
		t.Fatal("startup rewrote the invalid preference", err)
	}
}

func TestTutorialToggleRemainsAvailableDuringRecoveryAndTasks(t *testing.T) {
	s, err := newStudio(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.installBusy = true
	s.scan.Running = true
	s.startupRecovery = []StartupRecovery{{ID: "interrupted", Status: "applying"}}
	if err = s.mutationAllowed("tutorial"); err != nil {
		t.Fatal("tutorial blocked while help is needed", err)
	}
	on := true
	if _, err = s.setTutorial(&on); err != nil {
		t.Fatal(err)
	}
	if err = s.mutationAllowed("connect"); err == nil {
		t.Fatal("tutorial preference bypassed recovery safeguards")
	}
}
