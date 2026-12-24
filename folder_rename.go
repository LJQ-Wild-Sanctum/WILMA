package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

type FolderChange struct {
	Kind     string `json:"kind"`
	Root     string `json:"root"`
	From     string `json:"from"`
	To       string `json:"to"`
	Manifest string `json:"manifest"`
	// The move preview is valid only for this scan and this exact parent.
	// Undo after a restart still uses the persisted manifest and checksums.
	generation        string
	destinationParent os.FileInfo
}
type folderEntry struct {
	Path      string
	Directory bool
	Size      int64
	Modified  int64
}

// Only player-created descendants of the fixed game roots are editable.
func editableFolder(kind, rel string) bool {
	if rel == "" || filepath.ToSlash(filepath.Clean(rel)) != rel || strings.Contains(rel, "\\") {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if validName(part) != nil {
			return false
		}
	}
	switch kind {
	case "collections":
		return strings.HasPrefix(rel, "Collections/")
	case "scenes":
		parts := strings.Split(rel, "/")
		return len(parts) > 2 && parts[0] == "MySaves" && supportedSceneWorld(parts[1])
	case "media":
		return rel != "." && !filepath.IsAbs(rel)
	}
	return false
}
func folderLocation(root, rel string) (string, error) {
	p, e := safe(root, rel)
	if e != nil {
		return "", e
	}
	current := root
	for _, part := range strings.Split(rel, "/") {
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "", e
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", errors.New("Folder links and non-directory paths cannot be renamed")
		}
	}
	return p, nil
}
func folderManifest(ctx context.Context, root, rel string) ([]folderEntry, string, error) {
	base, e := folderLocation(root, rel)
	if e != nil {
		return nil, "", e
	}
	entries := []folderEntry{}
	e = filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if walkErr != nil {
			return walkErr
		}
		info, e := os.Lstat(path)
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return errors.New("This folder contains a link or special file. The operation was blocked")
		}
		child, e := filepath.Rel(base, path)
		if e != nil {
			return e
		}
		if len(entries) >= 100000 {
			return errors.New("This folder contains over 100,000 entries. Choose a smaller subfolder")
		}
		entry := folderEntry{Path: filepath.ToSlash(child), Directory: info.IsDir()}
		if !info.IsDir() {
			entry.Size = info.Size()
			entry.Modified = info.ModTime().UnixNano()
		}
		entries = append(entries, entry)
		return nil
	})
	if e != nil {
		return nil, "", e
	}
	b, e := json.Marshal(entries)
	if e != nil {
		return nil, "", e
	}
	h := sha256.Sum256(b)
	return entries, hex.EncodeToString(h[:]), nil
}
func folderMetadata(cfg Config, kind, root, rel string) (map[string]Meta, map[string]string) {
	metadata := map[string]Meta{}
	covers := map[string]string{}
	prefix := strings.ToLower(root) + "|" + kind + ":" + rel + "/"
	for k, v := range cfg.Metadata {
		if strings.HasPrefix(k, prefix) {
			metadata[k] = v
		}
	}
	cover := strings.ToLower(root) + "|folder:" + rel
	for k, v := range cfg.Covers {
		if k == cover || strings.HasPrefix(k, cover+"/") {
			covers[k] = v
		}
	}
	return metadata, covers
}

// On Windows, Lstat may defer resolving the file ID until SameFile is called.
// Capture the ID through an open handle so we compare against the reviewed
// folder even if another directory takes its place before confirmation.
func folderParentSnapshot(dest string) (os.FileInfo, error) {
	parent, err := os.Open(filepath.Dir(dest))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return parent.Stat()
}

