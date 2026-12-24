package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type PurgeFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}
type PurgePreview struct {
	ID      string      `json:"id"`
	Records []string    `json:"records"`
	Files   []PurgeFile `json:"files"`
	Bytes   int64       `json:"bytes"`
}

func recoveryState(p Plan) bool {
	return (p.Action == "trash" || p.Action == "foldertrash") && (p.Status == "complete" || p.Status == "purging" || p.Status == "purge incomplete" || p.RestoredDeletion != nil && p.Status == "originals restored")
}

func (s *Studio) recoveryFile(p Plan, st Step) (string, error) {
	if p.Action == "foldertrash" {
		f := p.FolderMove
		if f == nil || f.To != ".wlstudio-recovery/folders/"+p.ID || st.DestRoot != f.Root || !editableFolder(f.Kind, f.From) {
			return "", errors.New("Invalid folder recovery boundary")
		}
		base := filepath.Join(f.Root, filepath.FromSlash(f.To))
		rel, err := filepath.Rel(base, st.Dest)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "", errors.New("Invalid folder recovery file")
		}
		path, err := safe(f.Root, filepath.ToSlash(filepath.Join(f.To, rel)))
		if err != nil || path != filepath.Clean(st.Dest) {
			return "", errors.New("Invalid folder recovery path")
		}
		return path, nil
	}

	if !validThumb(p.ID+".png") || st.DestRoot != s.dir {
		return "", errors.New("This record is not a recovery deletion")
	}
	root := filepath.Join(s.dir, "recovery", p.ID)
	rel, e := filepath.Rel(root, st.Dest)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("Recovery boundary changed")
	}
	// Validate against the existing profile root even if a partial purge already
	// removed the final recovery directory before the last journal update.
	profileRel, e := filepath.Rel(s.dir, st.Dest)
	if e != nil {
		return "", e
	}
	path, e := safe(s.dir, profileRel)
	if e != nil {
		return "", e
	}
	if path != filepath.Clean(st.Dest) {
		return "", errors.New("Recovery boundary changed")
	}
	return path, nil
}

