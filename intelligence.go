package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type AuditIssue struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	Missing    []string `json:"missing"`
	Error      string   `json:"error,omitempty"`
	References int      `json:"references"`
}

func (s *Studio) audit() (map[string]any, error) {
	snap := s.snapshot()
	return runAudit(context.Background(), snap, func(int, int, string) error { return nil })
}
func (s *Studio) importPlan(path string) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running {
		return Plan{}, errors.New("Finish the scan first")
	}
	z, e := zip.OpenReader(path)
	if e != nil {
		return Plan{}, e
	}
	defer z.Close()
	if e = checkArchive(z.File, false); e != nil {
		return Plan{}, e
	}
	if len(z.File) > 50000 {
		return Plan{}, errors.New("backup ZIP contains too many entries")
	}
	var manifest struct {
		Format   string          `json:"format"`
		Metadata map[string]Meta `json:"metadata"`
	}
	found := false
	for _, f := range z.File {
		if f.Name == "WLStudio-manifest.json" {
			if f.UncompressedSize64 > manifestLimit {
				return Plan{}, errors.New("Manifest too large")
			}
			r, e := f.Open()
			if e != nil {
				return Plan{}, e
			}
			b, e := io.ReadAll(io.LimitReader(r, manifestLimit))
			r.Close()
			if e != nil {
				return Plan{}, e
			}
			if e = json.Unmarshal(b, &manifest); e != nil {
				return Plan{}, e
			}
			found = true
		}
	}
	if !found || manifest.Format != "WLContentStudio-1" {
		return Plan{}, errors.New("Choose a ZIP exported by WL Content Studio. General archives are not supported")
	}
	p := Plan{ID: uid(), Action: "import", Status: "planned", At: time.Now().Format(time.RFC3339Nano), Items: []string{}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}}
	stage := filepath.Join(s.dir, "import-stage", p.ID)
	if e = os.MkdirAll(stage, 0700); e != nil {
		return Plan{}, e
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(stage)
		}
	}()
	var total uint64
	seen := map[string]bool{}
	for _, f := range z.File {
		if f.FileInfo().IsDir() || f.Name == "WLStudio-manifest.json" {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return Plan{}, errors.New("backup ZIP links are not supported")
		}
		rel := strings.ReplaceAll(f.Name, "\\", "/")
		if seen[strings.ToLower(rel)] {
			return Plan{}, errors.New("Duplicate backup ZIP path")
		}
		seen[strings.ToLower(rel)] = true
		total += f.UncompressedSize64
		if f.UncompressedSize64 > 8<<30 || total > 25<<30 {
			return Plan{}, errors.New("backup ZIP exceeds the 25 GB import limit")
		}
		kind := ""
		root := s.config.Library
		destRel := rel
		switch {
		case allowed("collections", rel):
			kind = "collections"
		case allowed("scenes", rel):
			kind = "scenes"
		case allowed("poses", rel):
			kind = "poses"
		case strings.HasPrefix(rel, "CustomAssets/"):
			kind = "assets"
		case strings.HasPrefix(rel, "WLStudio-thumbnails/"):
			name := strings.TrimPrefix(rel, "WLStudio-thumbnails/")
			if !validThumb(name) || f.UncompressedSize64 > 10<<20 {
				return Plan{}, errors.New("Invalid app thumbnail in backup ZIP")
			}
			kind = "thumbnail"
			root = s.dir
			destRel = "thumbnails/" + name
		case strings.HasPrefix(rel, "Media/"):
			kind = "media"
			root = s.config.Media
			destRel = strings.TrimPrefix(rel, "Media/")
		default:
			return Plan{}, fmt.Errorf("Unsupported backup ZIP path: %s", rel)
		}
		if kind != "thumbnail" && kind != "assets" && kind != "media" && !strings.EqualFold(filepath.Ext(rel), ".json") && !strings.EqualFold(filepath.Ext(rel), ".png") {
			return Plan{}, errors.New("Unexpected file in a save folder")
		}
		if kind == "media" && !imageExt(strings.ToLower(filepath.Ext(rel))) && !videoExt(strings.ToLower(filepath.Ext(rel))) {
			return Plan{}, errors.New("Unsupported media entry")
		}
		dest, e := safe(root, destRel)
		if e != nil {
			return Plan{}, e
		}
		src, e := safe(stage, rel)
		if e != nil {
			return Plan{}, e
		}
		if e = os.MkdirAll(filepath.Dir(src), 0700); e != nil {
			return Plan{}, e
		}
		r, e := f.Open()
		if e != nil {
			return Plan{}, e
		}
		out, e := os.OpenFile(src, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			r.Close()
			return Plan{}, e
		}
		n, e := io.Copy(out, io.LimitReader(r, int64(f.UncompressedSize64)+1))
		e = errors.Join(e, r.Close(), out.Sync(), out.Close())
		if e != nil || uint64(n) != f.UncompressedSize64 {
			return Plan{}, errors.New("backup ZIP extraction failed size or integrity checks")
		}
		hash, e := fileHash(src)
		if e != nil {
			return Plan{}, e
		}
		if existsFold(dest) {
			h, e := fileHash(dest)
			if e != nil || h != hash {
				return Plan{}, fmt.Errorf("A different file already exists: %s. No files were imported", destRel)
			}
			if kind != "thumbnail" {
				id := itemID(kind, destRel)
				if m, exists := manifest.Metadata[id]; exists && validThumb(m.Thumbnail) {
					key := s.metaKey(kind, id)
					if old, exists := s.config.Metadata[key]; exists {
						p.MetaBefore[key] = old
						thumb := m.Thumbnail
						m = old
						if m.Thumbnail == "" {
							m.Thumbnail = thumb
						}
					}
					p.MetaAfter[key] = m
				}
			}
			os.Remove(src)
			continue
		}
		p.Steps = append(p.Steps, Step{Source: src, Dest: dest, Hash: hash, Size: n, SourceRoot: stage, DestRoot: root})
		if strings.EqualFold(filepath.Ext(rel), ".json") || kind == "media" || kind == "assets" {
			id := itemID(kind, destRel)
			p.Items = append(p.Items, id)
			if m, exists := manifest.Metadata[id]; exists {
				key := s.metaKey(kind, id)
				if old, ok := s.config.Metadata[key]; ok {
					p.MetaBefore[key] = old
					if old != (Meta{}) {
						thumb := m.Thumbnail
						m = old
						if m.Thumbnail == "" && validThumb(thumb) {
							m.Thumbnail = thumb
						}
					}
				}
				p.MetaAfter[key] = m
			}
		}
	}
	if len(p.Steps) == 0 {
		return Plan{}, errors.New("All files in this backup already exist with identical contents")
	}
	sort.Slice(p.Steps, func(i, j int) bool { return p.Steps[i].Dest < p.Steps[j].Dest })
	sum, er := fileHash(path)
	if er != nil {
		return Plan{}, er
	}
	if er = atomicJSON(filepath.Join(stage, ".preview.json"), previewOwner{p.ID, path, sum, p.Steps}); er != nil {
		return Plan{}, er
	}
	s.plans[p.ID] = p
	ok = true
	return p, nil
}
