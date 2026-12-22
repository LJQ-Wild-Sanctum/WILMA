package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Permanent deletion is an explicit user action, not duplicate detection. Its
// change guard checks identity, size, nanosecond timestamp and bounded samples.
// Exact-duplicate reports continue to use full-file hashes. Files are staged by
// native no-replace renames on their own drive, never copied to the profile.
type FileDeletion struct {
	Kind       string        `json:"kind"`
	Root       string        `json:"root"`
	Purging    bool          `json:"purging,omitempty"`
	Removed    []string      `json:"removed,omitempty"`
	Identities []os.FileInfo `json:"-"`
}

func deletionStepBoundary(st Step) error {
	if !st.DeleteCheck || st.QuickHash || st.SourceRoot == "" || st.SourceRoot != st.DestRoot {
		return errors.New("Invalid permanent-deletion file boundary")
	}
	rel, e := filepath.Rel(st.SourceRoot, st.Source)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || strings.HasPrefix(strings.ToLower(rel), ".wlstudio") {
		return errors.New("Invalid permanent-deletion source")
	}
	destRel, e := filepath.Rel(st.SourceRoot, st.Dest)
	if e != nil {
		return e
	}
	parts := strings.SplitN(filepath.ToSlash(destRel), "/", 4)
	if len(parts) != 4 || parts[0] != ".wlstudio-recovery" || parts[1] != "deletions" || len(parts[2]) != 32 || !validThumb(parts[2]+".png") || parts[3] != filepath.ToSlash(rel) {
		return errors.New("Invalid permanent-deletion staging path")
	}
	return checkStep(st)
}

func deletionStepHash(ctx context.Context, st Step, path string, progress func(int64) error) (string, error) {
	hash, _, err := deletionStepSnapshot(ctx, st, path, progress)
	return hash, err
}

// Identity must come from the same open handle as the sampled bytes. Windows
// Lstat information may resolve its file ID lazily, after the path was replaced.
func deletionStepSnapshot(ctx context.Context, st Step, path string, progress func(int64) error) (string, os.FileInfo, error) {
	if err := deletionStepBoundary(st); err != nil {
		return "", nil, err
	}
	if path != st.Source && path != st.Dest {
		return "", nil, errors.New("Deletion check is outside the reviewed paths")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return "", nil, errors.New("Deleting links, directories or special files is blocked")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	return deletionOpenSnapshot(ctx, st, path, f, progress)
}

func deletionOpenSnapshot(ctx context.Context, st Step, path string, f *os.File, progress func(int64) error) (string, os.FileInfo, error) {
	if err := deletionStepBoundary(st); err != nil {
		return "", nil, err
	}
	if path != st.Source && path != st.Dest {
		return "", nil, errors.New("Deletion check is outside the reviewed paths")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, errors.New("Deleting links, directories or special files is blocked")
	}
	before, err := f.Stat()
	if err != nil {
		return "", nil, err
	}
	if !before.Mode().IsRegular() || !os.SameFile(info, before) || before.Size() != st.Size || before.ModTime().UnixNano() != st.Modified {
		return "", nil, errors.New("A selected file changed. Review the deletion again")
	}
	h := sha256.New()
	fmt.Fprintf(h, "WILMA deletion guard v1 %d %d\n", st.Size, st.Modified)
	const block = int64(64 << 10)
	offsets := []int64{0}
	if before.Size() > 4*block {
		offsets = []int64{0, before.Size() / 3, 2 * before.Size() / 3, before.Size() - block}
	}
	var done int64
	for _, off := range offsets {
		if err = ctx.Err(); err != nil {
			return "", nil, err
		}
		n := min(block, before.Size()-off)
		if len(offsets) == 1 {
			n = before.Size()
		}
		fmt.Fprintf(h, "%d:%d\n", off, n)
		if _, err = io.CopyN(h, io.NewSectionReader(f, off, n), n); err != nil {
			return "", nil, err
		}
		done += n
		if progress != nil {
			if err = progress(done); err != nil {
				return "", nil, err
			}
		}
	}
	after, err := f.Stat()
	pathInfo, pathErr := os.Lstat(path)
	if err != nil || pathErr != nil || !pathInfo.Mode().IsRegular() || !os.SameFile(before, pathInfo) || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", nil, errors.New("A file changed during the deletion check")
	}
	return hex.EncodeToString(h.Sum(nil)), before, nil
}

