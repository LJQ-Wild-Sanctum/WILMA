package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type zipUndoReview struct {
	Plan      Plan     `json:"plan"`
	Digest    string   `json:"digest"`
	Survivors []string `json:"survivors"`
}

func (s *Studio) reviewZIPUndo(id string) (zipUndoReview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p Plan
	if !validBackupID(id) {
		return zipUndoReview{}, errors.New("Invalid restore record")
	}
	b, e := os.ReadFile(filepath.Join(s.dir, "journal", id+".json"))
	if e != nil || json.Unmarshal(b, &p) != nil || p.ID != id {
		return zipUndoReview{}, errors.New("Cannot read the restore record")
	}
	return s.selectZIPUndo(p)
}

// Only complete, introduced save/preview pairs and media can move out of the
// live tree. Never infer ownership of assets or profile thumbnails. Scope the
// journal before the first write so restart recovery honours the same exclusions.
func (s *Studio) selectZIPUndo(p Plan) (zipUndoReview, error) {
	var r zipUndoReview
	bad := errors.New("This is not a completed ZIP restore")
	if p.Status != "complete" || p.Action != "import" || !validBackupID(p.ID) || p.Install != nil || p.FolderMove != nil || p.MediaImport != nil || p.Deletion != nil || p.MediaEdit || len(p.ZIPKept) > 0 {
		return r, bad
	}
	if e := s.connectedPlan(p); e != nil {
		return r, e
	}
	stage := filepath.Join(s.dir, "import-stage", p.ID)
	steps := p.Steps
	before, after := p.MetaBefore, p.MetaAfter
	p.MetaBefore = map[string]Meta{}
	p.MetaAfter = map[string]Meta{}
	p.Items = []string{}
	p.Steps = []Step{}
	p.ZIPKept = []Step{}
	introduced := map[string]bool{}
	for _, st := range steps {
		if st.SourceRoot != stage || checkStep(st) != nil || st.QuickHash {
			return r, bad
		}
		k := strings.ToLower(st.Dest)
		if introduced[k] {
			return r, bad
		}
		introduced[k] = true
	}
	for _, st := range steps {
		rel := filepath.ToSlash(mustRelative(st.SourceRoot, st.Source))
		destRel := rel
		root, kind := s.config.Library, ""
		switch {
		case strings.HasPrefix(rel, "CustomAssets/"), strings.HasPrefix(rel, "WLStudio-thumbnails/"):
			p.ZIPKept = append(p.ZIPKept, st)
			continue
		case strings.HasPrefix(rel, "Media/"):
			root, kind, destRel = s.config.Media, "media", strings.TrimPrefix(rel, "Media/")
			ext := strings.ToLower(filepath.Ext(rel))
			if !imageExt(ext) && !videoExt(ext) {
				return r, bad
			}
		case allowed("collections", rel):
			kind = "collections"
		case allowed("poses", rel):
			kind = "poses"
		case allowed("scenes", rel):
			kind = "scenes"
		default:
			return r, bad
		}
		if st.DestRoot != root || st.Dest != filepath.Join(root, filepath.FromSlash(destRel)) {
			return r, bad
		}
		ext := filepath.Ext(st.Dest)
		base := strings.TrimSuffix(st.Dest, ext)
		if kind != "media" && strings.EqualFold(ext, ".png") {
			if !introduced[strings.ToLower(base)+".json"] {
				p.ZIPKept = append(p.ZIPKept, st)
				continue
			}
		} else {
			if kind != "media" {
				if !strings.EqualFold(ext, ".json") {
					return r, bad
				}
				if !introduced[strings.ToLower(base)+".png"] {
					_, present, e := installExisting(root, strings.TrimSuffix(destRel, filepath.Ext(destRel))+".png")
					if e != nil || present {
						return r, fmt.Errorf("Preview is not part of this restore. Keep this pair together · %s", st.Dest)
					}
				}
			}
			id := itemID(kind, destRel)
			key := s.metaKey(kind, id)
			if s.config.Metadata[key] != after[key] {
				return r, fmt.Errorf("Labels changed since restore · %s", destRel)
			}
			if m, ok := before[key]; ok {
				p.MetaBefore[key] = m
			}
			if m, ok := after[key]; ok {
				p.MetaAfter[key] = m
			}
			p.Items = append(p.Items, id)
		}
		survivor, e := undoSurvivor(p, st, len(p.Steps))
		if e != nil {
			return r, e
		}
		r.Survivors = append(r.Survivors, survivor)
		p.Steps = append(p.Steps, st)
	}
	if len(p.Steps) == 0 {
		return r, errors.New("Only shared assets, app thumbnails or previews of existing saves were added. All files were kept")
	}
	b, e := json.Marshal(p)
	if e != nil {
		return r, e
	}
	r.Digest = fmt.Sprintf("%x", sha256.Sum256(b))
	r.Plan = p
	return r, nil
}
