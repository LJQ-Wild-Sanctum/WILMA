package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Read only one indexed creation. History lookup is a separate, explicit action.
// Never accept a path from the browser, or report a stale result after switching libraries.
func (s *Studio) creationInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	v, e := s.readCreation(r.Context(), q.Get("id"), q.Get("at"), q.Get("source") == "1")
	reply(w, v, e)
}

var errCreationChanged = errors.New("The library changed. Refresh and reopen this save.")

func (s *Studio) readCreation(ctx context.Context, id, at string, source bool) (any, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	x, e := s.get(id)
	root := s.config.Library
	valid := func() bool {
		return at != "" && at == s.scan.At && root != "" && s.config.Library == root && root == s.scanLibrary && !s.scan.Running && !s.scan.Cancelled && !s.installBusy
	}
	ok := valid()
	s.mu.Unlock()
	if !ok || e != nil || !wsSaveKind(x.Kind) || x.Ext != ".json" {
		return nil, errCreationChanged
	}
	path, e := safe(root, x.Path)
	if e != nil {
		return nil, e
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() != x.Size || st.ModTime().UnixMilli() != x.Modified {
		return nil, errCreationChanged
	}
	var result any
	if source {
		result, e = findCreationInstall(ctx, s.dir, root, path, x)
	} else {
		result, e = s.inspectContext(ctx, id)
	}
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	ok = valid()
	s.mu.Unlock()
	if !ok || !sameVersion(path, st) {
		return nil, errCreationChanged
	}
	return result, ctx.Err()
}

// Match the latest complete installation that actually wrote this pathname.
// A reused, moved or edited file is never attributed by name alone. Only return
// package names, not an entire journal or original download path.
type creationInstall struct {
	When       string   `json:"when,omitempty"`
	Packages   []string `json:"packages,omitempty"`
	Changed    bool     `json:"changed,omitempty"`
	Incomplete bool     `json:"incomplete,omitempty"`
}

func findCreationInstall(ctx context.Context, dir, root, path string, x Item) (creationInstall, error) {
	var result creationInstall
	journal := filepath.Join(dir, "journal")
	files, e := os.ReadDir(journal)
	if os.IsNotExist(e) {
		return result, nil
	}
	if e != nil {
		return result, e
	}
	var latest time.Time
	var digest string
	for _, entry := range files {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, e := entry.Info()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
			result.Incomplete = true
			continue
		}
		b, e := os.ReadFile(filepath.Join(journal, entry.Name()))
		var record struct {
			At, Status, Action string
			Install            *struct {
				Root     string
				Packages []struct{ ItemID, FileName string }
				Files    []struct{ Rel, Hash string }
			}
		}
		if e != nil || json.Unmarshal(b, &record) != nil {
			result.Incomplete = true
			continue
		}
		c := record.Install
		if record.Status != "complete" || record.Action != "install" || c == nil || c.Root != root {
			continue
		}
		date, e := time.Parse(time.RFC3339Nano, record.At)
		if e != nil {
			result.Incomplete = true
			continue
		}
		if date.Before(latest) {
			continue
		}
		for _, f := range c.Files {
			if f.Rel != x.Path {
				continue
			}
			var names []string
			for _, pkg := range c.Packages {
				if pkg.ItemID == x.ID && pkg.FileName != "" {
					names = append(names, filepath.Base(filepath.FromSlash(strings.ReplaceAll(pkg.FileName, "\\", "/"))))
				}
			}
			if len(names) == 0 || f.Hash == "" || date.Equal(latest) {
				result.Incomplete = true
			}
			latest, digest, result.When, result.Packages = date, f.Hash, record.At, names
			break
		}
	}
	if !latest.IsZero() {
		sum, e := fileHashContext(ctx, path, nil)
		if e != nil {
			return creationInstall{}, e
		}
		if digest != sum {
			result.Changed = true
			result.Packages = nil
		}
	}
	return result, nil
}

// Resolve only the links in the open save. The common path is one indexed
// lookup per link. Keep a single case-insensitive fallback pass for names
// supplied with different casing or absent on disk.
func (s *Studio) resolveSaveLinks(ctx context.Context, refs []string, kind, root, at string) (map[string]string, error) {
	available := make(map[string]string, len(refs))
	wanted := map[string]bool{}
	s.mu.Lock()
	defer s.mu.Unlock()
	if root != s.root(kind) || at != s.scan.At {
		return nil, errCreationChanged
	}
	for _, rel := range refs {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if strings.Contains(rel, ":") || strings.HasPrefix(rel, "/") {
			continue
		}
		id := itemID("assets", "CustomAssets/"+rel)
		key := strings.ToLower(rel)
		if i, ok := s.itemIndex[id]; ok && i >= 0 && i < len(s.scan.Items) && s.scan.Items[i].ID == id {
			available[key] = id
		} else {
			wanted[key] = true
		}
	}
	if len(wanted) == 0 {
		return available, nil
	}
	for i := range s.scan.Items {
		if i%1024 == 0 {
			if e := ctx.Err(); e != nil {
				return nil, e
			}
		}
		a := &s.scan.Items[i]
		if a.Kind != "assets" {
			continue
		}
		key := strings.ToLower(strings.TrimPrefix(a.Path, "CustomAssets/"))
		if wanted[key] {
			available[key] = a.ID
			delete(wanted, key)
			if len(wanted) == 0 {
				break
			}
		}
	}
	return available, nil
}
