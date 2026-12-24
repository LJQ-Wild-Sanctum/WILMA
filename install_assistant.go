package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type InstallDependency struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Users  int    `json:"users"`
	Hash   string `json:"-"`
}

// A folder suggestion is useful only when the exact save bytes occur there.
// Index names once for a whole batch. A same-name save in another world is
// ineligible, even if the name and size coincide.
func (s *Studio) installCandidates() map[string][]Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]Item{}
	for _, it := range s.scan.Items {
		if it.Kind == "collections" || it.Kind == "scenes" {
			k := strings.ToLower(filepath.Base(it.Path))
			out[k] = append(out[k], it)
		}
	}
	return out
}
func findInstalledCopies(ctx context.Context, root string, p *InstallPackage, candidates map[string][]Item) {
	for _, f := range p.Files {
		if f.Kind == "assets" || !strings.EqualFold(filepath.Ext(f.Rel), ".json") {
			continue
		}
		for _, it := range candidates[strings.ToLower(f.Rel)] {
			if ctx.Err() != nil {
				return
			}
			if it.Kind != p.Kind || f.Size != it.Size || strings.EqualFold(it.Folder, p.Folder) || installFolder(p.Kind, p.Level, it.Folder) != nil {
				continue
			}
			path, exists, e := installExisting(root, it.Path)
			if e != nil || !exists {
				continue
			}
			if hash, e := fileHashContext(ctx, path, nil); e == nil && hash == f.Hash {
				p.AlsoInstalled = append(p.AlsoInstalled, it.Folder)
			}
		}
	}
}

// Explicit Keep both changes only the save and its paired preview. Never
// silently rename an asset or rewrite the save's internal references.
func separateInstallSave(root string, p *InstallPackage, seen map[string]InstallFile) error {
	p.Files = append([]InstallFile(nil), p.Files...)
	base := strings.TrimSuffix(p.SaveName, filepath.Ext(p.SaveName))
	for n := 2; n <= 10000; n++ {
		name := fmt.Sprintf("%s (%d)", base, n)
		if e := validName(name); e != nil {
			return e
		}
		taken := false
		for _, ext := range []string{".json", ".png"} {
			rel := p.Folder + "/" + name + ext
			if _, ok := seen[strings.ToLower(rel)]; ok {
				taken = true
				break
			}
			_, exists, e := installExisting(root, rel)
			if e != nil {
				return e
			}
			if exists {
				taken = true
				break
			}
		}
		if !taken {
			return applyPackagePreferences(p, PackageSource{InstallName: name})
		}
	}
	return errors.New("Choose a different folder or save name")
}

// Resolve missing references against the complete selection, then the live
// library. Keep separate evidence for files not supplied by an archive.
func resolveInstallDependencies(ctx context.Context, c *InstallChange, seen map[string]InstallFile) error {
	byPath := map[string]int{}
	for i := range c.Packages {
		p := &c.Packages[i]
		var warnings = []string{}
		for _, w := range p.Warnings {
			if !strings.HasPrefix(w, "Referenced file is not included: ") {
				warnings = append(warnings, w)
			}
		}
		used := map[string]bool{}
		for _, ref := range p.Refs {
			if e := ctx.Err(); e != nil {
				return e
			}
			key := strings.ToLower(ref)
			if used[key] {
				continue
			}
			used[key] = true
			idx, ok := byPath[key]
			if !ok {
				d := InstallDependency{Path: ref, Status: "missing"}
				rel := "CustomAssets/" + ref
				if _, ok := seen[strings.ToLower(rel)]; ok {
					d.Status = "supplied"
				} else if strings.ContainsAny(ref, ":") || strings.HasPrefix(ref, "/") || filepath.ToSlash(filepath.Clean(ref)) != ref || !filepath.IsLocal(ref) {
					d.Status = "external"
				} else if path, exists, e := installExisting(c.Root, rel); e == nil && exists {
					if h, er := fileHashContext(ctx, path, nil); er == nil {
						d.Hash = h
						d.Status = "library"
					}
				}
				idx = len(c.Dependencies)
				byPath[key] = idx
				c.Dependencies = append(c.Dependencies, d)
			}
			d := &c.Dependencies[idx]
			d.Users++
			switch d.Status {
			case "external":
				warnings = append(warnings, "Referenced file is outside the library and was not checked: "+ref)
			case "missing":
				warnings = append(warnings, "Referenced file is missing or unreadable: "+ref)
			}
		}
		p.Warnings = warnings
		p.Refs = nil
	}
	return ctx.Err()
}
func verifyLocalInstallDependencies(ctx context.Context, c *InstallChange) error {
	for _, d := range c.Dependencies {
		if d.Status != "library" {
			continue
		}
		path, exists, e := installExisting(c.Root, "CustomAssets/"+d.Path)
		if e == nil && exists {
			if h, er := fileHashContext(ctx, path, nil); er == nil && h == d.Hash {
				continue
			}
		}
		return fmt.Errorf("A local dependency changed since review · %s. Prepare the installation again", d.Path)
	}
	return ctx.Err()
}
