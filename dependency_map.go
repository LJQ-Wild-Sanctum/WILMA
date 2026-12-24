package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const dependencyScope = "Direct relative paths in indexed collections, scenes and poses. External files, archives and links inside models or materials may be missing. A file with no direct match may still be in use."

// Same supported reference types for backup warnings and the asset map.
func supportedDependencyExt(ext string) bool {
	switch ext {
	case ".obj", ".glb", ".gltf", ".bin", ".wav", ".ogg", ".mp3", ".flac", ".fbx", ".mtl", ".dds", ".tga":
		return true
	}
	return imageExt(ext)
}
func wsSaveKind(kind string) bool {
	return kind == "collections" || kind == "scenes" || kind == "poses"
}

// Workshop checks and legacy background reports can overlap. Do not let
// two publishers share the same temporary filename.
var saveIndexWriter sync.Mutex

func writeLinkIndex(path string, next linkStore) error {
	saveIndexWriter.Lock()
	defer saveIndexWriter.Unlock()
	return atomicJSON(path, next)
}

func (s *Studio) rememberLinks(snap snapshot, links wsLinks) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.At == snap.at && s.config.Library == snap.root && !s.scan.Running && !s.scan.Cancelled {
		s.auditCache = map[string]any{"consumers": links.consumers, "scope": dependencyScope}
		s.auditAt = snap.at
		s.auditRoot = snap.root
	}
}

// Keep this stricter than the single-image copy tool. A role guessed from
// names is always a heuristic. Do not offer in-place conversion of formats.
var installedColour = regexp.MustCompile("(?i)(albedo|base[_. -]?colou?r|diffuse)")

type textureImpact struct {
	Token     string
	Saves     []string
	Checked   int
	Bytes     int64
	Paths     []string
	protected map[string]string
}

// The discovery list for a write review must include saves created outside
// WILMA after the scan. Force a refresh if the set changed. Never follow links.
func confirmSaveSet(ctx context.Context, s snapshot) error {
	paths := map[string]bool{}
	for i := range s.items {
		x := &s.items[i]
		if wsSaveKind(x.Kind) {
			paths[x.Path] = true
		}
	}
	for _, base := range []string{"Collections", "MySaves", "CustomPoses"} {
		dir := filepath.Join(s.root, base)
		if _, e := os.Lstat(dir); os.IsNotExist(e) {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return wsBlock(nil, path)
			}
			if d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".json") || strings.HasSuffix(strings.ToLower(path), ".hairfix.json") {
				return nil
			}
			rel, e := filepath.Rel(s.root, path)
			if e != nil {
				return e
			}
			rel = filepath.ToSlash(rel)
			if !allowed("collections", rel) && !allowed("scenes", rel) && !allowed("poses", rel) {
				return nil
			}
			if !paths[rel] {
				return fmt.Errorf("New save found · %s. Refresh and review again", rel)
			}
			delete(paths, rel)
			return nil
		})
		if err != nil {
			return err
		}
	}
	if len(paths) != 0 {
		return errors.New("Saves changed. Refresh and review the texture selection again")
	}
	return nil
}

// A texture pass is bound to the reviewed files, settings, complete supported
// save inventory and contents. Read from disk even if a timestamp was reused.
// This preflight never trusts cached matches or modifies an installed file.
func reviewTextureImpact(ctx context.Context, s snapshot, q workshopReq, show wsProgress) (textureImpact, error) {
	r := textureImpact{Saves: []string{}, Paths: []string{}, protected: map[string]string{}}
	if s.root == "" || q.Generation == "" || q.Generation != s.at || len(q.IDs) == 0 || len(q.IDs) > 500 ||
		q.Format != "same" || (q.Limit != 1024 && q.Limit != 2048 && q.Limit != 4096) || q.Quality < 50 || q.Quality > 100 {
		return r, errors.New("Review the current selection and resize settings again")
	}
	selected := make(map[string]*Item, len(q.IDs))
	for _, id := range q.IDs {
		if _, ok := selected[id]; ok {
			return r, errors.New("Duplicate selection. Refresh first")
		}
		selected[id] = nil
	}
	for i := range s.items {
		x := &s.items[i]
		if _, ok := selected[x.ID]; ok {
			selected[x.ID] = x
		}
	}
	for i, id := range q.IDs {
		x := selected[id]
		if x == nil || x.Kind != "assets" || !installedColour.MatchString(x.Name) || technical.MatchString(x.Path) || x.Size > maxSource || x.Size <= 0 || max(x.Width, x.Height) <= q.Limit {
			return r, errors.New("Only clearly named, larger colour textures can be changed in place. Use separate copies for uncertain images")
		}
		path, e := resizedPath(s.root, x.Path)
		if e != nil {
			return r, e
		}
		show(fmt.Sprintf("Checking texture %d / %d · %s", i+1, len(q.IDs), x.Path))
		st, e := os.Lstat(path)
		if e != nil || st.Size() != x.Size || st.ModTime().UnixMilli() != x.Modified {
			return r, fmt.Errorf("Refresh changed texture · %s", x.Path)
		}
		h, e := hashContext(ctx, path)
		if e != nil {
			return r, e
		}
		r.protected[id] = h
		r.Paths = append(r.Paths, x.Path)
		r.Bytes += x.Size
	}
	if e := confirmSaveSet(ctx, s); e != nil {
		return r, e
	}
	links, e := mapSaveLinks(ctx, s, show, true, false)
	if e != nil {
		return r, e
	}
	if len(links.Skipped) > 0 {
		return r, fmt.Errorf("%d saves could not be read, including %s. Use separate copies or resolve the unreadable saves first", len(links.Skipped), links.Skipped[0])
	}
	r.Checked = links.Checked
	for i := range s.items {
		x := &s.items[i]
		if !wsSaveKind(x.Kind) {
			continue
		}
		for _, id := range links.BySave[x.ID] {
			if selected[id] != nil {
				r.Saves = append(r.Saves, x.Path)
				break
			}
		}
	}
	sort.Strings(r.Saves)
	raw, e := json.Marshal([]any{s.root, s.at, q.Limit, q.Quality, r.Paths, r.protected, r.Saves, links.version})
	if e != nil {
		return r, e
	}
	r.Token = wsSum(raw)
	if q.Token != "" && q.Token != r.Token {
		return r, errors.New("Texture or save contents changed since review. Refresh and review the affected files again")
	}
	return r, nil
}
