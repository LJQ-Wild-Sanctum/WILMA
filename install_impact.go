package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Only updates require this pass. Direct links and folder-level possibilities
// have distinct wording. The results are warnings, never proof of non-use.
func installAssetImpact(ctx context.Context, c *InstallChange, progress func(int, int, string) error) ([]string, error) {
	affected, folders := map[string]bool{}, map[string]bool{}
	for _, f := range c.Files {
		if f.Kind != "assets" || f.BeforeHash == "" {
			continue
		}
		path := strings.ToLower(strings.TrimPrefix(f.Rel, "CustomAssets/"))
		affected[path] = true
		if folder, _, ok := strings.Cut(path, "/"); ok {
			folders[folder] = true
		}
	}
	if len(affected) == 0 {
		return nil, nil
	}
	var files, warnings []string
	e := filepath.WalkDir(c.Root, func(path string, d fs.DirEntry, err error) error {
		if er := ctx.Err(); er != nil {
			return er
		}
		rel := filepath.ToSlash(mustRelative(c.Root, path))
		if err != nil || d.Type()&os.ModeSymlink != 0 {
			warnings = append(warnings, "Could not check · "+rel)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".zip", ".wlsave":
			warnings = append(warnings, "Archive not inspected · "+rel)
		case ".json", ".gltf":
			if d.Type().IsRegular() {
				files = append(files, rel)
			} else {
				warnings = append(warnings, "Could not check · "+rel)
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	for i, rel := range files {
		if e = progress(i, len(files), "Checking shared update paths · "+rel); e != nil {
			return nil, e
		}
		d, er := readSaveContext(ctx, c.Root, rel)
		if er != nil {
			warnings = append(warnings, "Could not read · "+rel)
			continue
		}
		exact, possible := false, false
		for _, ref := range references(d) {
			key := strings.ToLower(ref)
			if affected[key] {
				exact = true
				break
			}
			folder, _, _ := strings.Cut(key, "/")
			if folders[folder] {
				possible = true
			}
		}
		if exact {
			warnings = append(warnings, "Direct reference · "+rel)
		} else if possible {
			warnings = append(warnings, "Uses the same asset folder · "+rel)
		}
	}
	return warnings, ctx.Err()
}

func verifyInstallImpact(ctx context.Context, c *InstallChange, progress func(int, int, string) error) error {
	now, e := installAssetImpact(ctx, c, progress)
	if e != nil {
		return e
	}
	if !slices.Equal(now, c.UpdateImpact) {
		return errors.New("Saves using the assets have changed. Review replacements again")
	}
	return nil
}

func verifyUnpairedInstall(c *InstallChange) error {
	for _, rel := range c.Unpaired {
		if _, exists, e := installExisting(c.Root, rel); e != nil || exists {
			return fmt.Errorf("An unrelated preview occupies %s. Keep both versions or choose another folder", rel)
		}
	}
	return nil
}
