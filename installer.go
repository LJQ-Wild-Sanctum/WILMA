package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// These apply to one archive, not a user's shelf or combined installation.
// Keep malformed archives from exhausting storage while streaming normal batches.
const installByteLimit int64 = 25 << 30
const installEntryLimit = 100000

type PackageSource struct {
	Path          string `json:"path"`
	Name          string `json:"name"`
	StoredID      string `json:"storedID,omitempty"`
	AllowChecksum bool   `json:"allowChecksum,omitempty"`
	InstallName   string `json:"installName,omitempty"`
	FolderSuffix  string `json:"folderSuffix,omitempty"`
	Labels        Meta   `json:"labels,omitempty"`
}
type InstallUpload struct {
	ID, Dir string
	Sources []PackageSource
}
type InstallFile struct {
	Source     string `json:"source"`
	Rel        string `json:"rel"`
	Kind       string `json:"kind"`
	Hash       string `json:"hash"`
	Size       int64  `json:"size"`
	BeforeHash string `json:"beforeHash,omitempty"`
	BeforeSize int64  `json:"beforeSize,omitempty"`
	Backup     string `json:"backup,omitempty"`
	Hold       string `json:"hold,omitempty"`
	Temp       string `json:"temp,omitempty"`
	Phase      string `json:"phase,omitempty"`
}
type InstallPackage struct {
	AlsoInstalled []string `json:"alsoInstalled,omitempty"`

	Refs           []string `json:"-"`
	AssetConflicts int      `json:"assetConflicts,omitempty"`

	LargeTextures int           `json:"largeTextures,omitempty"`
	AllowChecksum bool          `json:"allowChecksum,omitempty"`
	ChecksumError bool          `json:"checksumError,omitempty"`
	Labels        Meta          `json:"labels,omitempty"`
	ID            string        `json:"id"`
	StoredID      string        `json:"storedID,omitempty"`
	Name          string        `json:"name"`
	FileName      string        `json:"fileName"`
	Kind          string        `json:"kind"`
	Level         string        `json:"level,omitempty"`
	Folder        string        `json:"folder"`
	SaveName      string        `json:"saveName"`
	Version       string        `json:"version"`
	Characters    int           `json:"characters"`
	Props         int           `json:"props"`
	Bytes         int64         `json:"bytes"`
	FilesCount    int           `json:"filesCount"`
	HasPreview    bool          `json:"hasPreview"`
	Warnings      []string      `json:"warnings"`
	Error         string        `json:"error,omitempty"`
	New           int           `json:"new"`
	Reused        int           `json:"reused"`
	Updated       int           `json:"updated"`
	Conflicts     []string      `json:"conflicts"`
	ItemID        string        `json:"itemID,omitempty"`
	Files         []InstallFile `json:"-"`
	Preview       string        `json:"-"`
}
type InstallSession struct {
	ID        string           `json:"id"`
	Root      string           `json:"-"`
	Dir       string           `json:"-"`
	UploadDir string           `json:"-"`
	Packages  []InstallPackage `json:"packages"`
}
type InstallChoice struct {
	ID     string `json:"id"`
	Folder string `json:"folder"`
	Policy string `json:"policy"`
}
type InstallChange struct {
	UpdateImpact    []string        `json:"updateImpact,omitempty"`
	Unpaired        []string        `json:"unpaired,omitempty"`
	UnchangedLabels map[string]Meta `json:"unchangedLabels,omitempty"`

	UndoRoot     string              `json:"undoRoot,omitempty"`
	Dependencies []InstallDependency `json:"dependencies,omitempty"`

	LabelChanges int              `json:"labelChanges,omitempty"`
	Root         string           `json:"root"`
	Stage        string           `json:"stage"`
	Packages     []InstallPackage `json:"packages"`
	Files        []InstallFile    `json:"files"`
	ReusedFiles  []InstallFile    `json:"reusedFiles"`
	Added        int              `json:"added"`
	Updated      int              `json:"updated"`
	Reused       int              `json:"reused"`
	KeptAssets   []string         `json:"keptAssets,omitempty"`
}