func (s *Studio) folderRenameContext(ctx context.Context, kind, from, name string, progress func(int, int, string) error) (Plan, error) {
	return s.folderChangeContext(ctx, kind, from, name, "folderrename", progress)
}
func (s *Studio) folderChangeContext(ctx context.Context, kind, from, name, action string, progress func(int, int, string) error) (Plan, error) {
	if !editableFolder(kind, from) {
		return Plan{}, errors.New("Only player-created subfolders can be changed. Game root folders are protected")
	}
	id := uid()
	to := filepath.ToSlash(filepath.Join(filepath.Dir(from), name))
	if action == "folderrename" {
		if e := validName(name); e != nil {
			return Plan{}, e
		}
	}
	if action == "foldermove" {
		to = filepath.ToSlash(filepath.Join(name, filepath.Base(from)))
	}
	if action == "foldertrash" {
		to = ".wlstudio-recovery/folders/" + id
	}
	if action != "foldertrash" && (!editableFolder(kind, to) || strings.EqualFold(from, to) || strings.HasPrefix(strings.ToLower(to), strings.ToLower(from)+"/")) {
		return Plan{}, errors.New("Choose a different destination outside the source folder")
	}
	if kind == "scenes" && action == "foldermove" && strings.Split(from, "/")[1] != strings.Split(to, "/")[1] {
		return Plan{}, errors.New("Keep scene folders inside their original map")
	}
	s.mu.Lock()
	if s.scan.Running || s.scan.Cancelled {
		s.mu.Unlock()
		return Plan{}, errors.New("Finish indexing first")
	}
	found, target := false, false
	for _, f := range s.scan.Folders[kind] {
		if f == name {
			target = true
		}
		if f == from {
			found = true
		}
	}
	if action == "foldermove" && !target {
		s.mu.Unlock()
		return Plan{}, errors.New("Choose an indexed destination folder")
	}
	if !found {
		s.mu.Unlock()
		return Plan{}, errors.New("Choose an indexed player-created folder")
	}
	root, at := s.root(kind), s.scan.At
	before, covers := folderMetadata(s.config, kind, root, from)
	ids := []string{}
	for _, it := range s.scan.Items {
		if it.Kind == kind && strings.HasPrefix(it.Path, from+"/") {
			ids = append(ids, it.ID)
		}
	}
	s.mu.Unlock()
	dest, e := folderLocation(root, to)
	if e != nil {
		return Plan{}, e
	}
	if existsFold(dest) {
		return Plan{}, errors.New("That folder name is already used. Choose another name")
	}
	var parent os.FileInfo
	if action == "foldermove" {
		parent, e = folderParentSnapshot(dest)
		if e != nil || !parent.IsDir() {
			return Plan{}, errors.New("Destination folder changed. Refresh your library and try again")
		}
	}
	entries, manifest, e := folderManifest(ctx, root, from)
	if e != nil {
		return Plan{}, e
	}
	p := Plan{ID: id, Action: action, Status: "planned", At: time.Now().Format(time.RFC3339Nano), Items: ids, Steps: []Step{}, MetaBefore: before, MetaAfter: map[string]Meta{}, CoversBefore: covers, CoversAfter: map[string]string{}, FolderMove: &FolderChange{Kind: kind, Root: root, From: from, To: to, Manifest: manifest, generation: at, destinationParent: parent}}
	for k, v := range before {
		prefix := strings.ToLower(root) + "|" + kind + ":"
		p.MetaAfter[prefix+to+strings.TrimPrefix(k, prefix+from)] = v
	}
	for k, v := range covers {
		prefix := strings.ToLower(root) + "|folder:"
		p.CoversAfter[prefix+to+strings.TrimPrefix(k, prefix+from)] = v
	}
	if action == "foldertrash" {
		p.MetaAfter = map[string]Meta{}
		p.CoversAfter = map[string]string{}
	}
	files := 0
	for _, entry := range entries {
		if !entry.Directory {
			files++
		}
	}
	done := 0
	for _, entry := range entries {
		if entry.Directory {
			continue
		}
		src := filepath.Join(root, filepath.FromSlash(from), filepath.FromSlash(entry.Path))
		dst := filepath.Join(root, filepath.FromSlash(to), filepath.FromSlash(entry.Path))
		label := "Checking folder file: " + entry.Path
		if progress != nil {
			if e = progress(done, files, label); e != nil {
				return Plan{}, e
			}
		}
		last := time.Now()
		h, e := hashContextProgress(ctx, src, func(n int64) error {
			if progress != nil && (time.Since(last) >= 100*time.Millisecond || n >= entry.Size) {
				last = time.Now()
				return progress(done, files, fmt.Sprintf("%s · %.1f / %.1f MB", label, float64(n)/(1<<20), float64(entry.Size)/(1<<20)))
			}
			return ctx.Err()
		})
		if e != nil {
			return Plan{}, e
		}
		p.Steps = append(p.Steps, Step{Source: src, Dest: dst, Hash: h, Size: entry.Size, SourceRoot: root, DestRoot: root})
		done++
	}
	_, after, e := folderManifest(ctx, root, from)
	if e != nil || after != manifest {
		return Plan{}, errors.New("Folder contents changed during preview. Review the folder again")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return Plan{}, e
	}
	current, currentCovers := folderMetadata(s.config, kind, root, from)
	if s.scan.Running || s.scan.At != at || s.root(kind) != root || !reflect.DeepEqual(before, current) || !reflect.DeepEqual(covers, currentCovers) {
		return Plan{}, errors.New("The folder or its labels changed. Review the folder again")
	}
	s.plans[p.ID] = p
	return p, nil
}
func validateFolderPlan(p Plan, atDestination bool) error {
	f := p.FolderMove
	if f == nil || (p.Action != "folderrename" && p.Action != "foldermove" && p.Action != "foldertrash") || f.Root == "" || len(f.Manifest) != 64 || !editableFolder(f.Kind, f.From) || (p.Action != "foldertrash" && !editableFolder(f.Kind, f.To)) || (p.Action == "folderrename" && filepath.Dir(f.From) != filepath.Dir(f.To)) || (p.Action == "foldertrash" && f.To != ".wlstudio-recovery/folders/"+p.ID) || strings.EqualFold(f.From, f.To) {
		return errors.New("Invalid folder rename record")
	}
	if p.Action == "foldermove" && (filepath.Base(f.From) != filepath.Base(f.To) || strings.HasPrefix(strings.ToLower(f.To), strings.ToLower(f.From)+"/") || f.Kind == "scenes" && strings.Split(f.From, "/")[1] != strings.Split(f.To, "/")[1]) {
		return errors.New("Invalid folder move destination")
	}
	source, e := folderLocation(f.Root, f.From)
	if e != nil {
		return e
	}
	dest, e := folderLocation(f.Root, f.To)
	if e != nil {
		return e
	}
	rel := f.From
	if atDestination {
		rel = f.To
	}
	entries, h, e := folderManifest(context.Background(), f.Root, rel)
	if e != nil || h != f.Manifest {
		return errors.New("Folder contents changed. The operation was blocked to preserve them")
	}
	count := 0
	for _, entry := range entries {
		if !entry.Directory {
			count++
		}
	}
	if count != len(p.Steps) {
		return errors.New("Folder file list changed")
	}
	seen := map[string]bool{}
	for _, st := range p.Steps {
		child, e := filepath.Rel(source, st.Source)
		if e != nil || child == ".." || strings.HasPrefix(child, ".."+string(os.PathSeparator)) || st.Dest != filepath.Join(dest, child) || st.SourceRoot != f.Root || st.DestRoot != f.Root || seen[child] {
			return errors.New("Invalid folder file boundary")
		}
		seen[child] = true
		if e = checkStep(st); e != nil {
			return e
		}
		path := st.Source
		if atDestination {
			path = st.Dest
		}
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() {
			return errors.New("A folder file was replaced by a link or directory")
		}
		hash, e := fileHash(path)
		if e != nil || hash != st.Hash {
			return errors.New("A folder file changed. The operation was blocked to preserve it")
		}
	}
	return nil
}
func rollbackFolderRename(p Plan) error {
	f := p.FolderMove
	if f == nil {
		return errors.New("Missing folder rename record")
	}
	source, e := folderLocation(f.Root, f.From)
	if e != nil {
		return e
	}
	dest, e := folderLocation(f.Root, f.To)
	if e != nil {
		return e
	}
	if !existsFold(dest) {
		return validateFolderPlan(p, false)
	}
	if existsFold(source) {
		return errors.New("Original folder name is occupied; both folders were retained")
	}
	if e = validateFolderPlan(p, true); e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(source), 0700); e != nil {
		return e
	}
	if _, e = folderLocation(f.Root, f.From); e != nil {
		return e
	}
	return renameDirectoryNoReplace(dest, source)
}
func restoreFolderCovers(cfg *Config, p Plan) {
	if p.FolderMove == nil {
		return
	}
	for k := range p.CoversAfter {
		delete(cfg.Covers, k)
	}
	for k, v := range p.CoversBefore {
		cfg.Covers[k] = v
	}
}
func (s *Studio) updateRenamedFolder(p Plan, reverse bool) {
	if p.Action == "foldertrash" {
		s.beginScanLocked(s.config, false)
		return
	}

	f := p.FolderMove
	from, to := f.From, f.To
	if reverse {
		from, to = to, from
		steps := make([]Step, len(p.Steps))
		for i, st := range p.Steps {
			st.Source, st.Dest = st.Dest, st.Source
			steps[i] = st
		}
		p.Steps = steps
		ids := []string{}
		for _, it := range s.scan.Items {
			if it.Kind == f.Kind && strings.HasPrefix(it.Path, from+"/") {
				ids = append(ids, it.ID)
			}
		}
		p.Items = ids
	}
	folders := s.scan.Folders[f.Kind]
	for i, rel := range folders {
		if rel == from || strings.HasPrefix(rel, from+"/") {
			folders[i] = to + strings.TrimPrefix(rel, from)
		}
	}
	s.updateMovedItems(p)
}

