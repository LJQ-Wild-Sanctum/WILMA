package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// This opt-in overrides only a declared CRC mismatch after the exact expected
// number of bytes was decoded. Truncation, decompression errors and size/path
// checks remain fatal. SHA-256 verification of staged/copied files is unchanged.
type archiveChecksumReader struct {
	io.Reader
	expected, read int64
	name           string
	warnings       *[]string
}

func isArchiveChecksumError(err error) bool { return errors.Is(err, zip.ErrChecksum) }
func archiveEntryReader(r io.Reader, f *zip.File, allow bool, warnings *[]string) io.Reader {
	if !allow {
		return r
	}
	return &archiveChecksumReader{Reader: r, expected: int64(f.UncompressedSize64), name: f.Name, warnings: warnings}
}
func (r *archiveChecksumReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.read += int64(n)
	if isArchiveChecksumError(err) && r.read == r.expected {
		warning := "Checksum warning accepted for " + r.name + ". Decoded size matched; the archive’s recorded CRC did not."
		already := false
		for _, old := range *r.warnings {
			if old == warning {
				already = true
				break
			}
		}
		if !already && len(*r.warnings) < 100 {
			*r.warnings = append(*r.warnings, warning)
		}
		return n, io.EOF
	}
	return n, err
}

type PackagePreferences struct {
	NamePattern   *string `json:"namePattern"`
	Folder        *string `json:"folder"`
	Labels        Meta    `json:"labels"`
	AllowChecksum *bool   `json:"allowChecksum"`
}

func packageSaveBase(kind, level string) string {
	if kind == "scenes" {
		return "MySaves/" + level
	}
	return "Collections"
}
func packageFolderSuffix(folder string) (string, error) {
	folder = strings.Trim(strings.ReplaceAll(strings.TrimSpace(folder), "\\", "/"), "/")
	if folder == "" {
		return "", nil
	}
	for _, part := range strings.Split(folder, "/") {
		if err := validName(part); err != nil {
			return "", err
		}
	}
	if len(folder) > 180 {
		return "", errors.New("Use a shorter save folder path")
	}
	return folder, nil
}
func mergePackageLabels(before, labels Meta) Meta {
	for _, p := range []struct {
		dst *string
		src string
	}{{&before.Creator, labels.Creator}, {&before.Category, labels.Category}, {&before.Subcategory, labels.Subcategory}, {&before.Theme, labels.Theme}, {&before.Status, labels.Status}, {&before.Tags, labels.Tags}, {&before.Project, labels.Project}, {&before.Chapter, labels.Chapter}, {&before.Checkpoint, labels.Checkpoint}, {&before.Notes, labels.Notes}} {
		if p.src != "" {
			*p.dst = p.src
		}
	}
	return before
}

func (s *Studio) setPackagePreferences(ids []string, prefs PackagePreferences) error {
	if len(ids) == 0 {
		return errors.New("Choose at least one collected WL content file")
	}
	for _, v := range []string{prefs.Labels.Creator, prefs.Labels.Category, prefs.Labels.Subcategory, prefs.Labels.Theme, prefs.Labels.Status, prefs.Labels.Tags, prefs.Labels.Project, prefs.Labels.Chapter, prefs.Labels.Checkpoint, prefs.Labels.Notes} {
		if len(v) > 4096 {
			return errors.New("Use shorter labels")
		}
	}
	s.packageMu.Lock()
	defer s.packageMu.Unlock()
	old := s.packageBook.Items
	next := append([]StoredPackage{}, old...)
	positions := map[string]int{}
	for i, p := range next {
		positions[p.ID] = i
	}
	seen := map[string]bool{}
	for n, id := range ids {
		i, ok := positions[id]
		if !ok || seen[id] {
			return errors.New("Choose each collected content file once")
		}
		seen[id] = true
		p := &next[i]
		if prefs.NamePattern != nil {
			pattern := *prefs.NamePattern
			unknown := strings.ReplaceAll(strings.ReplaceAll(pattern, "{name}", ""), "{n}", "")
			name := strings.NewReplacer("{name}", p.Name, "{n}", fmt.Sprint(n+1)).Replace(pattern)
			if strings.ContainsAny(unknown, "{}") {
				return errors.New("Save names support {name} and {n}")
			}
			if err := validName(name); err != nil {
				return err
			}
			if len(name) > 200 {
				return errors.New("Use a shorter save name")
			}
			p.InstallName = name
		}
		if prefs.Folder != nil {
			folder, err := packageFolderSuffix(*prefs.Folder)
			if err != nil {
				return err
			}
			p.FolderSuffix = folder
			p.InstallFolder = packageSaveBase(p.Kind, p.Level)
			if folder != "" {
				p.InstallFolder += "/" + folder
			}
		}
		p.Labels = mergePackageLabels(p.Labels, prefs.Labels)
		if prefs.AllowChecksum != nil {
			p.AllowChecksum = *prefs.AllowChecksum
		}
	}
	s.packageBook.Items = next
	if err := s.savePackageBook(); err != nil {
		s.packageBook.Items = old
		return err
	}
	return nil
}

func applyPackagePreferences(pkg *InstallPackage, source PackageSource) error {
	if source.InstallName != "" {
		if err := validName(source.InstallName); err != nil {
			return err
		}
		pkg.Name = source.InstallName
		pkg.SaveName = source.InstallName + ".json"
		for i := range pkg.Files {
			if pkg.Files[i].Kind != "assets" {
				pkg.Files[i].Rel = source.InstallName + filepath.Ext(pkg.Files[i].Rel)
			}
		}
	}
	if source.FolderSuffix != "" {
		folder, err := packageFolderSuffix(source.FolderSuffix)
		if err != nil {
			return err
		}
		pkg.Folder = packageSaveBase(pkg.Kind, pkg.Level) + "/" + folder
	}
	return installFolder(pkg.Kind, pkg.Level, pkg.Folder)
}
