package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func (s *Studio) startInstallUndo(id string) (Job, error) {
	if gameRunning() {
		return Job{}, errors.New("Close Wild Life before undoing an installation")
	}
	b, e := os.ReadFile(filepath.Join(s.dir, "journal", filepath.Base(id)+".json"))
	if e != nil {
		return Job{}, e
	}
	var p Plan
	if e = json.Unmarshal(b, &p); e != nil {
		return Job{}, e
	}
	if p.Status != "complete" || p.Install == nil {
		return Job{}, errors.New("Choose a completed installation")
	}
	s.mu.Lock()
	root := s.config.Library
	s.mu.Unlock()
	if root != p.Install.Root {
		return Job{}, errors.New("Reconnect the library used for this installation")
	}
	return s.startInstallJob("installundo", func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		if e := s.reserveInstall(); e != nil {
			return nil, e
		}
		defer s.releaseInstall()
		s.mu.Lock()
		validRoot := s.config.Library == p.Install.Root
		s.mu.Unlock()
		if !validRoot {
			return nil, errors.New("Connected library changed")
		}
		if err := s.verifyInstallLabels(p, true); err != nil {
			return nil, err
		}
		if e := validateInstallRecord(p); e != nil {
			return nil, e
		}
		kept, e := findSharedInstallAssets(ctx, p, progress)
		if e != nil {
			return nil, e
		}
		p.Install.KeptAssets = kept
		keep := map[string]bool{}
		for _, rel := range kept {
			keep[strings.ToLower(rel)] = true
		}
		for i, f := range p.Install.Files {
			if e := progress(i, len(p.Install.Files), "Checking installed file: "+f.Rel); e != nil {
				return nil, e
			}
			if keep[strings.ToLower(f.Rel)] {
				continue
			}
			dest, exists, e := installExisting(p.Install.Root, f.Rel)
			if e != nil {
				return nil, e
			}
			if !exists {
				return nil, fmt.Errorf("Installed file moved or disappeared: %s", f.Rel)
			}
			h, e := fileHashContext(ctx, dest, nil)
			if e != nil || h != f.Hash {
				return nil, fmt.Errorf("Installed file changed; undo blocked: %s", f.Rel)
			}
			if f.BeforeHash != "" {
				h, e = fileHashContext(ctx, f.Backup, nil)
				if e != nil || h != f.BeforeHash {
					return nil, errors.New("An original update backup changed or disappeared")
				}
			}
		}
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		p.Status = "undoing"
		if e = s.journal(p); e != nil {
			return nil, e
		}
		if e = rollbackInstall(p); e != nil {
			p.Status, p.Error = "recovery required", e.Error()
			s.journal(p)
			return nil, e
		}
		if err := s.applyInstallLabels(p, true); err != nil {
			p.Error = err.Error()
			s.journal(p)
			return nil, err
		}
		p.Status = "undone"
		if e = s.journal(p); e != nil {
			return nil, e
		}
		s.updateInstallIndex(p, true)
		warning := ""
		if e = s.recordPackageInstallation(p, true); e != nil {
			warning = "Installation undone, but the package status could not be saved: " + e.Error()
		}
		return map[string]any{"recordID": p.ID, "undone": true, "keptAssets": kept, "packageWarning": warning}, nil
	})
}

// Keep an entire imported asset folder when another on-disk save references it.
// Unknown/unreadable dependency data conservatively keeps every added asset.
func findSharedInstallAssets(ctx context.Context, p Plan, progress func(int, int, string) error) ([]string, error) {
	c := p.Install
	prefixes := map[string]bool{}
	ownSaves := map[string]bool{}
	for _, f := range c.Files {
		if f.Kind == "assets" && f.BeforeHash == "" {
			parts := strings.Split(f.Rel, "/")
			if len(parts) >= 3 {
				prefixes[strings.ToLower(parts[1])+"/"] = false
			}
		}
		if f.Kind == "assets" && f.BeforeHash == "" {
			ownSaves[strings.ToLower(f.Rel)] = true
		}
		if f.Kind != "assets" && strings.EqualFold(filepath.Ext(f.Rel), ".json") {
			ownSaves[strings.ToLower(f.Rel)] = true
		}
	}
	if len(prefixes) == 0 {
		return []string{}, nil
	}
	paths := []string{}
	uncertain := false
	e := filepath.WalkDir(c.Root, func(pth string, d fs.DirEntry, err error) error {
		if er := ctx.Err(); er != nil {
			return er
		}
		if err != nil {
			uncertain = true
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			uncertain = true
			return nil
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".wlstudio") {
			return filepath.SkipDir
		}
		ext := strings.ToLower(filepath.Ext(pth))
		if !d.IsDir() && (ext == ".json" || ext == ".gltf" || ext == ".mtl") {
			rel, _ := filepath.Rel(c.Root, pth)
			if !ownSaves[strings.ToLower(filepath.ToSlash(rel))] {
				paths = append(paths, pth)
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	for i, pth := range paths {
		if e := progress(i, len(paths), "Checking other saved content before undo: "+filepath.Base(pth)); e != nil {
			return nil, e
		}
		info, e := os.Stat(pth)
		if e != nil || info.Size() > 128<<20 {
			uncertain = true
			continue
		}
		b, e := os.ReadFile(pth)
		if e != nil {
			uncertain = true
			continue
		}
		text := strings.ToLower(strings.ReplaceAll(string(b), "\\", "/"))
		if strings.EqualFold(filepath.Ext(pth), ".json") || strings.EqualFold(filepath.Ext(pth), ".gltf") {
			d, er := decodeSave(b)
			if er != nil {
				uncertain = true
				continue
			}
			text = ""
			var walk func(any)
			walk = func(x any) {
				switch v := x.(type) {
				case map[string]any:
					for _, a := range v {
						walk(a)
					}
				case []any:
					for _, a := range v {
						walk(a)
					}
				case string:
					normal := strings.ToLower(strings.ReplaceAll(v, "\\", "/"))
					for prefix := range prefixes {
						if strings.Contains(normal, prefix) {
							prefixes[prefix] = true
						}
					}
				}
			}
			walk(d)
		} else {
			for prefix := range prefixes {
				if strings.Contains(text, prefix) {
					prefixes[prefix] = true
				}
			}
		}
	}
	// A changed asset keeps its entire package folder, including supporting files.
	for _, f := range c.Files {
		if f.Kind != "assets" || f.BeforeHash != "" {
			continue
		}
		parts := strings.Split(f.Rel, "/")
		if len(parts) < 3 {
			continue
		}
		prefix := strings.ToLower(parts[1]) + "/"
		dest, exists, er := installExisting(c.Root, f.Rel)
		if er != nil || !exists {
			prefixes[prefix] = true
			continue
		}
		h, er := fileHashContext(ctx, dest, nil)
		if er != nil || h != f.Hash {
			prefixes[prefix] = true
		}
	}
	kept := []string{}
	for _, f := range c.Files {
		if f.Kind != "assets" || f.BeforeHash != "" {
			continue
		}
		parts := strings.Split(f.Rel, "/")
		if len(parts) >= 3 && (uncertain || prefixes[strings.ToLower(parts[1])+"/"]) {
			kept = append(kept, f.Rel)
		}
	}
	sort.Strings(kept)
	return kept, nil
}
