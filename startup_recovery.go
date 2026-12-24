package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type StartupRecovery struct {
	Kind   string `json:"kind"`
	Root   string `json:"root"`
	ID     string `json:"id"`
	Status string `json:"status"`
	Items  int    `json:"items"`
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
	Error  string `json:"error,omitempty"`
}

// Keep the original manifest when a legacy rollback leaves duplicate or partial
// recovery copies. Only those verified retained copies become purge candidates.
type RestoredDeletion struct {
	OriginalSteps []Step `json:"originalSteps"`
}

func pendingDeletionRecovery(p Plan) bool {
	if p.RestoredDeletion != nil || p.Action != "trash" && p.Action != "foldertrash" {
		return false
	}
	switch p.Status {
	case "applying", "undoing", "deleting", "recovery required", "purging", "purge incomplete":
		return true
	}
	return false
}

func startupRecoveryRow(p Plan) StartupRecovery {
	r := StartupRecovery{Kind: p.Action, ID: p.ID, Status: p.Status, Items: len(p.Items), Files: len(p.Steps), Error: p.Error}
	for _, st := range p.Steps {
		if r.Root == "" {
			r.Root = st.SourceRoot
			if p.MediaImport != nil || p.Install != nil || p.Action == "import" {
				r.Root = st.DestRoot
			}
		}
		r.Bytes += st.Size
	}
	return r
}

func (s *Studio) refreshStartupRecovery() {
	rows := append([]StartupRecovery{}, s.profileFaults...)
	rows = append(rows, s.optimisePending()...)
	files, _ := filepath.Glob(filepath.Join(s.dir, "journal", "*.json"))
	for _, path := range files {
		var p Plan
		b, e := os.ReadFile(path)
		if e == nil {
			e = json.Unmarshal(b, &p)
		}
		if e == nil && (!validBackupID(p.ID) || filepath.Base(path) != p.ID+".json" || p.Action == "" || p.Status == "") {
			e = errors.New("Incomplete record")
		}
		if e != nil {
			rows = append(rows, StartupRecovery{Kind: "inspect", Root: s.dir, ID: strings.TrimSuffix(filepath.Base(path), ".json"), Error: "This operation record could not be read. Files were left intact. " + e.Error()})
		} else if pendingChange(p) {
			rows = append(rows, startupRecoveryRow(p))
		}
	}
	s.mu.Lock()
	s.startupRecovery = rows
	s.mu.Unlock()
}

func (s *Studio) backupStartupRecord(p Plan) error {
	dir := filepath.Join(s.dir, "RecoverySnapshots")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	path := filepath.Join(dir, p.ID+".json")
	if _, e := os.Lstat(path); e == nil {
		return nil
	} else if !os.IsNotExist(e) {
		return e
	}
	return copyFile(filepath.Join(s.dir, "journal", p.ID+".json"), path)
}

