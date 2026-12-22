package main

import (
	"errors"
	"sort"
	"strings"
	"unicode"
)

var catalogFields = map[string]bool{"creator": true, "category": true, "subcategory": true, "theme": true, "status": true, "project": true, "chapter": true, "checkpoint": true, "tags": true}

func normaliseCatalog(values []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if len(v) > 240 || strings.ContainsFunc(v, unicode.IsControl) {
			return nil, errors.New("Use label names of up to 240 bytes, without line breaks")
		}
		key := strings.ToLower(v)
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	if len(out) > 3000 {
		return nil, errors.New("Save up to 3,000 choices in each label list")
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}

func metaCatalogValues(m Meta) map[string][]string {
	return map[string][]string{"creator": {m.Creator}, "category": {m.Category}, "subcategory": {m.Subcategory}, "theme": {m.Theme}, "status": {m.Status}, "project": {m.Project}, "chapter": {m.Chapter}, "checkpoint": {m.Checkpoint}, "tags": strings.Split(m.Tags, ",")}
}

// Caller owns s.mu. Choices are independent of assignments, so removing a
// catalogue entry never silently relabels files or invalidates undo records.
func (s *Studio) rememberLabels(m Meta) {
	next := make(map[string][]string, len(s.config.LabelCatalog))
	for k, v := range s.config.LabelCatalog {
		next[k] = v
	}
	for k, values := range metaCatalogValues(m) {
		v, e := normaliseCatalog(append(append([]string{}, next[k]...), values...))
		if e == nil {
			next[k] = v
		}
	}
	s.config.LabelCatalog = next
}

func (s *Studio) migrateLabelCatalog() {
	values := map[string][]string{}
	defaults := map[string][]string{
		"category":    {"Characters", "Outfits", "Hair", "Vehicles", "Props", "Saved scenes", "Tools"},
		"subcategory": {"Tops", "Bottoms", "Bikini", "Footwear", "Accessories", "Body attachments", "Armor", "Head", "Beards", "Body", "Pubic", "Land", "Air", "Sail", "Space", "Map-building", "Background", "Furniture", "Machines", "Weapons", "Objects"},
		"theme":       {"Modern", "Fantasy", "Sci-fi", "Nature", "Horror", "Apocalypse", "Slums", "Kinky"},
		"status":      {"To sort", "To review", "In progress", "Ready to use", "Finished", "Archive"},
		"tags":        {"Male", "Female", "Futa/trans", "Human", "Creature", "Kerpali", "Preset", "Custom", "Sculpted", "Remix", "Skinned", "Custom models", "Animated", "Interactive", "Collection", "FPS heavy", "Long load"},
	}
	for k, list := range defaults {
		if _, ok := s.config.LabelCatalog[k]; !ok {
			values[k] = list
		}
	}
	for k, list := range s.config.LabelCatalog {
		values[k] = append([]string{}, list...)
	}
	for _, m := range s.config.Metadata {
		for k, list := range metaCatalogValues(m) {
			values[k] = append(values[k], list...)
		}
	}
	s.config.LabelCatalog = map[string][]string{}
	for k, list := range values {
		if !catalogFields[k] {
			continue
		}
		// Deduplicate before enforcing the limit; an old collection can have
		// millions of repeated assignments but only a few creator names.
		seen := map[string]bool{}
		clean := []string{}
		for _, v := range list {
			v = strings.TrimSpace(v)
			key := strings.ToLower(v)
			if v != "" && !seen[key] && len(v) <= 240 && !strings.ContainsFunc(v, unicode.IsControl) && len(clean) < 3000 {
				seen[key] = true
				clean = append(clean, v)
			}
		}
		s.config.LabelCatalog[k], _ = normaliseCatalog(clean)
	}
}

func (s *Studio) saveLabelCatalog(field string, values []string) error {
	if !catalogFields[field] {
		return errors.New("Choose a supported label list")
	}
	v, e := normaliseCatalog(values)
	if e != nil {
		return e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.config.LabelCatalog
	next := make(map[string][]string, len(old)+1)
	for k, list := range old {
		next[k] = list
	}
	next[field] = v
	s.config.LabelCatalog = next
	if e = s.save(); e != nil {
		s.config.LabelCatalog = old
	}
	return e
}
