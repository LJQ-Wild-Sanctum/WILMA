package main

import "testing"

func TestGuestPreferencePersistentAndSeparate(t *testing.T) {
	s := fixture(t)
	off, on := false, true
	_, e := s.setTutorial(&on)
	requireNil(t, e)
	_, e = s.setPrivacy(&on)
	requireNil(t, e)
	_, e = s.setGuestVisibility(&on)
	requireNil(t, e)
	s.uiSettings = UISettings{}
	s.loadUISettings()
	if !s.uiSettings.HideGuests || !s.uiSettings.HidePreviews || !s.uiSettings.TutorialEnabled {
		t.Fatal(s.uiSettings)
	}
	_, e = s.setGuestVisibility(&off)
	requireNil(t, e)
	if s.uiSettings.HideGuests || !s.uiSettings.HidePreviews {
		t.Fatal(s.uiSettings)
	}
}
