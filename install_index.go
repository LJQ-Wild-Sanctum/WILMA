package main

import (
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func installedItem(root, kind, rel string) *Item {
	p, e := safe(root, rel)
	if e != nil {
		return nil
	}
	info, e := os.Stat(p)
	if e != nil || !info.Mode().IsRegular() {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if kind != "assets" && ext != ".json" {
		return nil
	}
	it := &Item{ID: itemID(kind, rel), Kind: kind, Path: rel, Name: strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel)), Folder: filepath.ToSlash(filepath.Dir(rel)), Size: info.Size(), Modified: info.ModTime().UnixMilli(), Ext: ext}
	if kind != "assets" {
		it.Preview = pair(root, rel)
	} else if imageExt(ext) {
		it.Preview = rel
		f, e := os.Open(p)
		if e == nil {
			cfg, _, er := image.DecodeConfig(f)
			f.Close()
			if er == nil {
				it.Width, it.Height = cfg.Width, cfg.Height
			}
		}
	}
	return it
}

// Collect only affected records outside the lock. Large CustomAssets trees do
// not need another scan after installation or undo.
func (s *Studio) updateInstallIndex(p Plan, undo bool) {
	c := p.Install
	replacements := map[string]*Item{}
	deltas := map[string]int64{}
	kept := map[string]bool{}
	for _, rel := range c.KeptAssets {
		kept[strings.ToLower(rel)] = true
	}
	for _, f := range c.Files {
		if undo && kept[strings.ToLower(f.Rel)] {
			continue
		}
		if undo {
			deltas[f.Kind] += f.BeforeSize - f.Size
		} else {
			deltas[f.Kind] += f.Size - f.BeforeSize
		}
		id := itemID(f.Kind, f.Rel)
		if f.Kind == "assets" || strings.EqualFold(filepath.Ext(f.Rel), ".json") {
			replacements[id] = installedItem(c.Root, f.Kind, f.Rel)
		}
	}
	for _, pkg := range c.Packages {
		rel := pkg.Folder + "/" + pkg.SaveName
		if actual, exists, e := installExisting(c.Root, rel); e == nil && exists {
			r, _ := filepath.Rel(c.Root, actual)
			rel = filepath.ToSlash(r)
		}
		replacements[itemID(pkg.Kind, rel)] = installedItem(c.Root, pkg.Kind, rel)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.Library != c.Root {
		return
	}
	next := make([]Item, 0, len(s.scan.Items)+len(replacements))
	for _, it := range s.scan.Items {
		if replacement, ok := replacements[it.ID]; ok {
			if replacement != nil {
				replacement.Meta = s.config.Metadata[s.metaKey(replacement.Kind, replacement.ID)]
				replacement.Thumbnail = replacement.Meta.Thumbnail
				next = append(next, *replacement)
			}
			delete(replacements, it.ID)
		} else {
			next = append(next, it)
		}
	}
	for _, it := range replacements {
		if it != nil {
			it.Meta = s.config.Metadata[s.metaKey(it.Kind, it.ID)]
			it.Thumbnail = it.Meta.Thumbnail
			next = append(next, *it)
		}
	}
	for kind, n := range deltas {
		s.scan.Bytes[kind] += n
	}
	s.scan.Counts = map[string]int{}
	s.itemIndex = map[string]int{}
	sort.Slice(next, func(i, j int) bool { return next[i].Modified > next[j].Modified })
	s.scan.Items = next
	folders := map[string]map[string]bool{}
	for kind, fs := range s.scan.Folders {
		folders[kind] = map[string]bool{}
		for _, f := range fs {
			folders[kind][f] = true
		}
	}
	for i, it := range next {
		s.itemIndex[it.ID] = i
		s.scan.Counts[it.Kind]++
		if folders[it.Kind] == nil {
			folders[it.Kind] = map[string]bool{}
		}
		for f := it.Folder; f != ""; f = filepath.ToSlash(filepath.Dir(f)) {
			if f == "." || f == "MySaves" {
				break
			}
			if !folders[it.Kind][f] {
				s.scan.Folders[it.Kind] = append(s.scan.Folders[it.Kind], f)
				folders[it.Kind][f] = true
			}
		}
	}
	s.scan.At = nextScanStamp(s.scan.At, time.Now())
	s.auditCache = nil
}