func (s *Studio) fileDeletionPreview(ctx context.Context, ids []string, progress func(int, int, string) error) (Plan, error) {
	if len(ids) < 1 || len(ids) > 5000 {
		return Plan{}, errors.New("Select 1 to 5,000 files for permanent deletion")
	}
	p := Plan{ID: uid(), Action: "trash", Permanent: true, Status: "planned", At: time.Now().Format(time.RFC3339Nano), Items: []string{}, Steps: []Step{}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}}
	items := make([]Item, 0, len(ids))
	s.mu.Lock()
	if s.scan.Running || s.installBusy {
		s.mu.Unlock()
		return p, errors.New("Finish the active scan or file operation first")
	}
	scanAt := s.scan.At
	seen := map[string]bool{}
	for _, id := range ids {
		it, e := s.get(id)
		if e != nil || seen[id] || it.Kind == "assets" || !allowed(it.Kind, it.Path) {
			s.mu.Unlock()
			return Plan{}, errors.New("Choose distinct editable files from one section. CustomAssets and protected folders cannot be deleted here")
		}
		root := s.root(it.Kind)
		if p.Deletion == nil {
			p.Deletion = &FileDeletion{Kind: it.Kind, Root: root}
		} else if it.Kind != p.Deletion.Kind || root != p.Deletion.Root {
			s.mu.Unlock()
			return Plan{}, errors.New("Select files from one section and library")
		}
		seen[id] = true
		items = append(items, it)
		p.Items = append(p.Items, id)
		key := s.metaKey(it.Kind, id)
		p.MetaBefore[key] = s.config.Metadata[key]
	}
	s.mu.Unlock()
	paths := map[string]bool{}
	for i, it := range items {
		if e := ctx.Err(); e != nil {
			return Plan{}, e
		}
		if progress != nil {
			if e := progress(i, len(items), "Checking selected file: "+it.Name+it.Ext); e != nil {
				return Plan{}, e
			}
		}
		rels := []string{it.Path}
		if it.Preview != "" && it.Preview != it.Path {
			rels = append(rels, it.Preview)
		}
		for _, rel := range rels {
			source, e := safe(p.Deletion.Root, rel)
			if e != nil {
				return Plan{}, e
			}
			if paths[strings.ToLower(source)] {
				continue
			}
			paths[strings.ToLower(source)] = true
			info, e := os.Lstat(source)
			if e != nil || !info.Mode().IsRegular() {
				return Plan{}, errors.New("A selected file is missing, is a link, or is no longer a regular file. Refresh the library")
			}
			st := Step{DeleteCheck: true, Source: source, Dest: filepath.Join(p.Deletion.Root, ".wlstudio-recovery", "deletions", p.ID, filepath.FromSlash(rel)), SourceRoot: p.Deletion.Root, DestRoot: p.Deletion.Root, Size: info.Size(), Modified: info.ModTime().UnixNano()}
			if st.Hash, info, e = deletionStepSnapshot(ctx, st, source, nil); e != nil {
				return Plan{}, e
			}
			if existsFold(st.Dest) {
				return Plan{}, errors.New("A deletion staging path is occupied. Prepare a fresh preview")
			}
			p.Steps = append(p.Steps, st)
			p.Deletion.Identities = append(p.Deletion.Identities, info)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return Plan{}, e
	}
	if s.installBusy || s.scan.Running || s.scan.At != scanAt || s.root(p.Deletion.Kind) != p.Deletion.Root {
		return Plan{}, errors.New("The library changed. Review the deletion again")
	}
	for key, before := range p.MetaBefore {
		if s.config.Metadata[key] != before {
			return Plan{}, errors.New("Selected file labels changed. Review the deletion again")
		}
	}
	// These are disposable previews, not history. Bound memory when reviews are
	// repeatedly opened then dismissed without applying them.
	if len(s.plans) > 40 {
		for id, old := range s.plans {
			if old.Deletion != nil {
				delete(s.plans, id)
			}
		}
	}
	s.plans[p.ID] = p
	return p, nil
}