func (s *Studio) startStartupRecovery(id string) (Job, error) {
	s.mu.Lock()
	pending := append([]StartupRecovery(nil), s.startupRecovery...)
	s.mu.Unlock()
	if len(pending) == 0 {
		return Job{}, errors.New("No interrupted operations need recovery")
	}
	if id != "" {
		filtered := []StartupRecovery{}
		for _, row := range pending {
			if row.ID == id {
				filtered = append(filtered, row)
			}
		}
		pending = filtered
	}
	if len(pending) == 0 {
		return Job{}, errors.New("This interrupted operation is no longer pending")
	}
	return s.backgroundTask("startuprecovery", "Checking interrupted operations and restoring files", 24*time.Hour, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		s.mu.Lock()
		if s.installBusy || s.scan.Running {
			s.mu.Unlock()
			return nil, errors.New("Finish the current task or library indexing before restoring files")
		}
		s.installBusy = true
		s.mu.Unlock()
		defer func() {
			s.refreshStartupRecovery()
			s.mu.Lock()
			s.installBusy = false
			ready := len(s.startupRecovery) == 0 && !s.scan.Running && (s.config.Library != "" || s.config.Media != "")
			s.mu.Unlock()
			if ready {
				_ = s.startScan()
			}
		}()
		restored, retained, alreadyDeleted := 0, 0, 0
		total := 0
		for _, row := range pending {
			total += max(1, row.Files)
		}
		base := 0
		for _, row := range pending {
			if e := progress(base, total, "Opening recovery record"); e != nil {
				return nil, e
			}
			if row.Kind == "inspect" {
				return nil, errors.New(row.Error)
			}
			if row.Kind == "merge" || row.Kind == "resize" {
				if e := s.resumeOptimise(row, func(msg string) { _ = progress(base, total, msg) }); e != nil {
					return nil, e
				}
				base += max(1, row.Files)
				continue
			}
			if len(row.ID) != 32 || !validThumb(row.ID+".png") {
				return nil, errors.New("A recovery record has an invalid name. Its files were left intact")
			}
			var p Plan
			b, e := os.ReadFile(filepath.Join(s.dir, "journal", row.ID+".json"))
			if e == nil {
				e = json.Unmarshal(b, &p)
			}
			if e != nil {
				return nil, fmt.Errorf("Could not read the interrupted-operation record. No files from it were changed: %w", e)
			}
			if p.ID != row.ID || !pendingChange(p) {
				return nil, errors.New("The interrupted-operation record changed. Reopen WILMA to review it")
			}
			if p.FolderMove != nil && p.FolderMove.Kind != "media" && gameRunning() || len(p.Items) > 0 && !strings.HasPrefix(p.Items[0], "media:") && gameRunning() {
				return nil, errors.New("Close Wild Life before restoring game saves")
			}
			if e = s.backupStartupRecord(p); e != nil {
				return nil, fmt.Errorf("Could not preserve the operation record before recovery. Free some space on the profile drive and try again: %w", e)
			}
			localProgress := func(done, _ int, message string) error { return progress(base+done, total, message) }
			if !pendingDeletionRecovery(p) {
				e = s.resumeChange(p)
			} else if p.Deletion != nil {
				e = s.recoverFileDeletion(p)
				if e == nil {
					// A retained conflict is an actionable failure, not a success.
					var after Plan
					b, e = os.ReadFile(filepath.Join(s.dir, "journal", p.ID+".json"))
					if e == nil {
						e = json.Unmarshal(b, &after)
					}
					if e == nil && after.Status == "recovery required" {
						e = errors.New(after.Error)
					}
				}
			} else if p.FolderMove != nil {
				e = rollbackFiles(p)
				if e == nil {
					p.Status, p.Error = "rolled back", "Interrupted folder deletion restored."
					s.mu.Lock()
					for k, v := range p.MetaBefore {
						if _, ok := s.config.Metadata[k]; !ok {
							s.config.Metadata[k] = v
						}
					}
					restoreFolderCovers(&s.config, p)
					e = s.save()
					s.mu.Unlock()
					if e == nil {
						e = s.journal(p)
					}
				}
			} else {
				var r legacyRecoveryResult
				r, e = s.restoreLegacyDeletion(ctx, p, localProgress)
				restored += r.Restored
				retained += r.Retained
				alreadyDeleted += r.AlreadyDeleted
			}
			if e != nil {
				return nil, e
			}
			base += max(1, row.Files)
		}
		return map[string]any{"restored": restored, "retained": retained, "alreadyDeleted": alreadyDeleted, "records": len(pending), "committed": true}, nil
	})
}

type legacyRecoveryResult struct{ Restored, Retained, AlreadyDeleted int }

func legacyHash(ctx context.Context, path string, st Step, progress func(int, int, string) error, i, total int, stage string) (string, error) {
	before, e := os.Lstat(path)
	if e != nil || !before.Mode().IsRegular() {
		return "", errors.New("A recovery path is missing or is not a regular file. It was left intact: " + filepath.Base(path))
	}
	last := time.Time{}
	h, e := hashContextProgress(ctx, path, func(n int64) error {
		if progress != nil && (n >= before.Size() || time.Since(last) > 100*time.Millisecond) {
			last = time.Now()
			return progress(i, total, fmt.Sprintf("%s: %s · %.1f / %.1f MB", stage, filepath.Base(st.Source), float64(n)/(1<<20), float64(before.Size())/(1<<20)))
		}
		return ctx.Err()
	})
	if e != nil {
		return "", e
	}
	after, e := os.Lstat(path)
	if e != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", errors.New("A file changed while checking recovery. Both locations were left intact")
	}
	return h, nil
}

