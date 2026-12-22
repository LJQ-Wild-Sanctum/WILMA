package main

import (
	"errors"
	"path/filepath"
	"strings"
)

type MoveConflict struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	Destination string   `json:"destination"`
	Files       []string `json:"files"`
}
type MoveOptions struct {
	FastRename    bool
	SkipConflicts bool
	Choices       map[string]string
	Destinations  map[string]string
	Names         map[string]string
}

// A JSON file and its paired thumbnail share one decision and one suffix.
func moveNameConflicts(root string, it Item, destRel string, occupied func(string) (bool, error), reserved map[string]bool) ([]string, error) {
	rels := []string{destRel}
	if it.Preview != "" && it.Preview != it.Path {
		rels = append(rels, strings.TrimSuffix(destRel, filepath.Ext(destRel))+filepath.Ext(it.Preview))
	}
	conflicts := []string{}
	for _, rel := range rels {
		dest, e := safe(root, rel)
		if e != nil {
			return nil, e
		}
		exists, e := occupied(dest)
		if e != nil {
			return nil, e
		}
		if exists || reserved[strings.ToLower(dest)] {
			conflicts = append(conflicts, rel)
		}
	}
	return conflicts, nil
}
func validateMoveChoices(ids []string, choices map[string]string) error {
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	for id, choice := range choices {
		if !selected[id] || (choice != "keepboth" && choice != "skip") {
			return errors.New("Choose Keep both or Skip for each name conflict")
		}
	}
	return nil
}
