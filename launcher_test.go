package main

import (
	"path/filepath"
	"testing"
)

func TestFlexibleLauncherPersistenceAndValidation(t *testing.T) {
	s := fixture(t)
	exe := filepath.Join(t.TempDir(), "Game.exe")
	put(t, filepath.Dir(exe), "Game.exe", []byte("fixture"))
	entries := []LauncherEntry{{ID: "game-1", Name: "Wild Life", Kind: "game", Target: exe}, {ID: "web-1", Name: "Downloads", Kind: "web", Target: "https://example.com/downloads?q=maps"}, {ID: "dc-1", Name: "Server", Kind: "discord", Target: "https://discord.gg/example", Mode: "app"}}
	if e := s.setShortcuts(Shortcuts{Entries: entries}); e != nil {
		t.Fatal(e)
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	if len(again.config.Shortcuts.Entries) != 3 || again.config.Shortcuts.Entries[2].Mode != "app" {
		t.Fatal(again.config.Shortcuts)
	}
	for _, target := range []string{"javascript:alert(1)", "file:///C:/secret", "https://user:pass@example.com"} {
		if e = s.setShortcuts(Shortcuts{Entries: []LauncherEntry{{ID: "bad-web", Name: "Bad", Kind: "web", Target: target}}}); e == nil {
			t.Fatal("bad URL accepted", target)
		}
	}
	s.installBusy = true
	if e = s.openEntry(0); e == nil {
		t.Fatal("game launch during installation accepted")
	}
}
func TestDiscordDesktopRoutes(t *testing.T) {
	for raw, want := range map[string]string{"https://discord.gg/example": "discord://-/invite/example", "https://discord.com/channels/123456/654321": "discord://-/channels/123456/654321"} {
		got, e := discordDesktopURL(raw)
		if e != nil || got != want {
			t.Fatal(got, e)
		}
	}
}
func TestLegacyWorldsAndHairfixScope(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "MySaves/FisherVillage/Map.json", []byte(`{"level":"FisherVillage"}`))
	put(t, s.config.Library, "Collections/Characters/Hero.hairfix.json", []byte(`{}`))
	s.doScan(s.config)
	if s.scan.Counts["scenes"] != 3 {
		t.Fatal(s.scan.Counts)
	}
	if _, e := s.get("collections:Collections/Characters/Hero.hairfix.json"); e == nil {
		t.Fatal("hairfix treated as prop")
	}
	for _, world := range []string{"OldWildLifeMap", "FisherVillage"} {
		if e := installFolder("scenes", world, "MySaves/"+world); e != nil {
			t.Fatal(e)
		}
		if editableFolder("scenes", "MySaves/"+world) {
			t.Fatal("master world folder editable")
		}
	}
}