func (s *Studio) startDeletePreview(ids []string) (Job, error) {
	ids = append([]string(nil), ids...)
	if len(ids) < 1 || len(ids) > 5000 {
		return Job{}, errors.New("Select 1 to 5,000 files for permanent deletion")
	}
	return s.backgroundTask("deletepreview", "Preparing your permanent-deletion review. Nothing is being deleted", time.Hour, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		p, e := s.fileDeletionPreview(ctx, ids, progress)
		return map[string]any{"plan": p, "title": fmt.Sprintf("Delete %d selected items permanently", len(ids))}, e
	})
}

func validateFileDeletion(p Plan) error {
	d := p.Deletion
	if d == nil || !p.Permanent || p.Action != "trash" || len(p.ID) != 32 || len(p.Steps) == 0 || len(p.Items) == 0 || len(p.Items) > 5000 {
		return errors.New("Invalid permanent-deletion record")
	}
	seen := map[string]bool{}
	destinations := map[string]bool{}
	expected := map[string]bool{}
	for _, id := range p.Items {
		prefix := d.Kind + ":"
		rel := strings.TrimPrefix(id, prefix)
		if !strings.HasPrefix(id, prefix) || !allowed(d.Kind, rel) || d.Kind == "assets" {
			return errors.New("A deletion item is outside its section")
		}
		path := filepath.Join(d.Root, filepath.FromSlash(rel))
		if expected[strings.ToLower(path)] {
			return errors.New("Duplicate deletion item")
		}
		expected[strings.ToLower(path)] = true
		if d.Kind != "media" && strings.EqualFold(filepath.Ext(path), ".json") {
			expected[strings.ToLower(strings.TrimSuffix(path, filepath.Ext(path))+".png")] = true
		}
	}
	for _, st := range p.Steps {
		if st.SourceRoot != d.Root || st.Dest != filepath.Join(d.Root, ".wlstudio-recovery", "deletions", p.ID, mustRelative(d.Root, st.Source)) || seen[st.Source] || !expected[strings.ToLower(st.Source)] {
			return errors.New("Deletion staging boundary changed")
		}
		seen[st.Source] = true
		destinations[st.Dest] = true
		if e := deletionStepBoundary(st); e != nil {
			return e
		}
	}
	for _, id := range p.Items {
		prefix := d.Kind + ":"
		if !strings.HasPrefix(id, prefix) || !allowed(d.Kind, strings.TrimPrefix(id, prefix)) || d.Kind == "assets" || !seen[filepath.Join(d.Root, filepath.FromSlash(strings.TrimPrefix(id, prefix)))] {
			return errors.New("A deletion item is outside its section")
		}
	}
	for _, path := range d.Removed {
		if !destinations[path] {
			return errors.New("Invalid removed-file record")
		}
	}
	return nil
}

func removedDeletionPaths(p Plan) map[string]bool {
	removed := map[string]bool{}
	if p.Deletion != nil {
		for _, path := range p.Deletion.Removed {
			removed[path] = true
		}
	}
	return removed
}