// Caller holds s.mu. The subtree itself is renamed atomically, including empty
// folders and files the library does not display; no file contents are rewritten.
func (s *Studio) commitFolderRename(p Plan) (Plan, error) {
	f := p.FolderMove
	if s.root(f.Kind) != f.Root {
		return p, errors.New("Connected folder changed. Review again")
	}
	if f.generation != s.scan.At || s.scan.Cancelled {
		return p, errors.New("The library changed. Review the folder again")
	}
	current, covers := folderMetadata(s.config, f.Kind, f.Root, f.From)
	if !reflect.DeepEqual(current, p.MetaBefore) || !reflect.DeepEqual(covers, p.CoversBefore) {
		return p, errors.New("Folder labels changed. Review again")
	}
	if e := validateFolderPlan(p, false); e != nil {
		return p, e
	}
	source, e := folderLocation(f.Root, f.From)
	if e != nil {
		return p, e
	}
	dest, e := folderLocation(f.Root, f.To)
	if e != nil {
		return p, e
	}
	if existsFold(dest) {
		return p, errors.New("Folder destination is now occupied. Choose another name")
	}
	if p.Action == "foldermove" {
		parent, err := folderParentSnapshot(dest)
		if err != nil || f.destinationParent == nil || !os.SameFile(parent, f.destinationParent) {
			return p, errors.New("The destination folder changed. Refresh and review the move again")
		}
	}
	if p.Action != "foldertrash" {
		metadata, covers := folderMetadata(s.config, f.Kind, f.Root, f.To)
		if len(metadata) != 0 || len(covers) != 0 {
			return p, errors.New("That destination already has saved labels or covers. Choose a different location")
		}
	}
	p.Status = "applying"
	if e = s.journal(p); e != nil {
		return p, e
	}
	if p.Action == "foldertrash" {
		if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			return p, e
		}
	}
	if e = renameDirectoryNoReplace(source, dest); e != nil {
		p.Status = "rolled back"
		p.Error = e.Error()
		s.journal(p)
		return p, e
	}
	for k := range p.MetaBefore {
		delete(s.config.Metadata, k)
	}
	for k, v := range p.MetaAfter {
		s.config.Metadata[k] = v
	}
	for k := range p.CoversBefore {
		delete(s.config.Covers, k)
	}
	for k, v := range p.CoversAfter {
		s.config.Covers[k] = v
	}
	if e = s.save(); e != nil {
		for k := range p.MetaAfter {
			delete(s.config.Metadata, k)
		}
		for k, v := range p.MetaBefore {
			s.config.Metadata[k] = v
		}
		restoreFolderCovers(&s.config, p)
		re := rollbackFolderRename(p)
		p.Status = "rolled back"
		if re != nil {
			p.Status = "recovery required"
			e = fmt.Errorf("%v; recovery: %v", e, re)
		}
		p.Error = e.Error()
		s.journal(p)
		return p, e
	}
	p.Status = "complete"
	if e = s.journal(p); e != nil {
		return p, e
	}
	s.updateRenamedFolder(p, false)
	return p, nil
}
func (s *Studio) undoFolderRename(p Plan) error {
	f := p.FolderMove
	if s.root(f.Kind) != f.Root {
		return errors.New("Reconnect the original library before undoing this folder change")
	}
	current, covers := folderMetadata(s.config, f.Kind, f.Root, f.To)
	if p.MetaAfter == nil {
		p.MetaAfter = map[string]Meta{}
	}
	if p.CoversAfter == nil {
		p.CoversAfter = map[string]string{}
	}
	if !reflect.DeepEqual(current, p.MetaAfter) || !reflect.DeepEqual(covers, p.CoversAfter) {
		return errors.New("Folder labels or cover changed; restore was blocked to preserve them")
	}
	if e := validateFolderPlan(p, true); e != nil {
		return e
	}
	source, e := folderLocation(f.Root, f.From)
	if e != nil {
		return e
	}
	if existsFold(source) {
		return errors.New("Original folder name is occupied. Choose another name for that folder first")
	}
	if metadata, covers := folderMetadata(s.config, f.Kind, f.Root, f.From); len(metadata) != 0 || len(covers) != 0 {
		return errors.New("The original path already has saved labels or covers. Undo stopped to preserve them")
	}
	p.Status = "undoing"
	if e = s.journal(p); e != nil {
		return e
	}
	if e = rollbackFolderRename(p); e != nil {
		p.Status = "recovery required"
		p.Error = e.Error()
		s.journal(p)
		return e
	}
	for k := range p.MetaAfter {
		delete(s.config.Metadata, k)
	}
	for k, v := range p.MetaBefore {
		s.config.Metadata[k] = v
	}
	restoreFolderCovers(&s.config, p)
	if e = s.save(); e != nil {
		return e
	}
	p.Status = "undone"
	if e = s.journal(p); e != nil {
		return e
	}
	s.updateRenamedFolder(p, true)
	return nil
}
func (s *Studio) startFolderRename(kind, from, name string) (Job, error) {
	return s.startFolderChange(kind, from, name, "folderrename")
}
func (s *Studio) startFolderChange(kind, from, name, action string) (Job, error) {
	s.jobMu.Lock()
	if s.jobs == nil {
		s.jobs = map[string]*Job{}
	}
	for _, job := range s.jobs {
		if job.Status == "running" {
			s.jobMu.Unlock()
			return Job{}, errors.New("Another task is running. Open its progress or cancel it first")
		}
	}
	if len(s.jobs) > 10 {
		s.jobs = map[string]*Job{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	j := &Job{ID: uid(), Kind: "folderrenamepreview", Status: "running", Message: "Checking the folder and its contents", cancel: cancel}
	s.jobs[j.ID] = j
	initial := *j
	s.jobMu.Unlock()
	go func() {
		defer cancel()
		p, e := s.folderChangeContext(ctx, kind, from, name, action, func(done, total int, message string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			s.jobMu.Lock()
			j.Done, j.Total, j.Message = done, total, message
			s.jobMu.Unlock()
			return nil
		})
		s.jobMu.Lock()
		if e == nil {
			e = ctx.Err()
		}
		if e != nil {
			j.Status, j.Error = "failed", e.Error()
			if errors.Is(e, context.Canceled) {
				j.Status, j.Error = "cancelled", "Preview cancelled. No folder was changed."
			}
			if errors.Is(e, context.DeadlineExceeded) {
				j.Error = "Folder preview took too long. No folder was changed."
			}
			s.jobMu.Unlock()
			if p.ID != "" {
				s.mu.Lock()
				delete(s.plans, p.ID)
				s.mu.Unlock()
			}
			return
		}
		j.Status, j.Done, j.Message = "complete", j.Total, "Ready to review. The folder has not changed."
		j.Result = map[string]any{"plan": p, "title": map[string]string{"folderrename": "Rename folder", "foldermove": "Move folder", "foldertrash": "Delete folder to recovery"}[action] + ": " + from + " → " + p.FolderMove.To}
		s.jobMu.Unlock()
	}()
	return initial, nil
}
