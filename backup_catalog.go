package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type BackupEntry struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Size     int64    `json:"size"`
	Modified int64    `json:"modified"`
	Items    int      `json:"items"`
	Files    int      `json:"files"`
	Contents []string `json:"contents"`
	Missing  int      `json:"missing"`
	Error    string   `json:"error,omitempty"`
}

func backupFilename(name string) bool {
	return name == filepath.Base(name) && !strings.ContainsAny(name, "/\\:") &&
		strings.HasSuffix(strings.ToLower(name), ".zip") &&
		(strings.HasPrefix(name, "WL-package-") || strings.HasPrefix(name, "WILMA-backup-"))
}

func (s *Studio) backupPath(name string) (string, error) {
	if !backupFilename(name) {
		return "", errors.New("Choose a WILMA backup from the list")
	}
	p, err := safe(s.dir, "exports/"+name)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("This backup is missing or is not a regular ZIP file")
	}
	return p, nil
}

// Read ZIP directories and their small WILMA manifests, never the backed-up
// videos or save data. Older WL-package ZIPs retain their original filenames.
func (s *Studio) backups() ([]BackupEntry, error) {
	rows := []BackupEntry{}
	entries, err := os.ReadDir(filepath.Join(s.dir, "exports"))
	if os.IsNotExist(err) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	for _, ent := range entries {
		if !backupFilename(ent.Name()) {
			continue
		}
		p, err := s.backupPath(ent.Name())
		if err != nil {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		rows = append(rows, BackupEntry{ID: ent.Name(), Name: ent.Name(), Path: p, Size: info.Size(), Modified: info.ModTime().UnixMilli(), Contents: []string{}})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Modified > rows[j].Modified })
	// Keep a large export folder responsive. All files remain available via
	// Open backup folder, including archives beyond this recent list.
	if len(rows) > 200 {
		rows = rows[:200]
	}
	for i := range rows {
		r := &rows[i]
		zr, err := zip.OpenReader(r.Path)
		if err != nil {
			r.Error = "This ZIP could not be read. Open the backup folder to check it."
			continue
		}
		manifestFound := false
		for _, f := range zr.File {
			if f.Name != "WLStudio-manifest.json" {
				if !f.FileInfo().IsDir() {
					r.Files++
					if len(r.Contents) < 30 {
						r.Contents = append(r.Contents, f.Name)
					}
				}
				continue
			}
			if f.UncompressedSize64 > 16<<20 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			var m struct {
				Format   string                     `json:"format"`
				Metadata map[string]json.RawMessage `json:"metadata"`
				Missing  []string                   `json:"missingDependencies"`
			}
			err = json.NewDecoder(io.LimitReader(rc, 16<<20)).Decode(&m)
			rc.Close()
			if err == nil && m.Format == "WLContentStudio-1" {
				manifestFound, r.Items, r.Missing = true, len(m.Metadata), len(m.Missing)
			}
		}
		zr.Close()
		if !manifestFound {
			r.Error = "This ZIP has no readable WILMA backup information. Use Choose another backup ZIP to review it."
		}
	}
	return rows, nil
}