func archiveNameValid(n string) bool {
	e := strings.ToLower(filepath.Ext(n))
	return e == ".zip" || e == ".wlsave"
}
func installEntryPath(n string) (string, error) {
	n = strings.ReplaceAll(n, "\\", "/")
	if n == "" || strings.HasPrefix(n, "/") || strings.ContainsAny(n, ":\x00") {
		return "", errors.New("Invalid archive path")
	}
	for _, part := range strings.Split(strings.TrimSuffix(n, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return "", errors.New("Invalid archive path segment")
		}
		if e := validName(part); e != nil {
			return "", fmt.Errorf("Invalid archive filename %q: %w", part, e)
		}
	}
	return n, nil
}
func ignoredArchivePath(n string) bool {
	return strings.HasPrefix(n, "__MACOSX/") || path.Base(n) == ".DS_Store"
}
func blockedAsset(n string) bool {
	switch strings.ToLower(path.Ext(n)) {
	case ".exe", ".dll", ".bat", ".cmd", ".com", ".ps1", ".msi", ".reg", ".lnk", ".url", ".pak", ".scr", ".cpl", ".vbs", ".vbe", ".hta", ".wsf", ".wsh", ".jse", ".pif", ".msc", ".msix":
		return true
	}
	return false
}
func copyInstallFile(ctx context.Context, source, dest string, progress func(int64) error) (string, int64, error) {
	f, e := os.Open(source)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	return writeInstallStream(ctx, f, dest, installByteLimit, progress)
}
func fileHashContext(ctx context.Context, p string, progress func(int64) error) (string, error) {
	f, e := os.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 256<<10)
	var count int64
	for {
		if e = ctx.Err(); e != nil {
			return "", e
		}
		n, re := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			count += int64(n)
			if progress != nil {
				if e = progress(count); e != nil {
					return "", e
				}
			}
		}
		if re == io.EOF {
			break
		}
		if re != nil {
			return "", re
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func writeInstallStream(ctx context.Context, r io.Reader, dest string, limit int64, progress func(int64) error) (string, int64, error) {
	if e := os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
		return "", 0, e
	}
	f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", 0, e
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(dest)
		}
	}()
	h := sha256.New()
	buf := make([]byte, 256<<10)
	var total int64
	for {
		if e = ctx.Err(); e != nil {
			return "", total, e
		}
		n, re := r.Read(buf)
		if n > 0 {
			total += int64(n)
			if limit > 0 && total > limit {
				return "", total, errors.New("File exceeds the installation size limit")
			}
			if _, e = f.Write(buf[:n]); e != nil {
				return "", total, e
			}
			h.Write(buf[:n])
			if progress != nil {
				if e = progress(total); e != nil {
					return "", total, e
				}
			}
		}
		if re == io.EOF {
			break
		}
		if re != nil {
			return "", total, re
		}
	}
	if e = f.Sync(); e != nil {
		return "", total, e
	}
	if e = f.Close(); e != nil {
		return "", total, e
	}
	ok = true
	return hex.EncodeToString(h.Sum(nil)), total, nil
}
func installExisting(root, rel string) (string, bool, error) {
	if _, e := safe(root, rel); e != nil {
		return "", false, e
	}
	current := root
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		entries, e := os.ReadDir(current)
		if os.IsNotExist(e) {
			return filepath.Join(current, filepath.FromSlash(strings.Join(parts[i:], "/"))), false, nil
		}
		if e != nil {
			return "", false, e
		}
		found := ""
		for _, ent := range entries {
			if strings.EqualFold(ent.Name(), part) {
				if found != "" {
					return "", false, errors.New("Ambiguous filename casing")
				}
				found = ent.Name()
			}
		}
		if found == "" {
			return filepath.Join(current, filepath.FromSlash(strings.Join(parts[i:], "/"))), false, nil
		}
		current = filepath.Join(current, found)
		info, e := os.Lstat(current)
		if e != nil {
			return "", false, e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", false, errors.New("Linked destinations are not supported")
		}
		if i < len(parts)-1 && !info.IsDir() {
			return "", false, errors.New("Destination parent is a file")
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return "", false, errors.New("Destination is not a regular file")
		}
	}
	return current, true, nil
}
func installFolder(kind, level, folder string) error {
	base := "Collections"
	if kind == "scenes" {
		if !supportedSceneWorld(level) {
			return errors.New("This game world is not supported by the installer")
		}
		base = "MySaves/" + level
	}
	if folder != base && !strings.HasPrefix(folder, base+"/") {
		return errors.New("Choose a folder in the detected section and world")
	}
	_, e := installEntryPath(folder)
	return e
}

type packageArchive struct {
	Package  InstallPackage
	Reader   *zip.ReadCloser
	Entries  map[string]*zip.File
	Paths    map[string]string
	SavePath string
	Data     map[string]any
}

