package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

type OrganizerMapping struct {
	Field       string `json:"field"`
	Contains    string `json:"contains"`
	Creator     string `json:"creator,omitempty"`
	Category    string `json:"category,omitempty"`
	Subcategory string `json:"subcategory,omitempty"`
	Theme       string `json:"theme,omitempty"`
	Status      string `json:"status,omitempty"`
}
type OrganizerProfile struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Kind        string             `json:"kind"`
	Source      string             `json:"source"`
	Destination string             `json:"destination"`
	Layers      []string           `json:"layers"`
	Mappings    []OrganizerMapping `json:"mappings"`
	Rename      string             `json:"rename"`
	Keywords    bool               `json:"keywords"`
}

func mergeClassification(m *Meta, v Meta, overwrite bool) {
	for _, p := range []struct {
		d *string
		s string
	}{{&m.Creator, v.Creator}, {&m.Category, v.Category}, {&m.Subcategory, v.Subcategory}, {&m.Theme, v.Theme}, {&m.Status, v.Status}} {
		if p.s != "" && (overwrite || *p.d == "") {
			*p.d = strings.TrimSpace(p.s)
		}
	}
}
func validateOrganizer(p OrganizerProfile) error {
	if p.Kind != "media" && p.Kind != "collections" && p.Kind != "scenes" {
		return errors.New("Choose Media, Prop Collections or Scenes")
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 80 {
		return errors.New("Name the sorting template (up to 80 characters)")
	}
	if len(p.Layers) == 0 || len(p.Layers) > 4 {
		return errors.New("Choose one to four folder layers")
	}
	fields := map[string]bool{"type": true, "orientation": true, "resolution": true, "creator": true, "category": true, "subcategory": true, "theme": true, "status": true, "project": true}
	seen := map[string]bool{}
	for _, f := range p.Layers {
		if !fields[f] || seen[f] {
			return errors.New("Choose different, supported folder layers")
		}
		if p.Kind != "media" && (f == "orientation" || f == "resolution" || f == "type") {
			return errors.New("Image properties apply only to Media")
		}
		seen[f] = true
	}
	for _, rel := range []string{p.Source, p.Destination} {
		if filepath.IsAbs(rel) || strings.Contains(rel, ":") || strings.Contains(rel, "\\") {
			return errors.New("Use a folder inside the chosen section")
		}
		for _, c := range strings.Split(rel, "/") {
			if c == ".." || strings.HasPrefix(strings.ToLower(c), ".wlstudio") {
				return errors.New("Protected or parent folders cannot be sorting targets")
			}
			if c != "" {
				if e := validName(c); e != nil {
					return e
				}
			}
		}
	}
	if p.Kind == "collections" && (p.Destination != "Collections" && !strings.HasPrefix(p.Destination, "Collections/")) {
		return errors.New("Keep Prop Collections inside Collections")
	}
	if p.Kind == "scenes" && p.Destination != "" {
		return errors.New("Scene sorting keeps each existing world root automatically")
	}
	if len(p.Mappings) > 100 {
		return errors.New("Use up to 100 keyword mappings")
	}
	for _, m := range p.Mappings {
		if m.Field != "name" && m.Field != "folder" && m.Field != "tags" {
			return errors.New("Mappings use filename, folder or labels")
		}
		if strings.TrimSpace(m.Contains) == "" || len(m.Contains) > 200 {
			return errors.New("Enter a short matching text for each mapping")
		}
		for _, v := range []string{m.Creator, m.Category, m.Subcategory, m.Theme, m.Status} {
			if len(v) > 100 {
				return errors.New("Keep labels under 100 characters")
			}
		}
	}
	if p.Rename != "" && p.Rename != "creator-original" {
		return errors.New("Choose Keep original names or Add creator prefix")
	}
	return nil
}
func (s *Studio) saveOrganizer(p OrganizerProfile, remove bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.config.Organizers
	next := append([]OrganizerProfile{}, old...)
	idx := -1
	for i, r := range next {
		if r.ID == p.ID {
			idx = i
		}
	}
	if remove {
		if idx < 0 {
			return errors.New("Choose a saved template")
		}
		next = append(next[:idx], next[idx+1:]...)
	} else {
		if e := validateOrganizer(p); e != nil {
			return e
		}
		if idx < 0 {
			if len(next) >= 50 {
				return errors.New("Save up to 50 templates")
			}
			p.ID = uid()
			next = append(next, p)
		} else {
			next[idx] = p
		}
	}
	s.config.Organizers = next
	if e := s.save(); e != nil {
		s.config.Organizers = old
		return e
	}
	return nil
}
func folderPart(v, fallback string) string {
	v = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || strings.ContainsRune("<>:\"/\\|?*", c) {
			return '-'
		}
		return c
	}, v)
	v = strings.Trim(v, " .")
	if len(v) > 90 {
		v = string([]rune(v)[:min(60, len([]rune(v)))])
	}
	if v == "" {
		return fallback
	}
	if validName(v) != nil {
		return "_" + v
	}
	return v
}
func organizerMeta(it Item, p OrganizerProfile) Meta {
	m := it.Meta
	for _, r := range p.Mappings {
		v := it.Name
		if r.Field == "folder" {
			v = it.Folder
		} else if r.Field == "tags" {
			v = m.Tags
		}
		if strings.Contains(strings.ToLower(v), strings.ToLower(r.Contains)) {
			mergeClassification(&m, Meta{Creator: r.Creator, Category: r.Category, Subcategory: r.Subcategory, Theme: r.Theme, Status: r.Status}, false)
		}
	}
	if p.Keywords && m.Category == "" {
		words := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(it.Name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			words[w] = true
		}
		sets := []struct {
			cat, sub string
			words    []string
		}{{"Outfits", "Accessories", []string{"glasses", "eyeglasses", "necklace", "earrings"}}, {"Outfits", "Armor", []string{"armor", "armour"}}, {"Outfits", "Tops", []string{"shirt", "blouse", "jacket"}}, {"Outfits", "Bottoms", []string{"pants", "trousers", "skirt"}}, {"Outfits", "Footwear", []string{"shoes", "boots", "heels"}}, {"Hair", "Beards", []string{"beard", "beards"}}, {"Hair", "Head", []string{"hairstyle", "hair"}}, {"Props", "Furniture", []string{"chair", "sofa", "table", "bed"}}, {"Props", "Weapons", []string{"sword", "rifle", "pistol", "weapon"}}, {"Vehicles", "Land", []string{"car", "truck", "motorcycle"}}, {"Vehicles", "Air", []string{"helicopter", "airplane"}}, {"Vehicles", "Space", []string{"spaceship", "spacecraft"}}}
		for _, g := range sets {
			for _, w := range g.words {
				if words[w] {
					mergeClassification(&m, Meta{Category: g.cat, Subcategory: g.sub}, false)
					return m
				}
			}
		}
	}
	return m
}
func organizerDestination(it Item, p OrganizerProfile, m Meta) string {
	base := p.Destination
	if p.Kind == "scenes" {
		base = strings.Join(strings.Split(it.Path, "/")[:2], "/")
	}
	parts := []string{base}
	for _, l := range p.Layers {
		v := ""
		fallback := "Unsorted"
		switch l {
		case "type":
			if videoExt(it.Ext) {
				v = "Videos"
			} else {
				v = "Images"
			}
		case "orientation":
			v = mediaOrientation(it.Width, it.Height)
			fallback = "Unknown orientation"
		case "resolution":
			v = resolutionBand(it.Width, it.Height)
			fallback = "Unknown resolution"
		case "creator":
			v = m.Creator
			fallback = "Unknown creator"
		case "category":
			v = m.Category
		case "subcategory":
			v = m.Subcategory
		case "theme":
			v = m.Theme
		case "status":
			v = m.Status
			fallback = "To review"
		case "project":
			v = m.Project
			fallback = "Ungrouped"
		}
		parts = append(parts, folderPart(v, fallback))
	}
	return filepath.ToSlash(filepath.Join(parts...))
}
func (s *Studio) startOrganizer(p OrganizerProfile, ids []string) (Job, error) {
	if e := validateOrganizer(p); e != nil {
		return Job{}, e
	}
	s.mu.Lock()
	if s.scan.Running || s.installBusy {
		s.mu.Unlock()
		return Job{}, errors.New("Finish indexing or installing before sorting")
	}
	items := append([]Item{}, s.scan.Items...)
	at := s.scan.At
	root := s.root(p.Kind)
	s.mu.Unlock()
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	chosen := []Item{}
	for _, it := range items {
		if it.Kind == p.Kind && (len(ids) == 0 || wanted[it.ID]) && (p.Source == "" || it.Folder == p.Source || strings.HasPrefix(it.Folder, p.Source+"/")) {
			chosen = append(chosen, it)
		}
	}
	if len(chosen) == 0 {
		return Job{}, errors.New("No files match this template's source or selection")
	}
	if len(chosen) > 500 {
		return Job{}, errors.New("Sort up to 500 files per reviewed batch. Choose a smaller folder or selection")
	}
	return s.backgroundTask("organizerpreview", "Preparing your organisation preview", 30*time.Minute, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		dest := map[string]string{}
		names := map[string]string{}
		choices := map[string]string{}
		classified := map[string]Meta{}
		rows := []map[string]any{}
		moveIDs := []string{}
		metaOnly := []Item{}
		moveSet := map[string]bool{}
		for _, it := range chosen {
			m := organizerMeta(it, p)
			folder := organizerDestination(it, p, m)
			stem := it.Name
			if p.Rename == "creator-original" && m.Creator != "" {
				prefix := folderPart(m.Creator, "") + " - "
				if !strings.HasPrefix(strings.ToLower(stem), strings.ToLower(prefix)) {
					stem = prefix + stem
				}
			}
			dest[it.ID] = folder
			names[it.ID] = stem
			choices[it.ID] = "keepboth"
			classified[it.ID] = m
			if strings.EqualFold(filepath.ToSlash(filepath.Join(folder, stem+it.Ext)), it.Path) {
				if m != it.Meta {
					metaOnly = append(metaOnly, it)
					rows = append(rows, map[string]any{"id": it.ID, "from": it.Path, "to": it.Path, "creator": m.Creator, "category": m.Category, "subcategory": m.Subcategory, "theme": m.Theme, "status": m.Status})
				}
				continue
			}
			moveIDs = append(moveIDs, it.ID)
			moveSet[it.ID] = true
			rows = append(rows, map[string]any{"id": it.ID, "from": it.Path, "to": filepath.ToSlash(filepath.Join(folder, stem+it.Ext)), "creator": m.Creator, "category": m.Category, "subcategory": m.Subcategory, "theme": m.Theme, "status": m.Status})
		}
		if len(moveIDs) == 0 && len(metaOnly) == 0 {
			return map[string]any{"noop": true, "title": "These files are already organised", "rows": rows}, nil
		}
		var plan Plan
		var e error
		if len(moveIDs) > 0 {
			plan, e = s.planNamesOptionsContext(ctx, "move", moveIDs, "", "", "", nil, &MoveOptions{Choices: choices, Destinations: dest, Names: names}, progress)
			if e != nil {
				return nil, e
			}
		} else {
			plan = Plan{ID: uid(), Action: "move", Status: "planned", At: time.Now().Format(time.RFC3339Nano), Items: []string{}, Steps: []Step{}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}}
		}
		for _, it := range metaOnly {
			key := strings.ToLower(root) + "|" + it.ID
			plan.Items = append(plan.Items, it.ID)
			plan.MetaBefore[key] = it.Meta
			plan.MetaAfter[key] = classified[it.ID]
		}

		for _, it := range chosen {
			if !moveSet[it.ID] {
				continue
			}
			for _, st := range plan.Steps {
				if st.Source == filepath.Join(root, filepath.FromSlash(it.Path)) {
					rel, _ := filepath.Rel(root, st.Dest)
					newKey := strings.ToLower(root) + "|" + itemID(it.Kind, filepath.ToSlash(rel))
					plan.MetaAfter[newKey] = classified[it.ID]
					for _, r := range rows {
						if r["id"] == it.ID {
							r["to"] = filepath.ToSlash(rel)
						}
					}
					break
				}
			}
		}
		s.mu.Lock()
		if s.scan.At != at || s.root(p.Kind) != root || s.scan.Running {
			delete(s.plans, plan.ID)
			s.mu.Unlock()
			return nil, errors.New("Library changed; prepare this preview again")
		}
		for key, v := range plan.MetaBefore {
			if s.config.Metadata[key] != v {
				delete(s.plans, plan.ID)
				s.mu.Unlock()
				return nil, errors.New("Labels changed while preparing this preview. Review again")
			}
		}
		plan.Organized = true
		s.plans[plan.ID] = plan
		s.mu.Unlock()
		return map[string]any{"plan": plan, "rows": rows, "title": fmt.Sprintf("Organise %d files with %s", len(plan.Items), p.Name)}, nil
	})
}
