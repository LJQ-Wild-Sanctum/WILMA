package main

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type DiscordShortcut struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	Icon       string `json:"icon,omitempty"`
	IconSource string `json:"iconSource,omitempty"`
}
type Shortcuts struct {
	Entries              []LauncherEntry   `json:"entries"`
	Discord              []DiscordShortcut `json:"discord"`
	ModManager           string            `json:"modManager"`
	ModManagerIcon       string            `json:"modManagerIcon,omitempty"`
	ModManagerIconSource string            `json:"modManagerIconSource,omitempty"`
}

var discordInvite = regexp.MustCompile(`^[A-Za-z0-9_-]{2,100}$`)
var discordChannel = regexp.MustCompile(`^[0-9]{6,25}$`)

func validDiscordURL(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Use an HTTPS Discord invite or server/channel link")
	}
	host := strings.ToLower(u.Hostname())
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if host == "discord.gg" && len(parts) == 1 && discordInvite.MatchString(parts[0]) {
		return "https://discord.gg/" + parts[0], nil
	}
	if host == "discord.com" || host == "www.discord.com" {
		if len(parts) == 2 && parts[0] == "invite" && discordInvite.MatchString(parts[1]) {
			return "https://discord.com/invite/" + parts[1], nil
		}
		if len(parts) >= 2 && len(parts) <= 3 && parts[0] == "channels" && discordChannel.MatchString(parts[1]) && (len(parts) == 2 || discordChannel.MatchString(parts[2])) {
			return "https://discord.com/" + strings.Join(parts, "/"), nil
		}
	}
	return "", errors.New("Use discord.gg/code, discord.com/invite/code, or a Discord server/channel link")
}
func validCompanionPath(p string) error {
	if p == "" {
		return nil
	}
	if !filepath.IsAbs(p) || !strings.EqualFold(filepath.Ext(p), ".exe") {
		return errors.New("Choose an installed Windows EXE")
	}
	i, e := os.Stat(p)
	if e != nil || !i.Mode().IsRegular() {
		return errors.New("The selected EXE could not be found")
	}
	return nil
}
func (s *Studio) setShortcuts(c Shortcuts) error {
	if e := s.validateEntries(c.Entries); e != nil {
		return e
	}
	if len(c.Discord) > 40 {
		return errors.New("Add up to 40 Discord shortcuts")
	}
	for i, d := range c.Discord {
		d.Name = strings.TrimSpace(d.Name)
		if d.Name == "" || len(d.Name) > 80 {
			return errors.New("Give each server a name of up to 80 characters")
		}
		u, e := validDiscordURL(d.URL)
		if e != nil {
			return e
		}
		d.URL = u
		if e = s.validateShortcutIcon(d.Icon); e != nil {
			return e
		}
		if d.IconSource != "custom" && d.IconSource != "automatic" {
			d.IconSource = ""
		}
		c.Discord[i] = d
	}
	c.ModManager = strings.TrimSpace(c.ModManager)
	if e := validCompanionPath(c.ModManager); e != nil {
		return e
	}
	if e := s.validateShortcutIcon(c.ModManagerIcon); e != nil {
		return e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.config.Shortcuts
	for i := range c.Entries {
		r := &c.Entries[i]
		if r.IconSource == "automatic" {
			matched := false
			for _, prior := range old.Entries {
				if prior.ID == r.ID && prior.Target == r.Target && prior.Icon == r.Icon {
					matched = true
				}
			}
			if r.ID == "legacy-modmanager" && r.Target == old.ModManager && r.Icon == old.ModManagerIcon {
				matched = true
			}
			for _, d := range old.Discord {
				if r.Kind == "discord" && r.Target == d.URL && r.Icon == d.Icon {
					matched = true
				}
			}
			if !matched {
				r.Icon = ""
				r.IconSource = ""
			}
		}
	}
	for i := range c.Discord {
		if c.Discord[i].IconSource == "automatic" {
			matched := false
			for _, d := range old.Discord {
				if d.URL == c.Discord[i].URL && d.Icon == c.Discord[i].Icon {
					matched = true
				}
			}
			if !matched {
				c.Discord[i].Icon, c.Discord[i].IconSource = "", ""
			}
		}
	}
	if c.ModManager != old.ModManager && c.ModManagerIconSource == "automatic" {
		c.ModManagerIcon, c.ModManagerIconSource = "", ""
	}
	s.config.Shortcuts = c
	if e := s.save(); e != nil {
		s.config.Shortcuts = old
		return e
	}
	return nil
}
func (s *Studio) openShortcut(kind string, index int) error {
	if kind == "entry" {
		return s.openEntry(index)
	}
	s.mu.Lock()
	c := s.config.Shortcuts
	s.mu.Unlock()
	if kind == "discord" {
		if index < 0 || index >= len(c.Discord) {
			return errors.New("Add a Discord link in Connections & settings first")
		}
		u, e := validDiscordURL(c.Discord[index].URL)
		if e != nil {
			return e
		}
		return openExternalURL(u)
	}
	if kind == "modmanager" {
		if c.ModManager == "" {
			return errors.New("Select the Mod Manager EXE in Connections & settings first")
		}
		if e := validCompanionPath(c.ModManager); e != nil {
			return e
		}
		return launchCompanion(c.ModManager)
	}
	return errors.New("Unknown shortcut")
}