// Once the deleting phase was journalled, all sources had been staged. A
// missing staged file with no original therefore records an interrupted unlink.
// Never delete another file during cancellation, failure or restart recovery.
func restoreDeletionFiles(p *Plan, deleting bool) error {
	if e := validateFileDeletion(*p); e != nil {
		return e
	}
	removed := removedDeletionPaths(*p)
	deleting = deleting || p.Deletion.Purging
	for i := len(p.Steps) - 1; i >= 0; i-- {
		st := p.Steps[i]
		if e := deletionStepBoundary(st); e != nil {
			return e
		}
		_, e := os.Lstat(st.Dest)
		if os.IsNotExist(e) {
			_, se := os.Lstat(st.Source)
			if deleting && os.IsNotExist(se) && !removed[st.Dest] {
				p.Deletion.Removed = append(p.Deletion.Removed, st.Dest)
				removed[st.Dest] = true
			} else if !os.IsNotExist(se) && se != nil {
				return se
			} else if !deleting && os.IsNotExist(se) {
				return errors.New("A staged deletion file is missing. Remaining files were retained")
			}
			continue
		}
		if e != nil {
			return e
		}
		if removed[st.Dest] {
			return errors.New("An unexpected file appeared in deletion staging; it was retained")
		}
		h, e := deletionStepHash(context.Background(), st, st.Dest, nil)
		if e != nil || h != st.Hash {
			return errors.New("A staged file changed. It was retained for recovery")
		}
		if existsFold(st.Source) {
			return errors.New("An original location is occupied. Both files were retained; move the conflict and restore remaining files from Backups & recovery")
		}
		if e = os.MkdirAll(filepath.Dir(st.Source), 0700); e != nil {
			return e
		}
		if e = deletionStepBoundary(st); e != nil {
			return e
		}
		if e = renameDirectoryNoReplace(st.Dest, st.Source); e != nil {
			return e
		}
	}
	return nil
}

func deleteProgress(ctx context.Context, progress func(int, int, string) error, done, total int, message string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if progress != nil {
		return progress(done, total, message)
	}
	return nil
}

func (s *Studio) applyFileDeletion(ctx context.Context, id string, progress func(int, int, string) error) (Plan, error) {
	s.mu.Lock()
	p, ok := s.plans[id]
	if !ok || p.Deletion == nil {
		s.mu.Unlock()
		return p, errors.New("Deletion preview expired. Review the files again")
	}
	if s.scan.Running || s.installBusy || s.root(p.Deletion.Kind) != p.Deletion.Root {
		s.mu.Unlock()
		return p, errors.New("The library changed or another file operation is running. Review again")
	}
	for key, before := range p.MetaBefore {
		if s.config.Metadata[key] != before {
			s.mu.Unlock()
			return p, errors.New("Labels changed after preview. Review the deletion again")
		}
	}
	if p.Deletion.Kind != "media" && gameRunning() {
		s.mu.Unlock()
		return p, errors.New("Close Wild Life before deleting game saves")
	}
	s.installBusy = true
	delete(s.plans, id)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.installBusy = false; s.mu.Unlock() }()
	if e := validateFileDeletion(p); e != nil {
		return p, e
	}
	total := len(p.Steps) * 3
	// Check the entire selection before changing a single filename.
	for i, st := range p.Steps {
		if e := deleteProgress(ctx, progress, i, total, "Checking selected file: "+filepath.Base(st.Source)); e != nil {
			return p, e
		}
		h, info, e := deletionStepSnapshot(ctx, st, st.Source, nil)
		if e != nil {
			return p, e
		}
		if i >= len(p.Deletion.Identities) || !os.SameFile(info, p.Deletion.Identities[i]) {
			return p, errors.New("A selected file was replaced or removed after preview. Nothing was deleted")
		}
		if h != st.Hash || existsFold(st.Dest) {
			return p, errors.New("A selected file changed or its staging path is occupied. Nothing was deleted")
		}
	}
	p.Status = "applying"
	if e := s.journal(p); e != nil {
		return p, e
	}
	fail := func(reason error) (Plan, error) {
		deleting := p.Status == "deleting"
		re := restoreDeletionFiles(&p, deleting)
		p.Status = "rolled back"
		if len(p.Deletion.Removed) > 0 {
			p.Status = "partially deleted"
		}
		p.Error = reason.Error()
		if errors.Is(reason, context.Canceled) {
			p.Error = "Stopped at your request."
		}
		if re != nil {
			p.Status = "recovery required"
			p.Error += ". Remaining files need recovery: " + re.Error()
		}
		if e := s.finishFileDeletion(p); e != nil {
			return p, fmt.Errorf("%v; could not save deletion status: %w", reason, e)
		}
		if re != nil {
			return p, errors.New(p.Error)
		}
		return p, reason
	}
	for i, st := range p.Steps {
		if e := deleteProgress(ctx, progress, len(p.Steps)+i, total, "Preparing deletion: "+filepath.Base(st.Source)); e != nil {
			return fail(e)
		}
		if e := deletionStepBoundary(st); e != nil {
			return fail(e)
		}
		if e := os.MkdirAll(filepath.Dir(st.Dest), 0700); e != nil {
			return fail(e)
		}
		if e := deletionStepBoundary(st); e != nil {
			return fail(e)
		}
		if e := renameDirectoryNoReplace(st.Source, st.Dest); e != nil {
			return fail(fmt.Errorf("Could not stage %s on its own drive: %w", filepath.Base(st.Source), e))
		}
		h, info, e := deletionStepSnapshot(ctx, st, st.Dest, nil)
		if e != nil {
			return fail(e)
		}
		if !os.SameFile(info, p.Deletion.Identities[i]) {
			return fail(errors.New("A selected file changed during deletion preparation"))
		}
		if h != st.Hash {
			return fail(errors.New("A selected file changed during deletion preparation"))
		}
	}
	if e := ctx.Err(); e != nil {
		return fail(e)
	}
	p.Status = "deleting"
	p.Deletion.Purging = true
	if e := s.journal(p); e != nil {
		return fail(e)
	}
	for i, st := range p.Steps {
		if e := deleteProgress(ctx, progress, 2*len(p.Steps)+i, total, fmt.Sprintf("Deleting permanently %d / %d: %s", i+1, len(p.Steps), filepath.Base(st.Source))); e != nil {
			return fail(e)
		}
		if e := removeReviewedDeletion(ctx, st, p.Deletion.Identities[i]); e != nil {
			return fail(e)
		}
		p.Deletion.Removed = append(p.Deletion.Removed, st.Dest)
		if e := s.journal(p); e != nil {
			return fail(e)
		}
	}
	p.Status, p.Error = "permanently deleted", ""
	if e := s.finishFileDeletion(p); e != nil {
		return p, e
	}
	return p, nil
}

