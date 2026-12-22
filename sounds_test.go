package main

import "testing"

func TestSoundPreferencesPersistAndValidate(t *testing.T) {
	s, err := newStudio(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.soundSettings(); !got.Enabled || got.Volume != 35 {
		t.Fatal(got)
	}
	if err = s.setSounds(&SoundSettings{Enabled: false, Volume: 0}); err != nil {
		t.Fatal(err)
	}
	again, err := newStudio(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.soundSettings(); got.Enabled || got.Volume != 0 {
		t.Fatal(got)
	}
	for _, c := range []*SoundSettings{nil, {Enabled: true, Volume: -1}, {Enabled: true, Volume: 101}} {
		if err = again.setSounds(c); err == nil {
			t.Fatal("invalid sound preferences accepted")
		}
	}
	if got := again.soundSettings(); got.Enabled || got.Volume != 0 {
		t.Fatal("invalid update changed preferences", got)
	}
	again.installBusy = true
	if err = again.mutationAllowed("sounds"); err != nil {
		t.Fatal("mute blocked during installation", err)
	}
}