func (s *Studio) validateLegacyDeletion(p Plan) error {
	if p.Action != "trash" || p.Deletion != nil || p.FolderMove != nil || p.RestoredDeletion != nil || len(p.ID) != 32 || !validThumb(p.ID+".png") || len(p.Items) < 1 || len(p.Steps) < 1 {
		return errors.New("Invalid interrupted deletion record")
	}
	expected := map[string]bool{}
	root := p.Steps[0].SourceRoot
	for _, id := range p.Items {
		kind, rel, ok := strings.Cut(id, ":")
		if !ok || !allowed(kind, rel) || kind == "assets" {
			return errors.New("This deletion includes a protected or invalid path")
		}
		path, e := safe(root, rel)
		if e != nil {
			return e
		}
		expected[strings.ToLower(path)] = true
		if kind != "media" {
			expected[strings.ToLower(strings.TrimSuffix(path, filepath.Ext(path))+".png")] = true
		}
	}
	for _, st := range p.Steps {
		if st.SourceRoot != root || !expected[strings.ToLower(st.Source)] || st.Size < 0 || len(st.Hash) != 64 {
			return errors.New("The deletion record contains an unexpected file. It was left intact")
		}
		if e := checkStep(st); e != nil {
			return e
		}
		if _, e := s.recoveryFile(p, st); e != nil {
			return e
		}
	}
	return nil
}

func (s *Studio) restoreLegacyDeletion(ctx context.Context, p Plan, progress func(int, int, string) error) (result legacyRecoveryResult, err error) {
	if e := s.validateLegacyDeletion(p); e != nil {
		return result, e
	}
	originalSteps := append([]Step(nil), p.Steps...)
	wasPurging := p.Status == "purging" || p.Status == "purge incomplete"
	retained := []Step{}
	// Never turn a failed or cancelled recovery into an automatic startup retry.
	// The desktop records it for the visible recovery screen on the next launch.
	defer func() {
		if err != nil {
			p.Status, p.Error = "recovery required", err.Error()
			if wasPurging {
				p.PurgeInterrupted = true
			}
			if e := s.journal(p); e != nil {
				err = fmt.Errorf("%v; recovery status could not be saved: %w", err, e)
			}
		}
	}()
	wasPurging = wasPurging || p.PurgeInterrupted
	for i, st := range originalSteps {
		if e := deleteProgress(ctx, progress, i, len(originalSteps), "Checking original: "+filepath.Base(st.Source)); e != nil {
			return result, e
		}
		if e := checkStep(st); e != nil {
			return result, e
		}
		sourceInfo, sourceErr := os.Lstat(st.Source)
		copyInfo, copyErr := os.Lstat(st.Dest)
		if sourceErr != nil && !os.IsNotExist(sourceErr) {
			return result, sourceErr
		}
		if copyErr != nil && !os.IsNotExist(copyErr) {
			return result, copyErr
		}
		if sourceErr == nil {
			if !sourceInfo.Mode().IsRegular() {
				return result, errors.New("An original path is occupied by a folder or link. Both locations were retained")
			}
			h, e := legacyHash(ctx, st.Source, st, progress, i, len(originalSteps), "Checking original")
			if e != nil {
				return result, e
			}
			if h != st.Hash {
				return result, errors.New("An original file has changed. It will not be overwritten. Move the conflicting file aside, then retry recovery: " + filepath.Base(st.Source))
			}
		} else if copyErr == nil {
			if !copyInfo.Mode().IsRegular() {
				return result, errors.New("A recovery copy was replaced by a folder or link. It was retained")
			}
			h, e := legacyHash(ctx, st.Dest, st, progress, i, len(originalSteps), "Checking recovery copy")
			if e != nil {
				return result, e
			}
			if h != st.Hash || copyInfo.Size() != st.Size {
				return result, errors.New("The original is missing and its recovery copy is incomplete or changed. The copy was retained: " + filepath.Base(st.Source))
			}
			if e = s.restoreLegacyCopy(ctx, st, p.ID, progress, i, len(originalSteps)); e != nil {
				return result, e
			}
			result.Restored++
		} else if wasPurging {
			result.AlreadyDeleted++
			continue
		} else {
			return result, errors.New("Neither the original nor its recovery copy is currently accessible. Reconnect the drive and retry: " + filepath.Base(st.Source))
		}
		if copyErr == nil {
			if !copyInfo.Mode().IsRegular() {
				return result, errors.New("A non-file recovery entry was retained for manual review")
			}
			h, e := legacyHash(ctx, st.Dest, st, progress, i, len(originalSteps), "Recording retained recovery copy")
			if e != nil {
				return result, e
			}
			copyStep := st
			copyStep.Hash, copyStep.Size, copyStep.Modified = h, copyInfo.Size(), copyInfo.ModTime().UnixNano()
			retained = append(retained, copyStep)
		}
	}
	if e := ctx.Err(); e != nil {
		return result, e
	}
	s.mu.Lock()
	for key, value := range p.MetaBefore {
		if _, exists := s.config.Metadata[key]; !exists {
			// Missing originals from an interrupted irreversible purge stay absent.
			for _, st := range originalSteps {
				_, id, ok := strings.Cut(key, "|")
				_, rel, valid := strings.Cut(id, ":")
				if ok && valid && filepath.Join(st.SourceRoot, filepath.FromSlash(rel)) == st.Source {
					if info, e := os.Lstat(st.Source); e == nil && info.Mode().IsRegular() {
						s.config.Metadata[key] = value
					}
				}
			}
		}
	}
	err = s.save()
	s.mu.Unlock()
	if err != nil {
		return result, err
	}
	p.Steps, p.RestoredDeletion = retained, &RestoredDeletion{OriginalSteps: originalSteps}
	p.Status, p.Error = "rolled back", "Interrupted deletion stopped. Accessible original files are in place."
	if len(retained) > 0 {
		p.Status = "originals restored"
		p.Error = "Original files are in place. Recovery copies, including partial copies, were kept. You can review and permanently clear these extra copies separately."
	}
	if result.AlreadyDeleted > 0 {
		p.Error += fmt.Sprintf(" %d files were already permanently deleted before recovery began and could not be restored.", result.AlreadyDeleted)
	}
	if err = s.journal(p); err != nil {
		return result, err
	}
	result.Retained = len(retained)
	return result, nil
}

