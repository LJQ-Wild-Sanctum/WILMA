package main

import (
	"errors"
	"path/filepath"
	"strings"
)

func sceneVersionName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return "", errors.New("Give this version group a name of up to 80 characters")
	}
	return name, nil
}

// Explicit groups are profile metadata, never edits to a game's JSON. Their
// identity survives file/folder moves; an exclusion also survives a restart.
func (s *Studio) setSceneVersions(ids []string, name, mode string) error {
	if len(ids) == 0 || len(ids) > 500 || (mode != "group" && mode != "separate") {
		return errors.New("Choose up to 500 scenes to group or remove from a version group")
	}
	if mode == "group" {
		if len(ids) < 2 {
			return errors.New("Select at least two scenes that belong together")
		}
		var err error
		name, err = sceneVersionName(name)
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running || s.installBusy {
		return errors.New("Wait for the current task to finish before changing version groups")
	}
	chosen := []Item{}
	seen := map[string]bool{}
	world := ""
	for _, id := range ids {
		it, err := s.get(id)
		parts := strings.Split(it.Path, "/")
		if err != nil || it.Kind != "scenes" || len(parts) < 3 || seen[id] {
			return errors.New("Choose different scene files from the same game world")
		}
		if world != "" && world != parts[1] {
			return errors.New("Keep a version group inside one game world")
		}
		world = parts[1]
		seen[id] = true
		chosen = append(chosen, it)
	}
	groupID := uid()
	before := map[string]Meta{}
	for _, it := range chosen {
		key := s.metaKey(it.Kind, it.ID)
		old := s.config.Metadata[key]
		before[key] = old
		next := old
		next.VersionGroup, next.VersionName, next.VersionSeparate = "", "", mode == "separate"
		if mode == "group" {
			next.VersionGroup, next.VersionName = groupID, name
		}
		s.config.Metadata[key] = next
	}
	if err := s.save(); err != nil {
		for key, old := range before {
			s.config.Metadata[key] = old
		}
		return err
	}
	for i := range s.scan.Items {
		if seen[s.scan.Items[i].ID] {
			s.scan.Items[i].Meta = s.config.Metadata[s.metaKey("scenes", s.scan.Items[i].ID)]
		}
	}
	return nil
}

// Add the confirmed group to the reviewed move's metadata transaction. A
// cancelled preview changes neither files nor labels. Ordinary moves and undo
// retain their existing checks and restore the original metadata.
func (s *Studio) attachSceneVersionGroup(p *Plan, name string) error {
	name, err := sceneVersionName(name)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Status != "planned" || p.Action != "move" || len(p.Items) == 0 {
		return errors.New("Prepare a scene move before grouping versions")
	}
	world, groupID, sharedGroup := "", uid(), ""
	canReuse := true
	for _, id := range p.Items {
		it, err := s.get(id)
		parts := strings.Split(it.Path, "/")
		if err != nil || it.Kind != "scenes" || len(parts) < 3 || (world != "" && world != parts[1]) {
			return errors.New("Choose scenes from the same game world")
		}
		world = parts[1]
		if it.Meta.VersionGroup == "" || it.Meta.VersionName != name {
			canReuse = false
		} else if sharedGroup == "" {
			sharedGroup = it.Meta.VersionGroup
		} else if sharedGroup != it.Meta.VersionGroup {
			canReuse = false
		}
	}
	if canReuse && sharedGroup != "" {
		groupID = sharedGroup
	}
	for key, old := range p.MetaBefore {
		if s.config.Metadata[key] != old {
			return errors.New("These scene labels changed. Prepare the move again")
		}
	}
	for key, meta := range p.MetaAfter {
		meta.VersionGroup, meta.VersionName, meta.VersionSeparate = groupID, name, false
		p.MetaAfter[key] = meta
	}
	p.Versioned = true
	s.plans[p.ID] = *p
	return nil
}

func (s *Studio) startSceneVersionMove(ids []string, folder, name string, choices map[string]string) (Job, error) {
	if _, err := sceneVersionName(name); err != nil {
		return Job{}, err
	}
	if len(ids) < 2 {
		return Job{}, errors.New("Choose at least two scene versions")
	}
	s.mu.Lock()
	world := ""
	for _, id := range ids {
		it, err := s.get(id)
		parts := strings.Split(it.Path, "/")
		if err != nil || it.Kind != "scenes" || len(parts) < 3 || (world != "" && world != parts[1]) {
			s.mu.Unlock()
			return Job{}, errors.New("Choose scene versions from one game world")
		}
		world = parts[1]
	}
	s.mu.Unlock()
	clean := filepath.ToSlash(filepath.Clean(folder))
	if clean != folder || !strings.HasPrefix(folder, "MySaves/"+world+"/") {
		return Job{}, errors.New("Choose a folder inside this scene's original game world")
	}
	return s.startMovePreviewNamed(ids, folder, name, choices)
}
