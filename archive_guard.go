package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const manifestLimit = 16 << 20

func checkArchive(files []*zip.File, checkBytes bool) error {
	if len(files) > 50000 {
		return errors.New("Backup exceeds 50,000 entries")
	}
	seen := map[string]bool{}
	var total uint64
	for _, f := range files {
		rel := strings.ReplaceAll(f.Name, "\\", "/")
		if f.FileInfo().IsDir() {
			continue
		}
		key := strings.ToLower(rel)
		if !filepath.IsLocal(rel) || filepath.ToSlash(filepath.Clean(rel)) != rel || strings.Contains(rel, ":") || seen[key] || !f.Mode().IsRegular() {
			return fmt.Errorf("Invalid or repeated backup path · %s", rel)
		}
		seen[key] = true
		n := f.UncompressedSize64
		switch {
		case rel == "WLStudio-manifest.json":
			if n > manifestLimit {
				return errors.New("Backup metadata exceeds 16 MiB. Select fewer files")
			}
		case strings.HasPrefix(rel, "WLStudio-thumbnails/"):
			if !validThumb(strings.TrimPrefix(rel, "WLStudio-thumbnails/")) || n > 10<<20 {
				return errors.New("Invalid thumbnail in backup")
			}
		case strings.HasPrefix(rel, "CustomAssets/"):
			if blockedAsset(rel) {
				return fmt.Errorf("Unsupported asset type in backup · %s", rel)
			}
		case strings.HasPrefix(rel, "Media/"):
			ext := strings.ToLower(filepath.Ext(rel))
			if !imageExt(ext) && !videoExt(ext) {
				return fmt.Errorf("Unsupported media · %s", rel)
			}
		default:
			ext := strings.ToLower(filepath.Ext(rel))
			if !(allowed("collections", rel) || allowed("scenes", rel) || allowed("poses", rel)) || ext != ".json" && ext != ".png" {
				return fmt.Errorf("Unsupported save path · %s", rel)
			}
		}
		if n > 8<<30 {
			return errors.New("Backup member exceeds 8 GiB")
		}
		if rel != "WLStudio-manifest.json" {
			total += n
		}
		if total > 25<<30 {
			return errors.New("Backup exceeds 25 GiB expanded")
		}
		if checkBytes || rel == "WLStudio-manifest.json" {
			r, e := f.Open()
			if e != nil {
				return e
			}
			if rel == "WLStudio-manifest.json" {
				var m struct {
					Format   string
					Metadata map[string]Meta
				}
				b, er := io.ReadAll(io.LimitReader(r, manifestLimit+1))
				if er != nil || len(b) > manifestLimit || json.Unmarshal(b, &m) != nil || m.Format != "WLContentStudio-1" {
					e = errors.New("Invalid backup manifest")
				}
			} else {
				var size int64
				size, e = io.Copy(io.Discard, io.LimitReader(r, int64(n)+1))
				if e == nil && size != int64(n) {
					e = errors.New("Backup member size mismatch")
				}
			}
			ce := r.Close()
			if e != nil {
				return e
			}
			if ce != nil {
				return ce
			}
		}
	}
	if !seen["wlstudio-manifest.json"] {
		return errors.New("Missing WILMA backup manifest")
	}
	return nil
}

// Only clean abandoned stages when the recorded ZIP still matches, the
// journal is absent, and the staged file still matches the owned preview.
type previewOwner struct {
	ID, Zip, Hash string
	Steps         []Step
}

func (s *Studio) expirePreviews() {
	dir := filepath.Join(s.dir, "import-stage")
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		id := f.Name()
		if !f.IsDir() || !validBackupID(id) {
			continue
		}
		root := filepath.Join(dir, id)
		marker := filepath.Join(root, ".preview.json")
		raw, e := os.ReadFile(marker)
		var m previewOwner
		if e != nil || json.Unmarshal(raw, &m) != nil || m.ID != id {
			continue
		}
		if _, e = os.Lstat(filepath.Join(s.dir, "journal", id+".json")); !os.IsNotExist(e) {
			continue
		}
		if _, e = verifyVersion(m.Zip, m.Hash); e != nil {
			continue
		}
		ok := true
		for _, st := range m.Steps {
			if st.SourceRoot != root || !filepath.IsLocal(mustRelative(root, st.Source)) {
				ok = false
				break
			}
			if _, e = verifyVersion(st.Source, st.Hash); e != nil {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		for _, st := range m.Steps {
			if _, e = verifyVersion(st.Source, st.Hash); e != nil || os.Remove(st.Source) != nil {
				ok = false
				break
			}
			for p := filepath.Dir(st.Source); p != root && filepath.IsLocal(mustRelative(root, p)); p = filepath.Dir(p) {
				if os.Remove(p) != nil {
					break
				}
			}
		}
		if ok {
			_ = os.Remove(marker)
			_ = os.Remove(root)
		}
	}
}