// Read only the manifest and ZIP directory. Asset payloads are verified when
// the user starts installation, so collecting a package never waits for indexing.
func readPackageManifest(ctx context.Context, source PackageSource) (*packageArchive, error) {
	a := &packageArchive{Package: InstallPackage{ID: uid(), FileName: source.Name, StoredID: source.StoredID, AllowChecksum: source.AllowChecksum, Labels: source.Labels, Warnings: []string{}, Conflicts: []string{}}}
	p := &a.Package
	if !archiveNameValid(source.Name) {
		return a, errors.New("Choose a .wlsave or .zip WL content file")
	}
	info, e := os.Lstat(source.Path)
	if e != nil {
		return a, e
	}
	if !info.Mode().IsRegular() {
		return a, errors.New("Choose a regular archive file")
	}
	if info.Size() > installByteLimit {
		return a, errors.New("Archive exceeds 25 GB")
	}
	z, e := zip.OpenReader(source.Path)
	if e != nil {
		return a, fmt.Errorf("Not a readable ZIP archive: %w", e)
	}
	ok := false
	defer func() {
		if !ok {
			z.Close()
		}
	}()
	a.Reader = z
	if len(z.File) > installEntryLimit {
		return a, errors.New("Archive has too many entries")
	}
	entries := map[string]*zip.File{}
	paths := map[string]string{}
	var expanded int64
	for _, f := range z.File {
		if e = ctx.Err(); e != nil {
			return a, e
		}
		n, er := installEntryPath(f.Name)
		if er != nil {
			return a, er
		}
		if ignoredArchivePath(n) {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 || f.Mode().Type() != 0 && !f.FileInfo().IsDir() {
			return a, errors.New("Archive links and special files are not supported")
		}
		if f.Flags&1 != 0 {
			return a, errors.New("Encrypted archives are not supported")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if n == "WLStudio-manifest.json" {
			return a, errors.New("This is an app backup. Use Import backup ZIP in Backups & recovery")
		}
		key := strings.ToLower(n)
		if _, ok := entries[key]; ok {
			return a, errors.New("Duplicate archive path")
		}
		if f.UncompressedSize64 > 8<<30 {
			return a, errors.New("An archive entry exceeds 8 GB")
		}
		expanded += int64(f.UncompressedSize64)
		if expanded > installByteLimit {
			return a, errors.New("Archive expands beyond 25 GB")
		}
		entries[key] = f
		paths[key] = n
	}
	var jsonName string
	var data map[string]any
	for key, f := range entries {
		if !strings.HasSuffix(key, ".json") {
			continue
		}
		if f.UncompressedSize64 > 128<<20 {
			return a, errors.New("Save JSON exceeds 128 MB")
		}
		r, er := f.Open()
		if er != nil {
			return a, er
		}
		checked := archiveEntryReader(r, f, source.AllowChecksum, &p.Warnings)
		b, er := io.ReadAll(io.LimitReader(checked, (128<<20)+1))
		r.Close()
		if er != nil {
			return a, fmt.Errorf("Unable to read save JSON: %w", er)
		}
		d, er := decodeSave(b)
		if er != nil {
			continue
		}
		m, ok := d.(map[string]any)
		if !ok {
			continue
		}
		_, hasVersion := m["version"]
		_, hasLevel := m["level"].(string)
		_, hasProps := m["props"].([]any)
		_, hasCharacters := m["characters"].([]any)
		if !hasVersion || !hasLevel || !hasProps || !hasCharacters {
			continue
		}
		if jsonName != "" {
			return a, errors.New("This download contains several saves. Choose separate downloads with one save each.")
		}
		jsonName = paths[key]
		data = m
	}
	if jsonName == "" {
		return a, errors.New("No supported Wild Life save JSON found")
	}
	p.SaveName = path.Base(jsonName)
	p.Name = strings.TrimSuffix(p.SaveName, path.Ext(p.SaveName))
	p.Level, _ = data["level"].(string)
	p.Kind = "collections"
	p.Folder = "Collections"
	if p.Level != "" {
		p.Kind = "scenes"
		p.Folder = "MySaves/" + p.Level
	}
	if e = installFolder(p.Kind, p.Level, p.Folder); e != nil {
		return a, e
	}
	p.Version = fmt.Sprint(data["version"])
	p.Characters = len(data["characters"].([]any))
	p.Props = len(data["props"].([]any))
	// Only a save plus its package's asset tree is accepted. Paths are preserved.
	packDir := path.Dir(jsonName)
	if packDir == "." {
		// A loose save and matching preview have unambiguous destinations. Any
		// extra file would require guessing how an asset directory should be named.
		preview := strings.ToLower(strings.TrimSuffix(jsonName, path.Ext(jsonName)) + ".png")
		for key := range entries {
			if key != strings.ToLower(jsonName) && key != preview {
				return a, errors.New("This loose save includes extra files. Ask for the original folder layout with assets beside its save. WILMA cannot safely guess it")
			}
		}
		p.Warnings = append(p.Warnings, "Loose save detected. Only the save and its matching preview, if present, will be installed")
	}
	for key := range entries {
		n := paths[key]
		if packDir != "." && !strings.HasPrefix(n, packDir+"/") {
			return a, errors.New("This download contains files outside the folder holding its save.")
		}
		if blockedAsset(n) {
			return a, fmt.Errorf("This download contains an unsupported file: %s", n)
		}
	}
	a.Entries, a.Paths, a.SavePath, a.Data = entries, paths, jsonName, data
	p.Bytes, p.FilesCount = expanded, len(entries)
	ok = true
	return a, nil
}
func inspectInstallPackage(ctx context.Context, source PackageSource, stage string, progress func(int, int, string) error) (InstallPackage, error) {
	a, e := readPackageManifest(ctx, source)
	p := a.Package
	if e != nil {
		return p, e
	}
	defer a.Reader.Close()
	if e = os.MkdirAll(stage, 0700); e != nil {
		return p, e
	}
	entries, paths, jsonName, data := a.Entries, a.Paths, a.SavePath, a.Data
	packDir := path.Dir(jsonName)
	p.Bytes = 0
	stem := strings.TrimSuffix(jsonName, path.Ext(jsonName))
	previewKey := strings.ToLower(stem + ".png")
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for i, key := range keys {
		f := entries[key]
		n := paths[key]
		if packDir != "." && !strings.HasPrefix(n, packDir+"/") {
			return p, errors.New("This download contains files outside the folder holding its save.")
		}
		if blockedAsset(n) {
			return p, fmt.Errorf("This download contains an unsupported file: %s", n)
		}
		if e = progress(i, len(keys), "Verifying "+source.Name+" / "+path.Base(n)); e != nil {
			return p, e
		}
		dest, er := safe(stage, n)
		if er != nil {
			return p, er
		}
		r, er := f.Open()
		if er != nil {
			return p, er
		}
		hash, size, er := writeInstallStream(ctx, archiveEntryReader(r, f, source.AllowChecksum, &p.Warnings), dest, int64(f.UncompressedSize64), nil)
		r.Close()
		if er != nil {
			return p, fmt.Errorf("Archive integrity check failed for %s: %w", n, er)
		}
		if size != int64(f.UncompressedSize64) {
			return p, errors.New("Archive entry size did not match")
		}
		kind, rel := "assets", "CustomAssets/"+n
		if n == jsonName {
			kind, rel = p.Kind, path.Base(n)
		} else if key == previewKey {
			kind, rel = p.Kind, path.Base(n)
			p.HasPreview = true
			p.Preview = dest
		}
		if kind == "assets" && imageExt(strings.ToLower(path.Ext(n))) && size >= 128<<10 {
			if cfg, ok := variantHeader(dest); ok && (cfg.Width >= 4096 || cfg.Height >= 4096) {
				p.LargeTextures++
			}
		}
		p.Files = append(p.Files, InstallFile{Source: dest, Rel: rel, Kind: kind, Hash: hash, Size: size})
		p.Bytes += size
	}
	p.FilesCount = len(p.Files)
	p.Refs = references(data)
	for _, ref := range p.Refs {
		r := strings.ReplaceAll(ref, "\\", "/")
		if strings.Contains(r, ":") || strings.HasPrefix(r, "/") {
			continue
		}
		r = strings.TrimPrefix(r, "CustomAssets/")
		if _, ok := entries[strings.ToLower(r)]; !ok {
			p.Warnings = append(p.Warnings, "Referenced file is not included: "+r)
		}
	}
	if !p.HasPreview {
		p.Warnings = append(p.Warnings, "No paired preview image; you can add a thumbnail after installation")
	}
	return p, nil
}