func (s *Studio) restoreLegacyCopy(ctx context.Context, st Step, recordID string, progress func(int, int, string) error, i, total int) error {
	if e := checkStep(st); e != nil {
		return e
	}
	if e := os.MkdirAll(filepath.Dir(st.Source), 0700); e != nil {
		return e
	}
	temp := filepath.Join(filepath.Dir(st.Source), ".wlstudio-restore-"+recordID+"-"+uid()+".tmp")
	owned := false
	defer func() {
		if owned {
			_ = os.Remove(temp)
		}
	}()
	f, e := os.Open(st.Dest)
	if e != nil {
		return e
	}
	last := time.Time{}
	h, n, e := writeInstallStream(ctx, f, temp, st.Size, func(n int64) error {
		if progress != nil && (n >= st.Size || time.Since(last) > 100*time.Millisecond) {
			last = time.Now()
			return progress(i, total, fmt.Sprintf("Restoring %s · %.1f / %.1f MB", filepath.Base(st.Source), float64(n)/(1<<20), float64(st.Size)/(1<<20)))
		}
		return ctx.Err()
	})
	f.Close()
	if e != nil {
		return e
	}
	owned = true
	if h != st.Hash || n != st.Size {
		return errors.New("A recovery copy changed while restoring. It was retained")
	}
	if st.Modified != 0 {
		stamp := time.Unix(0, st.Modified)
		if e = os.Chtimes(temp, stamp, stamp); e != nil {
			return e
		}
	}
	h, e = legacyHash(ctx, temp, st, progress, i, total, "Verifying restored file")
	if e != nil {
		return e
	}
	if h != st.Hash {
		return errors.New("Restored-file verification failed. The recovery copy was retained")
	}
	if e = checkStep(st); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return renameDirectoryNoReplace(temp, st.Source)
}