// Only delete labels and index rows for primary files that actually disappeared.
// Remaining media analysis, previews, moments and comparison caches are intact.
func (s *Studio) finishFileDeletion(p Plan) error {
	removed := removedDeletionPaths(p)
	removedSources := map[string]bool{}
	for _, st := range p.Steps {
		if removed[st.Dest] {
			removedSources[st.Source] = true
		}
	}
	ids := map[string]bool{}
	for _, id := range p.Items {
		rel := strings.TrimPrefix(id, p.Deletion.Kind+":")
		if removedSources[filepath.Join(p.Deletion.Root, filepath.FromSlash(rel))] {
			ids[id] = true
		}
	}
	s.mu.Lock()
	for id := range ids {
		delete(s.config.Metadata, strings.ToLower(p.Deletion.Root)+"|"+id)
	}
	e := s.save()
	if e == nil && len(ids) > 0 && s.root(p.Deletion.Kind) == p.Deletion.Root {
		items := s.scan.Items[:0]
		for _, it := range s.scan.Items {
			if ids[it.ID] {
				s.scan.Counts[it.Kind]--
				s.scan.Bytes[it.Kind] -= it.Size
				continue
			}
			items = append(items, it)
		}
		s.scan.Items = items
		s.itemIndex = make(map[string]int, len(items))
		for i, it := range items {
			s.itemIndex[it.ID] = i
		}
		s.scan.At = time.Now().Format(time.RFC3339Nano)
	}
	s.mu.Unlock()
	if e != nil {
		return e
	}
	if e = s.journal(p); e != nil {
		return e
	}
	// Remove empty staging directories only. Unexpected files are never swept up.
	boundary := filepath.Join(p.Deletion.Root, ".wlstudio-recovery", "deletions", p.ID)
	for _, st := range p.Steps {
		for dir := filepath.Dir(st.Dest); dir != filepath.Dir(boundary); dir = filepath.Dir(dir) {
			if e := os.Remove(dir); e != nil {
				break
			}
		}
	}
	return nil
}

