package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestRC3PreviewAndColourDefaults(t *testing.T) {
	s := &Studio{dir: t.TempDir()}
	s.loadUISettings()
	if s.uiSettings.HidePreviews || s.uiSettings.NoCardColours {
		t.Fatal("fresh profile should have previews and colours")
	}
	off := true
	_, err := s.setCardColours(&off)
	requireNil(t, err)
	_, err = s.setPrivacy(&off)
	requireNil(t, err)
	s.loadUISettings()
	if !s.uiSettings.HidePreviews || !s.uiSettings.NoCardColours {
		t.Fatal("choices not retained")
	}
	requireNil(t, os.WriteFile(filepath.Join(s.dir, "ui-settings.json"), []byte("{"), 0600))
	s.loadUISettings()
	if !s.uiSettings.HidePreviews {
		t.Fatal("damaged prefs must not reveal previews")
	}
}
func TestRC3PublicHeader(t *testing.T) {
	req, err := http.NewRequest("GET", updateOrigin+"latest.json", nil)
	requireNil(t, err)
	req.Header.Set("User-Agent", "WILMA/"+wilmaVersion)
	stop := errors.New("mock")
	agent := publicAgent{updateTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("User-Agent") != "WILMA" || r.URL.String() != updateOrigin+"latest.json" {
			t.Fatal("private release info sent")
		}
		return nil, stop
	})}
	if _, err = agent.RoundTrip(req); err != stop || req.Header.Get("User-Agent") != "WILMA/"+wilmaVersion {
		t.Fatal("unexpected header change")
	}
}
func TestRC3CommunityDiscord(t *testing.T) {
	link, err := resourceURL("wildlife-discord")
	if err != nil || link != "https://discord.com/invite/dWHQcyTRYY" {
		t.Fatal("missing community resource", err)
	}
}