func (s *Studio) purgePreview(ids []string) (PurgePreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running {
		return PurgePreview{}, errors.New("Finish indexing first")
	}
	rows := s.history()
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	out := PurgePreview{ID: uid(), Records: []string{}, Files: []PurgeFile{}}
	for _, p := range rows {
		if (len(ids) > 0 && !wanted[p.ID]) || !recoveryState(p) {
			continue
		}
		if len(out.Records) >= 1000 {
			return out, errors.New("Purge up to 1,000 recovery records at a time")
		}
		if p.Action == "foldertrash" && p.Status == "complete" {
			if e := validateFolderPlan(p, true); e != nil {
				return out, e
			}
		}
		out.Records = append(out.Records, p.ID)
		if p.Action == "foldertrash" && p.Status == "complete" {
			if e := validateFolderPlan(p, true); e != nil {
				return out, e
			}
		}
		for _, st := range p.Steps {
			path, e := s.recoveryFile(p, st)
			if e != nil {
				return out, e
			}
			info, e := os.Lstat(path)
			if os.IsNotExist(e) && p.Status != "complete" {
				continue
			}
			if e != nil {
				return out, e
			}
			if !info.Mode().IsRegular() {
				return out, errors.New("A recovery file was replaced by a link or directory")
			}
			h, e := fileHash(path)
			if e != nil || h != st.Hash {
				return out, errors.New("A recovery copy changed. Permanent deletion was blocked")
			}
			out.Files = append(out.Files, PurgeFile{path, h, info.Size()})
			out.Bytes += info.Size()
		}
	}
	if len(out.Records) == 0 {
		return out, errors.New("No recoverable deletions selected")
	}
	if len(ids) > 0 && len(out.Records) != len(wanted) {
		return out, errors.New("A selected record can no longer be purged")
	}
	if s.purgePlans == nil {
		s.purgePlans = map[string]PurgePreview{}
	}
	if len(s.purgePlans) > 20 {
		s.purgePlans = map[string]PurgePreview{}
	}
	s.purgePlans[out.ID] = out
	return out, nil
}
func (s *Studio) purgeCommit(id string) (PurgePreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	preview, ok := s.purgePlans[id]
	if !ok {
		return preview, errors.New("Deletion preview expired. Review it again")
	}
	delete(s.purgePlans, id)
	if s.scan.Running {
		return preview, errors.New("Finish indexing first")
	}
	rows := map[string]Plan{}
	for _, p := range s.history() {
		rows[p.ID] = p
	}
	approved := map[string]PurgeFile{}
	for _, f := range preview.Files {
		approved[f.Path] = f
	}
	// Validate the complete batch before removing its first byte.
	for _, rid := range preview.Records {
		p, ok := rows[rid]
		if !ok || !recoveryState(p) {
			return preview, errors.New("Recovery changed since the preview")
		}
		if p.Action == "foldertrash" && p.Status == "complete" {
			if e := validateFolderPlan(p, true); e != nil {
				return preview, e
			}
		}
		for _, st := range p.Steps {
			path, e := s.recoveryFile(p, st)
			if e != nil {
				return preview, e
			}
			info, e := os.Lstat(path)
			if os.IsNotExist(e) && p.Status != "complete" {
				continue
			}
			if e != nil {
				return preview, e
			}
			a, ok := approved[path]
			if !ok || a.Hash != st.Hash || !info.Mode().IsRegular() {
				return preview, errors.New("Recovery changed since the preview")
			}
			h, e := fileHash(path)
			if e != nil || h != a.Hash {
				return preview, errors.New("Recovery copy changed since the preview")
			}
		}
	}
	for _, rid := range preview.Records {
		p := rows[rid]
		p.Status = "purging"
		if e := s.journal(p); e != nil {
			return preview, e
		}
		fail := func(e error) (PurgePreview, error) {
			p.Status = "purge incomplete"
			p.Error = e.Error()
			s.journal(p)
			return preview, e
		}
		for _, st := range p.Steps {
			path, e := s.recoveryFile(p, st)
			if e != nil {
				return fail(e)
			}
			if _, ok := approved[path]; !ok {
				continue
			}
			h, e := fileHash(path)
			if e != nil || h != st.Hash {
				return fail(errors.New("A recovery copy changed during deletion; remaining files are retained"))
			}
			if e = os.Remove(path); e != nil {
				return fail(e)
			}
			boundary := filepath.Join(s.dir, "recovery", p.ID)
			if p.Action == "foldertrash" {
				boundary = filepath.Join(p.FolderMove.Root, filepath.FromSlash(p.FolderMove.To))
			}
			for dir := filepath.Dir(path); dir != filepath.Dir(boundary); dir = filepath.Dir(dir) {
				if e = os.Remove(dir); e != nil {
					break
				}
			}
		}
		if p.Action == "foldertrash" {
			if err := removeEmptyFolderRecovery(p); err != nil {
				return fail(err)
			}
		}
		p.Status = "permanently deleted"
		p.Error = ""
		if e := s.journal(p); e != nil {
			return preview, e
		}
	}
	return preview, nil
}
func (s *Studio) permanentPlan(ids []string) (Plan, error) {
	return s.fileDeletionPreview(context.Background(), ids, nil)
}
func (s *Studio) commitReviewed(id string) (Plan, error) {
	s.mu.Lock()
	pending := s.plans[id]
	s.mu.Unlock()
	if pending.Deletion != nil {
		return s.applyFileDeletion(context.Background(), id, nil)
	}
	p, e := s.commit(id)
	if e != nil || !p.Permanent {
		return p, e
	}
	preview, e := s.purgePreview([]string{p.ID})
	if e == nil {
		_, e = s.purgeCommit(preview.ID)
	}
	if e != nil {
		return p, errors.New("Files were moved to recovery, but permanent deletion stopped: " + e.Error() + ". Review the recovery record")
	}
	p.Status = "permanently deleted"
	return p, nil
}
func (s *Studio) createFolders(kind, parent string, names []string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running {
		return nil, errors.New("Finish indexing first")
	}
	if kind != "collections" && kind != "scenes" && kind != "media" {
		return nil, errors.New("Folders cannot be created here")
	}
	if len(names) < 1 || len(names) > 30 {
		return nil, errors.New("Choose 1 to 30 folder names")
	}
	paths := []string{}
	rels := []string{}
	indexRels := []string{}
	seen := map[string]bool{}
	for _, name := range names {
		if e := validName(name); e != nil {
			return nil, e
		}
		rel := filepath.ToSlash(filepath.Join(parent, name))
		if !allowed(kind, rel+"/example.json") {
			return nil, errors.New("Choose a folder within this library")
		}
		path, e := safe(s.root(kind), rel)
		if e != nil {
			return nil, e
		}
		if seen[strings.ToLower(path)] {
			return nil, errors.New("Repeated folder name")
		}
		seen[strings.ToLower(path)] = true
		indexRels = append(indexRels, rel)
		if existsFold(path) {
			info, e := os.Stat(path)
			if e != nil || !info.IsDir() {
				return nil, errors.New("A file already uses this folder name")
			}
			continue
		}
		paths = append(paths, path)
		rels = append(rels, rel)
	}
	created := []string{}
	for _, path := range paths {
		if e := os.Mkdir(path, 0700); e != nil {
			for _, old := range created {
				os.Remove(old)
			}
			return nil, e
		}
		created = append(created, path)
	}
	known := map[string]bool{}
	for _, f := range s.scan.Folders[kind] {
		known[f] = true
	}
	changed := false
	for _, rel := range indexRels {
		if !known[rel] {
			s.scan.Folders[kind] = append(s.scan.Folders[kind], rel)
			known[rel] = true
			changed = true
		}
	}
	if changed {
		sort.Strings(s.scan.Folders[kind])
		s.scan.At = nextScanStamp(s.scan.At, time.Now())
	}
	return rels, nil
}
func (s *Studio) coverKey(kind, folder string) string { return s.metaKey(kind, "folder:"+folder) }
func (s *Studio) coversForUI() map[string]string {
	out := map[string]string{}
	for _, kind := range []string{"collections", "scenes", "media"} {
		for _, folder := range s.scan.Folders[kind] {
			if v := s.config.Covers[s.coverKey(kind, folder)]; v != "" {
				out[kind+":"+folder] = v
			}
		}
	}
	return out
}
func validThumb(name string) bool {
	return len(name) == 36 && (strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".jpg")) && strings.IndexFunc(name[:32], func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') }) < 0
}
func (s *Studio) saveThumbnail(id, kind, folder, data string) (string, error) {
	if len(data) > 14<<20 {
		return "", errors.New("Choose an image smaller than 10 MB")
	}
	b, e := base64.StdEncoding.DecodeString(data)
	if e != nil {
		return "", e
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || (format != "png" && format != "jpeg") || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 10000000 {
		return "", errors.New("Choose a PNG or JPEG thumbnail up to 10 megapixels")
	}
	if _, _, e = image.Decode(bytes.NewReader(b)); e != nil {
		return "", e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running || s.installBusy {
		return "", errors.New("Finish indexing or the active file operation first")
	}
	var key string
	var it Item
	if id != "" {
		it, e = s.get(id)
		if e != nil {
			return "", e
		}
		if it.Kind == "assets" {
			return "", errors.New("Asset thumbnails are read-only")
		}
		key = s.metaKey(it.Kind, id)
	} else {
		found := false
		for _, f := range s.scan.Folders[kind] {
			if f == folder {
				found = true
			}
		}
		if !found || (kind != "collections" && kind != "scenes" && kind != "media") {
			return "", errors.New("Choose an indexed folder")
		}
		key = s.coverKey(kind, folder)
	}
	ext := ".png"
	if format == "jpeg" {
		ext = ".jpg"
	}
	name := uid() + ext
	dir := filepath.Join(s.dir, "thumbnails")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	path := filepath.Join(dir, name)
	if e = os.WriteFile(path, b, 0600); e != nil {
		return "", e
	}
	oldMeta := s.config.Metadata[key]
	oldCover := s.config.Covers[key]
	if id != "" {
		m := oldMeta
		m.Thumbnail = name
		s.config.Metadata[key] = m
	} else {
		s.config.Covers[key] = name
	}
	if e = s.save(); e != nil {
		s.config.Metadata[key] = oldMeta
		s.config.Covers[key] = oldCover
		os.Remove(path)
		return "", e
	}
	if id != "" {
		for i := range s.scan.Items {
			if s.scan.Items[i].ID == id {
				s.scan.Items[i].Meta = s.config.Metadata[key]
				s.scan.Items[i].Thumbnail = name
			}
		}
	}
	return name, nil
}
func (s *Studio) clearThumbnail(id, kind, folder string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" {
		it, e := s.get(id)
		if e != nil {
			return e
		}
		key := s.metaKey(it.Kind, id)
		old := s.config.Metadata[key]
		m := old
		m.Thumbnail = ""
		s.config.Metadata[key] = m
		if e = s.save(); e != nil {
			s.config.Metadata[key] = old
			return e
		}
		for i := range s.scan.Items {
			if s.scan.Items[i].ID == id {
				s.scan.Items[i].Meta = m
				s.scan.Items[i].Thumbnail = ""
			}
		}
	} else {
		key := s.coverKey(kind, folder)
		old := s.config.Covers[key]
		delete(s.config.Covers, key)
		if e := s.save(); e != nil {
			s.config.Covers[key] = old
			return e
		}
	}
	return nil
}

// Context-aware reads can be cancelled without taking the shared UI lock.
func readSaveContext(ctx context.Context, root, rel string) (any, error) {
	path, e := safe(root, rel)
	if e != nil {
		return nil, e
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if info.Size() > 128<<20 {
		return nil, errors.New("Save exceeds the 128 MB inspection limit")
	}
	var out bytes.Buffer
	buf := make([]byte, 64<<10)
	for {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		n, er := f.Read(buf)
		out.Write(buf[:n])
		if out.Len() > 128<<20 {
			return nil, errors.New("Save exceeds the inspection limit")
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			return nil, er
		}
	}
	d, e := decodeSave(out.Bytes())
	if e == nil {
		e = ctx.Err()
	}
	return d, e
}
func (s *Studio) inspectContext(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	it, e := s.get(id)
	root := s.root(it.Kind)
	at := s.scan.At
	s.mu.Unlock()
	if e != nil {
		return nil, e
	}
	out := map[string]any{"item": it}
	if it.Ext != ".json" {
		return out, nil
	}
	d, e := readSaveContext(ctx, root, it.Path)
	if e != nil {
		if ctx.Err() != nil {
			return nil, e
		}
		out["parseError"] = e.Error()
		return out, nil
	}
	counts := map[string]any{}
	if m, ok := d.(map[string]any); ok {
		for k, v := range m {
			switch a := v.(type) {
			case []any:
				counts[k] = len(a)
			case map[string]any:
				if it.Kind == "poses" {
					counts[k] = len(a)
				}
			case string:
				if k == "level" {
					counts[k] = a
				}
			}
		}
	}
	out["summary"] = counts
	refs := references(d)
	available, e := s.resolveSaveLinks(ctx, refs, it.Kind, root, at)
	if e != nil {
		return nil, e
	}
	missing := []string{}
	originals := []string{}
	resolved := []map[string]string{}
	for _, r := range refs {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		if strings.Contains(r, ":") || strings.HasPrefix(r, "/") {
			originals = append(originals, r)
		} else if aid, ok := available[strings.ToLower(r)]; ok {
			resolved = append(resolved, map[string]string{"path": r, "id": aid})
		} else {
			missing = append(missing, r)
		}
	}
	out["references"] = refs
	out["missing"] = missing
	out["sourcePaths"] = originals
	out["available"] = resolved
	out["checkedAt"] = time.Now().Format(time.RFC3339)
	return out, nil
}

func runInsights(ctx context.Context, snap snapshot, progress func(int, int, string) error) (map[string]any, error) {
	total := 0
	for _, it := range snap.items {
		if it.Ext == ".json" && (it.Kind == "collections" || it.Kind == "scenes" || it.Kind == "poses") {
			total++
		}
	}
	counts := map[string]int{"characters": 0, "props": 0, "poses": 0, "materials": 0}
	checked := 0
	failures := []string{}
	for _, it := range snap.items {
		if it.Ext != ".json" || (it.Kind != "collections" && it.Kind != "scenes" && it.Kind != "poses") {
			continue
		}
		if e := progress(checked, total, it.Path); e != nil {
			return nil, e
		}
		d, e := readSaveContext(ctx, snap.root, it.Path)
		checked++
		if e != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			failures = append(failures, it.Path+": "+e.Error())
			continue
		}
		if m, ok := d.(map[string]any); ok {
			for key, label := range map[string]string{"characters": "characters", "props": "props", "poses": "poses", "customMaterials": "materials"} {
				if values, ok := m[key].([]any); ok {
					counts[label] += len(values)
				}
			}
		}
	}
	progress(checked, total, "Save contents ready")
	return map[string]any{"checked": checked, "characters": counts["characters"], "props": counts["props"], "poses": counts["poses"], "materials": counts["materials"], "errors": failures}, nil
}

func (s *Studio) duplicateCleanup(ids []string, hashes map[string]string, chosen map[string]string) (Plan, error) {
	p, e := s.plan("trash", ids, "", "", "")
	if e != nil {
		return p, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p.Keepers = map[string]string{}
	for _, id := range ids {
		{
			keep := chosen[id]
			k, er := s.get(keep)
			if er != nil || !strings.HasPrefix(id, k.Kind+":") || keep == id {
				delete(s.plans, p.ID)
				return Plan{}, errors.New("Choose a keeper from this duplicate group")
			}
			path, er := safe(s.root(k.Kind), k.Path)
			if er != nil {
				delete(s.plans, p.ID)
				return Plan{}, er
			}
			p.Keepers[hashes[id]] = path
		}
		it, e := s.get(id)
		if e != nil {
			delete(s.plans, p.ID)
			return Plan{}, e
		}
		source, _ := safe(s.root(it.Kind), it.Path)
		verified := false
		for _, st := range p.Steps {
			if st.Source == source && st.Hash == hashes[id] {
				verified = true
				break
			}
		}
		if !verified {
			delete(s.plans, p.ID)
			return Plan{}, errors.New("A duplicate changed since the report. Run the duplicate check again")
		}
	}
	if e := verifyKeepers(p); e != nil {
		delete(s.plans, p.ID)
		return Plan{}, e
	}
	s.plans[p.ID] = p
	return p, nil
}