func deletionResult(p Plan) map[string]any {
	removed := removedDeletionPaths(p)
	count := 0
	for _, id := range p.Items {
		path := filepath.Join(p.Deletion.Root, filepath.FromSlash(strings.TrimPrefix(id, p.Deletion.Kind+":")))
		for _, st := range p.Steps {
			if st.Source == path && removed[st.Dest] {
				count++
			}
		}
	}
	return map[string]any{"plan": p, "deleted": count, "deletedFiles": len(p.Deletion.Removed), "kept": len(p.Items) - count, "warning": p.Error, "committed": len(p.Deletion.Removed) > 0}
}

func (s *Studio) startDeleteCommit(id string) (Job, error) {
	return s.backgroundTask("deleteapply", "Checking your reviewed selection before deleting", time.Hour, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		p, e := s.applyFileDeletion(ctx, id, progress)
		if p.Deletion == nil {
			return nil, e
		}
		result := deletionResult(p)
		if p.Status == "partially deleted" {
			return result, nil // Acknowledge completed deletions even on cancellation.
		}
		return result, e
	})
}

func (s *Studio) recoverFileDeletion(p Plan) error {
	if e := validateFileDeletion(p); e != nil {
		p.Status, p.Error = "recovery required", "Could not access the deletion record or drive. Reconnect the drive and use Restore remaining files. "+e.Error()
		return s.journal(p)
	}
	deleting := p.Status == "deleting" || len(p.Deletion.Removed) > 0
	e := restoreDeletionFiles(&p, deleting)
	p.Status, p.Error = "rolled back", "Interrupted deletion stopped. Remaining files were restored; no further files were deleted."
	if len(p.Deletion.Removed) > 0 {
		p.Status = "partially deleted"
	}
	if e != nil {
		p.Status = "recovery required"
		p.Error += " " + e.Error()
	}
	return s.finishFileDeletion(p)
}

func (s *Studio) startDeletionRestore(id string) (Job, error) {
	if len(id) != 32 || !validThumb(id+".png") {
		return Job{}, errors.New("Invalid deletion record")
	}
	return s.backgroundTask("deleterestore", "Restoring remaining files from an interrupted deletion", time.Hour, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		s.mu.Lock()
		if s.installBusy || s.scan.Running {
			s.mu.Unlock()
			return nil, errors.New("Finish the active scan or file operation first")
		}
		s.installBusy = true
		s.mu.Unlock()
		defer func() { s.mu.Lock(); s.installBusy = false; s.mu.Unlock() }()
		b, e := os.ReadFile(filepath.Join(s.dir, "journal", id+".json"))
		if e != nil {
			return nil, e
		}
		var p Plan
		if e = json.Unmarshal(b, &p); e != nil {
			return nil, e
		}
		if p.Deletion == nil || p.Status != "recovery required" {
			return nil, errors.New("This deletion has no pending recovery")
		}
		if p.Deletion.Kind != "media" && gameRunning() {
			return nil, errors.New("Close Wild Life before restoring game saves")
		}
		if e = validateFileDeletion(p); e != nil {
			return nil, e
		}
		re := restoreDeletionFiles(&p, len(p.Deletion.Removed) > 0)
		p.Status, p.Error = "rolled back", "Remaining files restored. No further files were deleted."
		if len(p.Deletion.Removed) > 0 {
			p.Status = "partially deleted"
		}
		if re != nil {
			p.Status, p.Error = "recovery required", re.Error()
		}
		if e = s.finishFileDeletion(p); e != nil {
			return nil, e
		}
		return map[string]any{"committed": true}, re
	})
}
