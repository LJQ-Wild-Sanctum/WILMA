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
	"time"
)

// The inbox is independent of the game index. A normal queued file is only a
// reference. Owned files are browser-uploaded copies in incoming-media.
type IncomingFile struct {
	Source        string `json:"source,omitempty"`
	SourceRelease string `json:"sourceRelease,omitempty"`
	SourceURL     string `json:"sourceURL,omitempty"`
	ID            string `json:"id"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Size          int64  `json:"size"`
	Stamp         int64  `json:"stamp,string"`
	Modified      int64  `json:"modified"`
	Added         string `json:"added,omitempty"`
	Owned         bool   `json:"owned,omitempty"`
	Available     bool   `json:"available"`
	ImportedRoot  string `json:"importedRoot,omitempty"`
	ImportedPath  string `json:"importedPath,omitempty"`
	ImportedStamp int64  `json:"importedStamp,omitempty,string"`
	ImportedSize  int64  `json:"importedSize,omitempty"`
	ImportID      string `json:"importId,omitempty"`
	ImportedAt    string `json:"importedAt,omitempty"`
}
type InboxBook struct {
	Defaults  MediaImportRequest `json:"defaults"`
	Folder    string             `json:"folder"`
	Recursive bool               `json:"recursive"`
	Items     []IncomingFile     `json:"items"`
}
type InboxListing struct {
	Defaults  MediaImportRequest `json:"defaults"`
	Folder    string             `json:"folder"`
	Recursive bool               `json:"recursive"`
	Items     []IncomingFile     `json:"items"`
	Total     int                `json:"total"`
	Matched   int                `json:"matched"`
	Offset    int                `json:"offset"`
	Limit     int                `json:"limit"`
	Warning   string             `json:"warning,omitempty"`
}

func incomingKind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if imageExt(ext) {
		return "image"
	}
	if videoExt(ext) {
		return "video"
	}
	if archiveNameValid(name) {
		return "package"
	}
	return ""
}
func (s *Studio) loadInbox() error {
	s.inboxBook.Items = []IncomingFile{}
	s.inboxFiles = map[string]IncomingFile{}
	s.mediaImports = map[string]MediaImportPreview{}
	b, e := os.ReadFile(filepath.Join(s.dir, "inbox.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &s.inboxBook); e != nil {
		return fmt.Errorf("Unable to read the Downloads inbox: %w", e)
	}
	if s.inboxBook.Items == nil {
		s.inboxBook.Items = []IncomingFile{}
	}
	return nil
}
func (s *Studio) saveInboxLocked() error {
	return atomicJSON(filepath.Join(s.dir, "inbox.json"), s.inboxBook)
}

// Caller holds s.mu. Inbox operations never hold inboxMu while taking s.mu.
func (s *Studio) checkInboxTargetLocked(path string) error {
	s.inboxMu.Lock()
	incoming := s.inboxBook.Folder
	s.inboxMu.Unlock()
	if incoming != "" && (pathInside(incoming, path) || pathInside(path, incoming)) {
		return errors.New("Keep connected libraries separate from the Downloads inbox folder")
	}
	s.packageMu.Lock()
	storage := s.packageFolder()
	s.packageMu.Unlock()
	if pathInside(storage, path) || pathInside(path, storage) {
		return errors.New("Keep connected libraries separate from content storage")
	}
	return nil
}
func canonicalFolder(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("Choose an absolute folder path")
	}
	p, e := filepath.EvalSymlinks(filepath.Clean(path))
	if e != nil {
		return "", errors.New("This folder is unavailable. Reconnect its drive or choose another folder")
	}
	i, e := os.Stat(p)
	if e != nil || !i.IsDir() {
		return "", errors.New("Choose an existing folder")
	}
	return p, nil
}
func (s *Studio) inboxProtected(path string, owned bool) error {
	s.mu.Lock()
	cfg := s.config
	libs := append([]MediaLibrary{}, cfg.MediaLibraries...)
	s.mu.Unlock()
	s.packageMu.Lock()
	storage := s.packageFolder()
	s.packageMu.Unlock()
	roots := []string{cfg.Library, cfg.Media, storage, s.dir}
	for _, l := range libs {
		roots = append(roots, l.Path)
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		if resolved, e := filepath.EvalSymlinks(root); e == nil {
			root = resolved
		}
		if owned && strings.EqualFold(root, s.dir) && pathInside(filepath.Join(s.dir, "incoming-media"), path) {
			continue
		}
		if pathInside(root, path) {
			return errors.New("Choose incoming downloads outside game folders, Media libraries, content storage and WILMA's profile")
		}
	}
	return nil
}
func (s *Studio) setInboxFolder(path string, recursive bool) error {
	path = strings.TrimSpace(path)
	if path != "" {
		p, e := canonicalFolder(path)
		if e != nil {
			return e
		}
		path = p
		if e = checkGameOverlap(path, false); e != nil {
			return e
		}
		if e = s.inboxProtected(path, false); e != nil {
			return e
		}
		s.mu.Lock()
		roots := []string{s.config.Library, s.config.Media, s.dir}
		for _, l := range s.config.MediaLibraries {
			roots = append(roots, l.Path)
		}
		s.mu.Unlock()
		s.packageMu.Lock()
		roots = append(roots, s.packageFolder())
		s.packageMu.Unlock()
		for _, r := range roots {
			if r != "" && pathInside(path, r) {
				return errors.New("Choose a Downloads folder that does not contain a connected library, content storage or the app profile")
			}
		}
	}
	s.inboxMu.Lock()
	defer s.inboxMu.Unlock()
	old := s.inboxBook
	s.inboxBook.Folder = path
	s.inboxBook.Recursive = recursive
	if e := s.saveInboxLocked(); e != nil {
		s.inboxBook = old
		return e
	}
	s.inboxFiles = map[string]IncomingFile{}
	return nil
}
func (s *Studio) incomingAt(path string, owned bool) (IncomingFile, error) {
	var f IncomingFile
	if !filepath.IsAbs(path) {
		return f, errors.New("Choose an absolute file path")
	}
	p, e := filepath.EvalSymlinks(filepath.Clean(path))
	if e != nil {
		return f, errors.New("This incoming file is no longer available")
	}
	// Reject file links as well as linked directories introduced after listing.
	if !strings.EqualFold(p, filepath.Clean(path)) {
		return f, errors.New("Linked incoming files and folders are not supported")
	}
	i, e := os.Lstat(p)
	if e != nil || !i.Mode().IsRegular() {
		return f, errors.New("Choose a regular file")
	}
	if e = s.inboxProtected(p, owned); e != nil {
		return f, e
	}
	k := incomingKind(p)
	if k == "" {
		return f, errors.New("Supported files: .wlsave, .zip, PNG, JPG, GIF, WebP, BMP, MP4, WebM, MOV, M4V, MKV and AVI")
	}
	if i.Size() == 0 {
		return f, errors.New("This file is empty or is still downloading")
	}
	f = IncomingFile{ID: "incoming-" + mediaRootKey(strings.ToLower(p)), Path: p, Name: filepath.Base(p), Kind: k, Size: i.Size(), Stamp: i.ModTime().UnixNano(), Modified: i.ModTime().UnixMilli(), Available: true, Owned: owned, Added: time.Now().UTC().Format(time.RFC3339Nano)}
	return f, nil
}
func (s *Studio) queueIncoming(path string, owned bool) (IncomingFile, error) {
	f, e := s.incomingAt(path, owned)
	if e != nil {
		return f, e
	}
	if f.Kind == "package" {
		return f, errors.New("Choose a folder in content storage for WL content files")
	}
	s.inboxMu.Lock()
	defer s.inboxMu.Unlock()
	old := append([]IncomingFile{}, s.inboxBook.Items...)
	for i, v := range s.inboxBook.Items {
		if strings.EqualFold(v.Path, f.Path) {
			f.ID = v.ID
			f.Added = v.Added
			if v.Size == f.Size && v.Stamp == f.Stamp {
				f = v
				f.Available = true
			}
			s.inboxBook.Items[i] = f
			if e = s.saveInboxLocked(); e != nil {
				s.inboxBook.Items = old
				return f, e
			}
			s.inboxFiles[f.ID] = f
			return f, nil
		}
	}
	s.inboxBook.Items = append(s.inboxBook.Items, f)
	if e = s.saveInboxLocked(); e != nil {
		s.inboxBook.Items = old
		return f, e
	}
	s.inboxFiles[f.ID] = f
	return f, nil
}
func (s *Studio) inboxList(ctx context.Context, view, kind, query string, offset, limit int) (InboxListing, error) {
	s.inboxMu.Lock()
	book := s.inboxBook
	book.Items = append([]IncomingFile{}, book.Items...)
	s.inboxMu.Unlock()
	result := InboxListing{Defaults: book.Defaults, Folder: book.Folder, Recursive: book.Recursive, Items: []IncomingFile{}, Offset: max(0, offset), Limit: limit}
	all := []IncomingFile{}
	byPath := map[string]IncomingFile{}
	for _, v := range book.Items {
		byPath[strings.ToLower(v.Path)] = v
	}
	if view == "downloads" && book.Folder != "" {
		root, e := canonicalFolder(book.Folder)
		if e != nil {
			result.Warning = e.Error()
			return result, nil
		}
		if !strings.EqualFold(root, book.Folder) {
			return result, errors.New("The Downloads location changed. Choose the folder again")
		}
		if e = s.inboxProtected(root, false); e != nil {
			return result, e
		}
		visited := 0
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			visited++
			if visited > 100000 {
				return errors.New("Showing the first 100,000 directory entries. Choose a smaller Downloads folder or turn off Include subfolders")
			}
			if walkErr != nil {
				if p == root {
					return walkErr
				}
				result.Warning = "Some Downloads folders could not be read"
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				if p != root && (!book.Recursive || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") || incomingKind(d.Name()) == "" {
				return nil
			}
			i, e := d.Info()
			if e != nil || !i.Mode().IsRegular() || i.Size() == 0 {
				return nil
			}
			f := IncomingFile{ID: "download-" + mediaRootKey(strings.ToLower(p)), Path: p, Name: d.Name(), Kind: incomingKind(p), Size: i.Size(), Stamp: i.ModTime().UnixNano(), Modified: i.ModTime().UnixMilli(), Available: true}
			if v, ok := byPath[strings.ToLower(p)]; ok {
				if v.Stamp == f.Stamp && v.Size == f.Size {
					f.ImportedRoot = v.ImportedRoot
					f.ImportedPath = v.ImportedPath
					f.ImportedStamp = v.ImportedStamp
					f.ImportedSize = v.ImportedSize
					f.ImportedAt = v.ImportedAt
					f.ImportID = v.ImportID
				}
			}
			all = append(all, f)
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			result.Warning = err.Error()
		}
	} else if view != "downloads" {
		for _, f := range book.Items {
			i, e := os.Lstat(f.Path)
			f.Available = e == nil && i.Mode().IsRegular() && i.Size() == f.Size && i.ModTime().UnixNano() == f.Stamp
			all = append(all, f)
		}
	}
	for i := range all {
		f := &all[i]
		if f.ImportedAt != "" {
			d, e := os.Lstat(filepath.Join(f.ImportedRoot, filepath.FromSlash(f.ImportedPath)))
			if e != nil || !d.Mode().IsRegular() || d.Size() != f.ImportedSize || d.ModTime().UnixNano() != f.ImportedStamp {
				f.ImportedAt = ""
				f.ImportID = ""
			}
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Modified == all[j].Modified {
			return all[i].Path < all[j].Path
		}
		return all[i].Modified > all[j].Modified
	})
	s.inboxMu.Lock()
	for _, f := range all {
		s.inboxFiles[f.ID] = f
	}
	s.inboxMu.Unlock()
	result.Total = len(all)
	// Reuse the sorted buffer while filtering large Downloads folders.
	matched := all[:0]
	query = strings.ToLower(query)
	for _, f := range all {
		if kind != "" && kind != "all" && f.Kind != kind && !(kind == "media" && (f.Kind == "image" || f.Kind == "video")) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(f.Name+" "+f.Path), query) {
			continue
		}
		matched = append(matched, f)
	}
	result.Matched = len(matched)
	// The HTTP API maps an explicit limit=all to zero. Downloads are
	// discovered separately and may outnumber every entry in the local queue.
	if limit == 0 {
		result.Limit = max(1, result.Matched)
	} else {
		result.Limit = max(1, limit)
	}
	start := min(result.Offset, len(matched))
	result.Items = matched[start : start+min(result.Limit, len(matched)-start)]
	return result, nil
}
func (s *Studio) queueIncomingFiles(paths []string) (map[string]any, error) {
	if len(paths) == 0 {
		return nil, errors.New("Add at least one image or video")
	}
	files := []IncomingFile{}
	warnings := []string{}
	for _, path := range paths {
		f, e := s.incomingAt(path, false)
		if e != nil {
			warnings = append(warnings, filepath.Base(path)+": "+e.Error())
			continue
		}
		if f.Kind == "package" {
			warnings = append(warnings, "Collect packages through Package storage")
			continue
		}
		files = append(files, f)
	}
	s.inboxMu.Lock()
	defer s.inboxMu.Unlock()
	old := append([]IncomingFile{}, s.inboxBook.Items...)
	indexes := map[string]int{}
	for i, v := range old {
		indexes[strings.ToLower(v.Path)] = i
	}
	ids := []string{}
	for _, f := range files {
		if i, ok := indexes[strings.ToLower(f.Path)]; ok {
			v := s.inboxBook.Items[i]
			f.ID = v.ID
			f.Added = v.Added
			if v.Size == f.Size && v.Stamp == f.Stamp {
				f = v
				f.Available = true
			}
			s.inboxBook.Items[i] = f
		} else {
			indexes[strings.ToLower(f.Path)] = len(s.inboxBook.Items)
			s.inboxBook.Items = append(s.inboxBook.Items, f)
		}
		ids = append(ids, f.ID)
		s.inboxFiles[f.ID] = f
	}
	if e := s.saveInboxLocked(); e != nil {
		s.inboxBook.Items = old
		return nil, e
	}
	return map[string]any{"ids": ids, "warnings": warnings}, nil
}
func (s *Studio) resolveIncoming(id string) (IncomingFile, error) {
	s.inboxMu.Lock()
	f, ok := s.inboxFiles[id]
	if !ok {
		for _, v := range s.inboxBook.Items {
			if v.ID == id {
				f = v
				ok = true
				break
			}
		}
	}
	s.inboxMu.Unlock()
	if !ok {
		return f, errors.New("Refresh the inbox and choose the file again")
	}
	now, e := s.incomingAt(f.Path, f.Owned)
	if e != nil {
		return f, e
	}
	if now.Size != f.Size || now.Stamp != f.Stamp {
		return f, errors.New("This incoming file changed. Refresh the inbox before continuing")
	}
	return f, nil
}
func (s *Studio) forgetIncoming(ids []string, deleteCopies bool) error {
	s.inboxMu.Lock()
	defer s.inboxMu.Unlock()
	if len(ids) == 0 {
		return errors.New("Choose at least one incoming file")
	}
	chosen := map[string]bool{}
	for _, id := range ids {
		chosen[id] = true
	}
	old := s.inboxBook.Items
	next := []IncomingFile{}
	for _, f := range old {
		if !chosen[f.ID] {
			next = append(next, f)
		} else if f.Owned {
			if _, e := os.Lstat(f.Path); os.IsNotExist(e) {
				continue
			}
			if !deleteCopies {
				return errors.New("Confirm removal of WILMA's uploaded copies; your Explorer originals are unaffected")
			}
			if !pathInside(filepath.Join(s.dir, "incoming-media"), f.Path) {
				return errors.New("An uploaded copy has an invalid storage location")
			}
			if e := unchangedIncoming(f); e != nil {
				return e
			}
		}
	}
	for _, f := range old {
		if chosen[f.ID] && f.Owned && deleteCopies {
			if e := os.Remove(f.Path); e != nil && !os.IsNotExist(e) {
				return e
			}
			_ = os.Remove(filepath.Dir(f.Path))
		}
	}
	s.inboxBook.Items = next
	if e := s.saveInboxLocked(); e != nil {
		s.inboxBook.Items = old
		return e
	}
	for id := range chosen {
		delete(s.inboxFiles, id)
	}
	return nil
}
