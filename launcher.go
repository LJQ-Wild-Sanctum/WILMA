package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

type LauncherEntry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Target     string `json:"target"`
	Mode       string `json:"mode"`
	Icon       string `json:"icon,omitempty"`
	IconSource string `json:"iconSource,omitempty"`
	Sidebar    bool   `json:"sidebar,omitempty"`
}

func validateWebURL(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", errors.New("Use a complete HTTPS web link")
	}
	return u.String(), nil
}
func discordDesktopURL(raw string) (string, error) {
	u, e := validDiscordURL(raw)
	if e != nil {
		return "", e
	}
	p, _ := url.Parse(u)
	if p.Host == "discord.gg" {
		return "discord://-/invite/" + strings.Trim(p.Path, "/"), nil
	}
	return "discord://-" + p.Path, nil
}
func (s *Studio) validateEntries(entries []LauncherEntry) error {
	if len(entries) > 40 {
		return errors.New("Add up to 40 shortcuts")
	}
	seen := map[string]bool{}
	for i := range entries {
		r := &entries[i]
		r.Name = strings.TrimSpace(r.Name)
		r.Target = strings.TrimSpace(r.Target)
		if !discordInvite.MatchString(r.ID) || seen[r.ID] || len(r.Name) == 0 || len(r.Name) > 80 {
			return errors.New("Each shortcut needs a unique ID and a name of up to 80 characters")
		}
		seen[r.ID] = true
		var e error
		switch r.Kind {
		case "game", "app":
			e = validCompanionPath(r.Target)
		case "web":
			if r.Target != "" {
				r.Target, e = validateWebURL(r.Target)
			}
		case "discord":
			if r.Target != "" {
				r.Target, e = validDiscordURL(r.Target)
			}
			if r.Mode != "browser" && r.Mode != "app" && r.Mode != "" {
				e = errors.New("Choose Browser or Discord app")
			}
		default:
			e = errors.New("Choose Game, App, Web link or Discord")
		}
		if e != nil {
			return e
		}
		if e = s.validateShortcutIcon(r.Icon); e != nil {
			return e
		}
		if r.IconSource != "custom" && r.IconSource != "automatic" {
			r.IconSource = ""
		}
	}
	return nil
}
func (s *Studio) openEntry(index int) error {
	s.mu.Lock()
	c := s.config.Shortcuts
	busy := s.installBusy
	s.mu.Unlock()
	if index < 0 || index >= len(c.Entries) {
		return errors.New("Choose a saved shortcut")
	}
	r := c.Entries[index]
	if r.Target == "" {
		return errors.New("Choose this shortcut’s EXE or link in settings first")
	}
	switch r.Kind {
	case "game", "app":
		if busy {
			return errors.New("Finish the installation before launching a game or companion app")
		}
		if e := validCompanionPath(r.Target); e != nil {
			return e
		}
		return launchCompanion(r.Target)
	case "discord":
		u, e := validDiscordURL(r.Target)
		if r.Mode == "app" {
			u, e = discordDesktopURL(r.Target)
		}
		if e != nil {
			return e
		}
		if e = openExternalURL(u); e != nil && r.Mode == "app" {
			return fmt.Errorf("Discord app could not be opened. Install Discord or choose Browser in this shortcut’s settings: %v", e)
		}
		return e
	case "web":
		u, e := validateWebURL(r.Target)
		if e != nil {
			return e
		}
		return openExternalURL(u)
	}
	return errors.New("Unknown shortcut type")
}
func (s *Studio) fetchEntryIcon(ctx context.Context, index int) (map[string]string, error) {
	s.mu.Lock()
	c := s.config.Shortcuts
	s.mu.Unlock()
	if index < 0 || index >= len(c.Entries) {
		return nil, errors.New("Save the shortcut first")
	}
	r := c.Entries[index]
	var b []byte
	var e error
	switch r.Kind {
	case "game", "app":
		b, e = extractExeIcon(r.Target)
	case "discord":
		b, e = discordServerIcon(ctx, shortcutHTTP, r.Target)
	default:
		return nil, errors.New("Upload a PNG or JPEG icon for a web shortcut")
	}
	if e != nil {
		return nil, e
	}
	name, e := s.storeShortcutIcon(b)
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.config.Shortcuts
	next := old
	next.Entries = append([]LauncherEntry{}, old.Entries...)
	next.Discord = append([]DiscordShortcut{}, old.Discord...)
	if index >= len(next.Entries) || next.Entries[index].ID != r.ID || next.Entries[index].Target != r.Target || next.Entries[index].IconSource == "custom" && next.Entries[index].Icon != r.Icon {
		return nil, errors.New("Shortcut changed; read its icon again")
	}
	next.Entries[index].Icon = name
	next.Entries[index].IconSource = "automatic"
	for i, d := range next.Discord {
		if d.URL == r.Target {
			next.Discord[i].Icon = name
			next.Discord[i].IconSource = "automatic"
		}
	}
	if r.ID == "legacy-modmanager" && (r.Kind == "game" || r.Kind == "app") {
		next.ModManagerIcon = name
		next.ModManagerIconSource = "automatic"
	}
	s.config.Shortcuts = next
	if e = s.save(); e != nil {
		s.config.Shortcuts = old
		return nil, e
	}
	return map[string]string{"icon": name}, nil
}
