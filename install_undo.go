package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

func (s *Studio) startInstallUndo(id string) (Job, error) {
	return s.installUndoTask(id, false, "")
}
func (s *Studio) installUndoTask(id string, review bool, digest string) (Job, error) {
	if !validBackupID(id) {
		return Job{}, errors.New("Invalid install ID")
	}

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
	if p.ID != id || p.Status != "complete" || p.Install == nil || filepath.Dir(p.Install.Stage) != filepath.Join(s.dir, "install-stage") || !validBackupID(filepath.Base(p.Install.Stage)) {
		return Job{}, errors.New("Choose a completed installation")
	}
	s.mu.Lock()
	root := s.config.Library
	s.mu.Unlock()
	if root != p.Install.Root {
		return Job{}, errors.New("Reconnect the library used for this installation")
	}
	kind := "installundo"
	if review {
		kind = "installundoreview"
	}
	return s.startInstallJob(kind, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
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
		if e := verifyUnpairedInstall(p.Install); e != nil {
			return nil, e
		}
		impact, e := installAssetImpact(ctx, p.Install, progress)
		if e != nil {
			return nil, e
		}
		p.Install.UpdateImpact = impact
		kept, e := findSharedInstallAssets(ctx, p, progress)
		if e != nil {
			return nil, e
		}
		p.Install.KeptAssets = kept
		p.Install.UndoRoot = filepath.Join(s.dir, "recovery", "install-undo-"+id)
		raw, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		fingerprint := fmt.Sprintf("%x", sha256.Sum256(raw))
		if digest != "" && digest != fingerprint {
			return nil, errors.New("Files to keep changed. Review installation Undo again")
		}
		keep := map[string]bool{}
		for _, rel := range kept {
			keep[strings.ToLower(rel)] = true
		}
		affected := []map[string]any{}
		var total int64
		for i, f := range p.Install.Files {
			if e := progress(i, len(p.Install.Files), "Checking installed file: "+f.Rel); e != nil {
				return nil, e
			}
			if keep[strings.ToLower(f.Rel)] {
				continue
			}
			affected = append(affected, map[string]any{"path": f.Rel, "bytes": f.Size, "update": f.BeforeHash != ""})
			total += f.Size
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
		if review {
			return map[string]any{"recordID": id, "digest": fingerprint, "paths": affected, "updateImpact": impact, "labels": len(p.MetaAfter), "bytes": total, "keptAssets": kept, "undoRoot": p.Install.UndoRoot}, nil
		}
		if e = stageInstallUndo(ctx, p, keep, progress); e != nil {
			return nil, e
		}
		if gameRunning() {
			return nil, errors.New("Close Wild Life before undoing an installation")
		}
		if e = s.verifyInstallLabels(p, true); e != nil {
			return nil, e
		}
		if e = verifyInstallImpact(ctx, p.Install, progress); e != nil {
			return nil, e
		}
		if e = verifyUnpairedInstall(p.Install); e != nil {
			return nil, e
		}
		// Retaining installer bytes can take minutes on large selections. Recheck
		// late-arriving references before the first destructive action.
		latest, er := findSharedInstallAssets(ctx, p, progress)
		if er != nil {
			return nil, er
		}
		if !slices.Equal(latest, kept) {
			return nil, errors.New("Shared assets changed while making copies. Review Undo again")
		}
		if er = ctx.Err(); er != nil {
			return nil, er
		}
		if gameRunning() {
			return nil, errors.New("Close Wild Life before undoing an installation")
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
		return map[string]any{"recordID": p.ID, "undone": true, "undoRoot": p.Install.UndoRoot, "keptAssets": kept, "packageWarning": warning}, nil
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
	// An update can restore an older save that still needs a newly supplied asset.
	// Check those original bytes, even while the updated save is still live.
	for _, f := range c.Files {
		if f.BeforeHash == "" {
			continue
		}
		switch strings.ToLower(filepath.Ext(f.Rel)) {
		case ".json", ".gltf", ".mtl":
			paths = append(paths, f.Backup)
		}
	}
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
		if d.IsDir() && strings.HasPrefix(d.Name(), ".wlstudio") && d.Name() != ".wlstudio-recovery" {
			return filepath.SkipDir
		}
		ext := strings.ToLower(filepath.Ext(pth))
		if !d.IsDir() {
			rel, _ := filepath.Rel(c.Root, pth)
			normalized := strings.ToLower(filepath.ToSlash(rel))
			if strings.HasPrefix(normalized, "customassets/") && !ownSaves[normalized] {
				folder, _, _ := strings.Cut(strings.TrimPrefix(normalized, "customassets/"), "/")
				if _, ok := prefixes[folder+"/"]; ok {
					prefixes[folder+"/"] = true
				}
			}
		}
		if !d.IsDir() && (ext == ".zip" || ext == ".wlsave") {
			uncertain = true
		}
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
		if e != nil || !info.Mode().IsRegular() || info.Size() > 128<<20 {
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
