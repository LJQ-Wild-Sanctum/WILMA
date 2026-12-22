package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Archive copies persist independently of the game index and install staging.
type StoredPackage struct {
	Source        string `json:"source,omitempty"`
	SourceRelease string `json:"sourceRelease,omitempty"`
	SourceURL     string `json:"sourceURL,omitempty"`
	AllowChecksum bool   `json:"allowChecksum,omitempty"`
	ChecksumError bool   `json:"checksumError,omitempty"`
	InstallName   string `json:"installName,omitempty"`
	InstallFolder string `json:"installFolder,omitempty"`
	FolderSuffix  string `json:"folderSuffix,omitempty"`
	Labels        Meta   `json:"labels,omitempty"`
	ID            string `json:"id"`
	FileName      string `json:"fileName"`
	Path          string `json:"path"`
	Hash          string `json:"hash"`
	Size          int64  `json:"size"`
	Added         string `json:"added"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Level         string `json:"level,omitempty"`
	Version       string `json:"version,omitempty"`
	Characters    int    `json:"characters"`
	Props         int    `json:"props"`
	FilesCount    int    `json:"filesCount"`
	Bytes         int64  `json:"bytes"`
	HasPreview    bool   `json:"hasPreview"`
	Error         string `json:"error,omitempty"`
	Available     bool   `json:"available"`
	InstallRecord string `json:"installRecord,omitempty"`
	InstalledRoot string `json:"installedRoot,omitempty"`
	InstalledAt   string `json:"installedAt,omitempty"`
}
type PackageBook struct {
	Folder string          `json:"folder"`
	Items  []StoredPackage `json:"items"`
}

func (s *Studio) loadPackageBook() error {
	s.packageBook.Items = []StoredPackage{}
	b, e := os.ReadFile(filepath.Join(s.dir, "package-library.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &s.packageBook); e != nil {
		return fmt.Errorf("Unable to read the collected WL content files: %w", e)
	}
	if s.packageBook.Items == nil {
		s.packageBook.Items = []StoredPackage{}
	}
	for i := range s.packageBook.Items {
		if strings.Contains(s.packageBook.Items[i].Error, "zip: checksum error") {
			s.packageBook.Items[i].ChecksumError = true
		}
	}
	return nil
}
func (s *Studio) savePackageBook() error {
	return atomicJSON(filepath.Join(s.dir, "package-library.json"), s.packageBook)
}
func (s *Studio) packageFolder() string {
	if s.packageBook.Folder != "" {
		return s.packageBook.Folder
	}
	return filepath.Join(s.dir, "packages")
}
func (s *Studio) collectedPackages() PackageBook {
	s.packageMu.Lock()
	out := PackageBook{Folder: s.packageFolder(), Items: append([]StoredPackage{}, s.packageBook.Items...)}
	s.packageMu.Unlock()
	for i := range out.Items {
		p := &out.Items[i]
		f, e := os.Lstat(p.Path)
		p.Available = e == nil && f.Mode().IsRegular() && f.Size() == p.Size
	}
	return out
}
func pathInside(root, p string) bool {
	if root == "" {
		return false
	}
	r, e := filepath.Rel(strings.ToLower(filepath.Clean(root)), strings.ToLower(filepath.Clean(p)))
	return e == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}
func (s *Studio) setPackageFolder(folder string) error {
	folder = strings.TrimSpace(folder)
	if folder != "" {
		if !filepath.IsAbs(folder) {
			return errors.New("Choose an absolute folder path")
		}
		p, e := filepath.EvalSymlinks(folder)
		if e != nil {
			return errors.New("Choose an existing folder for collected WL content files")
		}
		f, e := os.Stat(p)
		if e != nil || !f.IsDir() {
			return errors.New("Choose an existing folder for collected WL content files")
		}
		s.mu.Lock()
		library, media := s.config.Library, s.config.Media
		mediaLibraries := append([]MediaLibrary{}, s.config.MediaLibraries...)
		s.mu.Unlock()
		roots := []string{library, media}
		for _, l := range mediaLibraries {
			roots = append(roots, l.Path)
		}
		s.inboxMu.Lock()
		incoming := s.inboxBook.Folder
		s.inboxMu.Unlock()
		if incoming != "" {
			roots = append(roots, incoming)
		}
		for _, root := range roots {
			if resolved, e := filepath.EvalSymlinks(root); root != "" && e == nil {
				root = resolved
			}
			if pathInside(root, p) || root != "" && pathInside(p, root) {
				return errors.New("Keep content storage separate from game folders, Media libraries and your Downloads inbox")
			}
		}
		if pathInside(s.dir, p) && !strings.EqualFold(p, filepath.Join(s.dir, "packages")) {
			return errors.New("Choose your own content storage folder, or use WILMA’s default folder")
		}
		folder = filepath.Clean(p)
	}
	s.packageMu.Lock()
	defer s.packageMu.Unlock()
	old := s.packageBook.Folder
	s.packageBook.Folder = folder
	if e := s.savePackageBook(); e != nil {
		s.packageBook.Folder = old
		return e
	}
	return nil
}
func freeArchivePath(folder, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 10000; i++ {
		n := name
		if i > 0 {
			n = fmt.Sprintf("%s (%d)%s", stem, i+1, ext)
		}
		p, exists, e := installExisting(folder, n)
		if e != nil {
			return "", e
		}
		if !exists {
			return p, nil
		}
	}
	return "", errors.New("Too many archives with this filename")
}

func (s *Studio) collectPackageStream(ctx context.Context, reader io.Reader, name string, limit int64, origin ...SanctumManifest) (StoredPackage, bool, error) {
	var p StoredPackage
	if !archiveNameValid(name) || validName(name) != nil || len(name) > 230 {
		return p, false, errors.New("Choose .wlsave or .zip files with a valid Windows filename")
	}
	s.packageMu.Lock()
	folder := s.packageFolder()
	s.packageMu.Unlock()
	if e := os.MkdirAll(folder, 0700); e != nil {
		return p, false, e
	}
	id := uid()
	tmp := filepath.Join(folder, ".wlstudio-package-"+id+".upload")
	hash, size, e := writeInstallStream(ctx, reader, tmp, limit, nil)
	if e != nil {
		return p, false, e
	}
	defer os.Remove(tmp)
	p = StoredPackage{ID: id, FileName: name, Hash: hash, Size: size, Added: time.Now().UTC().Format(time.RFC3339), Name: strings.TrimSuffix(name, filepath.Ext(name)), Available: true}
	if len(origin) > 0 {
		p.Source, p.SourceRelease, p.SourceURL = "Wild Sanctum", origin[0].Release, origin[0].Page
		p.Labels.Creator = origin[0].Creator
	}
	a, manifestErr := readPackageManifest(ctx, PackageSource{Path: tmp, Name: name})
	if manifestErr != nil {
		if ctx.Err() != nil {
			return p, false, ctx.Err()
		}
		p.Error = manifestErr.Error()
		p.ChecksumError = isArchiveChecksumError(manifestErr)
	} else {
		m := a.Package
		p.Name, p.Kind, p.Level, p.Version = m.Name, m.Kind, m.Level, m.Version
		p.Characters, p.Props, p.FilesCount, p.Bytes = m.Characters, m.Props, m.FilesCount, m.Bytes
		key := strings.ToLower(strings.TrimSuffix(a.SavePath, filepath.Ext(a.SavePath)) + ".png")
		if f := a.Entries[key]; f != nil && f.UncompressedSize64 <= 10<<20 {
			if r, er := f.Open(); er == nil {
				b, er := io.ReadAll(io.LimitReader(r, (10<<20)+1))
				r.Close()
				cfg, format, imageErr := image.DecodeConfig(bytes.NewReader(b))
				if er == nil && imageErr == nil && format == "png" && cfg.Width > 0 && cfg.Height > 0 && int64(cfg.Width)*int64(cfg.Height) <= 10000000 {
					previewDir := filepath.Join(s.dir, "package-previews")
					if er = os.MkdirAll(previewDir, 0700); er == nil {
						er = os.WriteFile(filepath.Join(previewDir, id+".png"), b, 0600)
					}
					p.HasPreview = er == nil
				}
			}
		}
		// Close before renaming the archive on Windows.
		a.Reader.Close()
	}
	preview := filepath.Join(s.dir, "package-previews", id+".png")
	keep := false
	defer func() {
		if !keep {
			os.Remove(preview)
		}
	}()
	if e = ctx.Err(); e != nil {
		return p, false, e
	}
	s.packageMu.Lock()
	defer s.packageMu.Unlock()
	for _, existing := range s.packageBook.Items {
		// Keep independent release associations and copies. Sharing mutable files
		// between catalog rows would make removal or updates affect another creator.
		if existing.Hash == hash && existing.Size == size && existing.SourceRelease == p.SourceRelease {
			if f, er := os.Lstat(existing.Path); er == nil && f.Mode().IsRegular() && f.Size() == size {
				current, er := fileHashContext(ctx, existing.Path, nil)
				if ctx.Err() != nil {
					return p, false, ctx.Err()
				}
				if er == nil && current == hash {
					return existing, true, nil
				}
			}
		}
	}
	p.Path, e = freeArchivePath(folder, name)
	if e != nil {
		return p, false, e
	}
	if e = renameDirectoryNoReplace(tmp, p.Path); e != nil {
		return p, false, e
	}
	old := s.packageBook.Items
	s.packageBook.Items = append(append([]StoredPackage{}, old...), p)
	if e = s.savePackageBook(); e != nil {
		s.packageBook.Items = old
		os.Remove(p.Path)
		return p, false, e
	}
	keep = true
	return p, false, nil
}
func (s *Studio) storedPackageSources(ids []string, allowUnsupported ...bool) ([]PackageSource, error) {
	return s.storedPackageSourcesContext(context.Background(), ids, allowUnsupported...)
}

func (s *Studio) storedPackageSourcesContext(ctx context.Context, ids []string, allowUnsupported ...bool) ([]PackageSource, error) {
	return s.storedPackageSourcesChecked(ctx, ids, true, allowUnsupported...)
}
func (s *Studio) storedPackageSourcesMetadata(ids []string) ([]PackageSource, error) {
	return s.storedPackageSourcesChecked(context.Background(), ids, false)
}
func (s *Studio) storedPackageSourcesChecked(ctx context.Context, ids []string, verify bool, allowUnsupported ...bool) ([]PackageSource, error) {
	if len(ids) == 0 {
		return nil, errors.New("Select at least one WL content file")
	}
	s.packageMu.Lock()
	defer s.packageMu.Unlock()
	byID := map[string]StoredPackage{}
	for _, p := range s.packageBook.Items {
		byID[p.ID] = p
	}
	out := []PackageSource{}
	seen := map[string]bool{}
	for _, id := range ids {
		p, ok := byID[id]
		if !ok || seen[id] {
			return nil, errors.New("Choose WL content files from the collected grid")
		}
		seen[id] = true
		if p.Error != "" && !(p.ChecksumError && p.AllowChecksum) && (len(allowUnsupported) == 0 || !allowUnsupported[0]) {
			return nil, errors.New(p.FileName + ": " + p.Error)
		}
		f, e := os.Lstat(p.Path)
		if e != nil || !f.Mode().IsRegular() || f.Size() != p.Size {
			return nil, errors.New(p.FileName + " has moved or changed. Add the archive again")
		}
		if verify {
			hash, err := fileHashContext(ctx, p.Path, nil)
			if err != nil {
				return nil, err
			}
			if hash != p.Hash {
				return nil, errors.New(p.FileName + " has changed. Its saved copy was retained; add a fresh archive again")
			}
		}
		out = append(out, PackageSource{Path: p.Path, Name: p.FileName, StoredID: p.ID, AllowChecksum: p.AllowChecksum, InstallName: p.InstallName, FolderSuffix: p.FolderSuffix, Labels: p.Labels})
	}
	return out, nil
}
func (s *Studio) revealStoredPackage(id string) error {
	s.packageMu.Lock()
	p := s.packageFolder()
	if id != "" {
		p = ""
		for _, item := range s.packageBook.Items {
			if item.ID == id {
				p = filepath.Dir(item.Path)
				break
			}
		}
	}
	s.packageMu.Unlock()
	if p == "" {
		return errors.New("This WL content file is no longer in Added content")
	}
	if e := os.MkdirAll(p, 0700); e != nil {
		return e
	}
	return reveal(p)
}

func (s *Studio) startPackageMove(ids []string) (Job, error) {
	if !s.packageOp.TryLock() {
		return Job{}, errors.New("Finish the current task first")
	}
	sources, e := s.storedPackageSources(ids, true)
	if e != nil {
		s.packageOp.Unlock()
		return Job{}, e
	}
	s.packageMu.Lock()
	folder := s.packageFolder()
	s.packageMu.Unlock()
	j, e := s.startInstallJob("packagemove", func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		defer s.packageOp.Unlock()
		moved := 0
		warnings := []string{}
		if e := os.MkdirAll(folder, 0700); e != nil {
			return nil, e
		}
		for i, source := range sources {
			if strings.EqualFold(filepath.Dir(source.Path), folder) {
				continue
			}
			if e := progress(i, len(sources), "Moving archive: "+source.Name); e != nil {
				return nil, e
			}
			tmp := filepath.Join(folder, ".wlstudio-package-"+uid()+".upload")
			hash, size, e := copyInstallFile(ctx, source.Path, tmp, func(n int64) error {
				return progress(i, len(sources), fmt.Sprintf("Moving %s: %d MB copied", source.Name, n>>20))
			})
			if e != nil {
				return nil, e
			}
			s.packageMu.Lock()
			index := -1
			for k, p := range s.packageBook.Items {
				if p.ID == source.StoredID {
					index = k
					break
				}
			}
			if index < 0 || s.packageBook.Items[index].Hash != hash || s.packageBook.Items[index].Size != size {
				s.packageMu.Unlock()
				os.Remove(tmp)
				return nil, errors.New(source.Name + " changed. Its original archive was kept")
			}
			old := s.packageBook.Items[index]
			dest, e := freeArchivePath(folder, source.Name)
			if e == nil {
				e = renameDirectoryNoReplace(tmp, dest)
			}
			if e == nil {
				s.packageBook.Items[index].Path = dest
				if e = s.savePackageBook(); e != nil {
					s.packageBook.Items[index] = old
					os.Remove(dest)
				}
			}
			s.packageMu.Unlock()
			os.Remove(tmp)
			if e != nil {
				return nil, e
			}
			// Persist the verified new copy before removing the old one.
			if h, e := fileHashContext(ctx, source.Path, nil); e != nil || h != hash {
				warnings = append(warnings, source.Name+": the old copy was kept because it changed or the task was cancelled")
			} else if e = os.Remove(source.Path); e != nil {
				warnings = append(warnings, source.Name+": the old copy could not be removed")
			}
			moved++
		}
		return map[string]any{"moved": moved, "warnings": warnings}, nil
	})
	if e != nil {
		s.packageOp.Unlock()
	}
	return j, e
}
func (s *Studio) startPackageRemove(ids []string, deleteArchive bool) (Job, error) {
	if len(ids) == 0 {
		return Job{}, errors.New("Select at least one WL content file")
	}
	if !s.packageOp.TryLock() {
		return Job{}, errors.New("Finish the current task first")
	}
	j, e := s.startInstallJob("packageremove", func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		defer s.packageOp.Unlock()
		removed := 0
		for i, id := range ids {
			s.packageMu.Lock()
			var p StoredPackage
			for _, row := range s.packageBook.Items {
				if row.ID == id {
					p = row
					break
				}
			}
			s.packageMu.Unlock()
			if p.ID == "" {
				continue
			}
			if e := progress(i, len(ids), "Removing package: "+p.FileName); e != nil {
				return nil, e
			}
			if deleteArchive {
				info, e := os.Lstat(p.Path)
				if e == nil {
					if !info.Mode().IsRegular() {
						return nil, errors.New("Linked files cannot be deleted")
					}
					h, e := fileHashContext(ctx, p.Path, nil)
					if e != nil {
						return nil, e
					}
					if h != p.Hash {
						return nil, errors.New(p.FileName + " changed. Remove it from the grid without deleting its file")
					}
					if e = os.Remove(p.Path); e != nil {
						return nil, e
					}
				} else if !os.IsNotExist(e) {
					return nil, e
				}
			}
			s.packageMu.Lock()
			old := s.packageBook.Items
			out := []StoredPackage{}
			for _, row := range old {
				if row.ID != id {
					out = append(out, row)
				}
			}
			s.packageBook.Items = out
			e := s.savePackageBook()
			if e != nil {
				s.packageBook.Items = old
			}
			s.packageMu.Unlock()
			if e != nil {
				return nil, e
			}
			os.Remove(filepath.Join(s.dir, "package-previews", id+".png"))
			removed++
		}
		return map[string]any{"removed": removed}, nil
	})
	if e != nil {
		s.packageOp.Unlock()
	}
	return j, e
}
func (s *Studio) recordPackageInstallation(p Plan, undone bool) error {
	s.packageMu.Lock()
	defer s.packageMu.Unlock()
	old := append([]StoredPackage{}, s.packageBook.Items...)
	changed := false
	installed := make(map[string]bool, len(p.Install.Packages))
	for _, pkg := range p.Install.Packages {
		installed[pkg.StoredID] = true
	}
	for i := range s.packageBook.Items {
		row := &s.packageBook.Items[i]
		if undone {
			if row.InstallRecord == p.ID {
				row.InstallRecord, row.InstalledRoot, row.InstalledAt = "", "", ""
				changed = true
			}
		} else if installed[row.ID] {
			row.InstallRecord, row.InstalledRoot, row.InstalledAt = p.ID, p.Install.Root, p.At
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if e := s.savePackageBook(); e != nil {
		s.packageBook.Items = old
		return e
	}
	return nil
}
