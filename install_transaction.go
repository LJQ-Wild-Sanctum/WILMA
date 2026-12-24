package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func validateInstallRecord(p Plan) error {
	c := p.Install
	if c == nil || p.Action != "install" || c.Root == "" {
		return errors.New("Invalid installation record")
	}
	if len(c.Files) != len(p.Steps) {
		return errors.New("Installation file record mismatch")
	}
	for i, f := range c.Files {
		st := p.Steps[i]
		sourceRel, e := filepath.Rel(c.Stage, st.Source)
		if e != nil || sourceRel == ".." || strings.HasPrefix(sourceRel, ".."+string(os.PathSeparator)) {
			return errors.New("Installation source escaped its stage")
		}
		if _, e = safe(filepath.Dir(c.Stage), filepath.ToSlash(filepath.Join(filepath.Base(c.Stage), sourceRel))); e != nil {
			return e
		}
		dest, e := safe(c.Root, f.Rel)
		if e != nil {
			return e
		}
		if dest != st.Dest || st.DestRoot != c.Root || st.SourceRoot != c.Stage || st.Source != f.Source || f.Hash != st.Hash || f.Size != st.Size {
			return errors.New("Installation boundaries changed")
		}
		if f.Kind == "assets" {
			if !strings.HasPrefix(f.Rel, "CustomAssets/") || blockedAsset(f.Rel) {
				return errors.New("Invalid installed asset path")
			}
		} else if !allowed(f.Kind, f.Rel) || (strings.ToLower(filepath.Ext(f.Rel)) != ".json" && strings.ToLower(filepath.Ext(f.Rel)) != ".png") {
			return errors.New("Invalid installed save path")
		}
		if f.Temp != "" && (filepath.Dir(f.Temp) != filepath.Dir(dest) || filepath.Base(f.Temp) != fmt.Sprintf(".wlstudio-install-%s-%d.new", p.ID, i)) {
			return errors.New("Invalid installation temporary path")
		}
		if f.Hold != "" && (filepath.Dir(f.Hold) != filepath.Dir(dest) || filepath.Base(f.Hold) != fmt.Sprintf(".wlstudio-install-%s-%d.old", p.ID, i)) {
			return errors.New("Invalid installation holding path")
		}
		if f.BeforeHash != "" {
			want := filepath.Join(filepath.Dir(filepath.Dir(c.Stage)), "recovery", "install-"+p.ID, filepath.FromSlash(f.Rel))
			if f.Backup != want {
				return errors.New("Invalid installation backup path")
			}
			if _, e = safe(filepath.Dir(filepath.Dir(c.Stage)), filepath.ToSlash(filepath.Join("recovery", "install-"+p.ID, f.Rel))); e != nil {
				return e
			}
		}
	}
	return nil
}
func (s *Studio) reserveInstall() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.installBusy || s.scan.Running || len(s.startupRecovery) > 0 {
		return errors.New("Finish the current scan or installation first")
	}
	s.installBusy = true
	return nil
}
func (s *Studio) releaseInstall() { s.mu.Lock(); s.installBusy = false; s.mu.Unlock() }
func (s *Studio) startInstallCommit(id string) (Job, error) {
	if gameRunning() {
		return Job{}, errors.New("Close Wild Life before installing content")
	}
	s.mu.Lock()
	p, ok := s.plans[id]
	if !ok || p.Install == nil || p.Install.Root != s.config.Library {
		s.mu.Unlock()
		return Job{}, errors.New("Installation preview expired. Prepare it again")
	}
	s.mu.Unlock()
	return s.startInstallJob("installcommit", func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		if e := s.reserveInstall(); e != nil {
			return nil, e
		}
		defer s.releaseInstall()
		s.mu.Lock()
		current, exists := s.plans[id]
		valid := exists && current.Install != nil && current.Install.Root == s.config.Library
		if valid {
			delete(s.plans, id)
		}
		s.mu.Unlock()
		if !valid || current.Install.Root != p.Install.Root {
			return nil, errors.New("Installation preview expired")
		}
		r, e := s.commitInstall(ctx, p, progress)
		if e != nil {
			return nil, e
		}
		s.finishInstallStage(p.Install.Stage)
		warning := ""
		if e = s.recordPackageInstallation(r, false); e != nil {
			warning = "Content installed, but the package status could not be saved: " + e.Error()
		}
		return map[string]any{"recordID": p.ID, "install": installSummary(r.Install), "installed": true, "packageWarning": warning}, nil
	})
}
func (s *Studio) finishInstallStage(stage string) {
	s.mu.Lock()
	uploadDir := ""
	for id, session := range s.installs {
		if session.Dir == stage {
			uploadDir = session.UploadDir
			delete(s.installs, id)
		}
	}
	s.mu.Unlock()
	os.RemoveAll(stage)
	if uploadDir != "" {
		os.RemoveAll(uploadDir)
	}
}
func (s *Studio) commitInstall(ctx context.Context, p Plan, progress func(int, int, string) error) (Plan, error) {
	c := p.Install
	for i := range c.Files {
		f := &c.Files[i]
		dest := p.Steps[i].Dest
		f.Temp = filepath.Join(filepath.Dir(dest), fmt.Sprintf(".wlstudio-install-%s-%d.new", p.ID, i))
		if f.BeforeHash != "" {
			f.Hold = filepath.Join(filepath.Dir(dest), fmt.Sprintf(".wlstudio-install-%s-%d.old", p.ID, i))
		}
	}
	if e := validateInstallRecord(p); e != nil {
		return p, e
	}
	if err := s.verifyInstallLabels(p, false); err != nil {
		return p, err
	}
	for i, f := range c.Files {
		if e := progress(i, len(c.Files), "Checking reviewed file: "+f.Rel); e != nil {
			return p, e
		}
		h, e := fileHashContext(ctx, f.Source, nil)
		if e != nil || h != f.Hash {
			return p, errors.New("Staged file changed. Prepare the WL content file again")
		}
		dest, exists, e := installExisting(c.Root, f.Rel)
		if e != nil {
			return p, e
		}
		if dest != p.Steps[i].Dest {
			return p, errors.New("Destination casing changed since review")
		}
		if f.BeforeHash == "" && exists {
			return p, errors.New("A destination appeared since review. Prepare again")
		}
		if f.BeforeHash != "" {
			if !exists {
				return p, errors.New("An update destination disappeared")
			}
			h, e = fileHashContext(ctx, dest, nil)
			if e != nil || h != f.BeforeHash {
				return p, errors.New("An existing file changed since review. Prepare again")
			}
		}
	}
	if e := verifyUnpairedInstall(c); e != nil {
		return p, e
	}
	if e := verifyInstallImpact(ctx, c, progress); e != nil {
		return p, e
	}
	if e := verifyLocalInstallDependencies(ctx, c); e != nil {
		return p, e
	}
	for _, f := range c.ReusedFiles {
		dest, exists, e := installExisting(c.Root, f.Rel)
		if e != nil || !exists {
			return p, errors.New("A reused file is no longer available")
		}
		h, e := fileHashContext(ctx, dest, nil)
		if e != nil || h != f.Hash {
			return p, errors.New("A reused file changed since review. Prepare again")
		}
	}
	if e := ctx.Err(); e != nil {
		return p, e
	}
	if gameRunning() {
		return p, errors.New("Close Wild Life before installing content")
	}
	p.Status = "applying"
	if e := s.journal(p); e != nil {
		return p, e
	}
	labelsApplied := false
	fail := func(cause error) (Plan, error) {
		e := rollbackInstall(p)
		if labelsApplied {
			if labelErr := s.applyInstallLabels(p, true); labelErr != nil {
				e = fmt.Errorf("%v; labels: %w", e, labelErr)
			}
		}
		p.Status = "rolled back"
		if e != nil {
			p.Status = "recovery required"
			cause = fmt.Errorf("%v; recovery: %v", cause, e)
		}
		p.Error = cause.Error()
		s.journal(p)
		if e == nil {
			os.RemoveAll(installCheckpointDir(p))
			s.finishInstallStage(c.Stage)
		}
		return p, cause
	}
	for i := range c.Files {
		f := &c.Files[i]
		dest := p.Steps[i].Dest
		if e := progress(i, len(c.Files), "Installing "+f.Rel); e != nil {
			return fail(e)
		}
		if f.BeforeHash != "" {
			if e := progress(i, len(c.Files), "Backing up existing "+f.Rel); e != nil {
				return fail(e)
			}
			h, _, e := copyInstallFile(ctx, dest, f.Backup, nil)
			if e != nil {
				return fail(e)
			}
			if h != f.BeforeHash {
				return fail(errors.New("Existing file changed while its backup was created"))
			}
			if _, e = verifyVersion(f.Backup, f.BeforeHash); e != nil {
				return fail(e)
			}
		}
		h, _, e := copyInstallFile(ctx, f.Source, f.Temp, func(n int64) error {
			return progress(i, len(c.Files), fmt.Sprintf("Installing %s · %d / %d bytes", f.Rel, n, f.Size))
		})
		if e != nil {
			return fail(e)
		}
		if h != f.Hash {
			return fail(errors.New("Installation copy verification failed"))
		}
		f.Phase = "ready"
		if e = checkpointInstallFile(p, i); e != nil {
			return fail(e)
		}
		if f.BeforeHash != "" {
			if e = renameDirectoryNoReplace(dest, f.Hold); e != nil {
				return fail(e)
			}
			h, e = fileHash(f.Hold)
			if e != nil || h != f.BeforeHash {
				return fail(errors.New("Existing file changed during the update; its copies were retained"))
			}
		}
		if e = ctx.Err(); e != nil {
			return fail(e)
		}
		if e = renameDirectoryNoReplace(f.Temp, dest); e != nil {
			return fail(e)
		}
		f.Phase = "installed"
		if e = checkpointInstallFile(p, i); e != nil {
			return fail(e)
		}
	}
	if e := ctx.Err(); e != nil {
		return fail(e)
	}
	if err := s.applyInstallLabels(p, false); err != nil {
		return fail(err)
	}
	labelsApplied = true
	p.Status = "complete"
	if e := s.journal(p); e != nil {
		return fail(e)
	}
	for _, f := range c.Files {
		if f.Hold != "" {
			_ = removeWithSurvivor(f.Hold, f.Backup, f.BeforeHash)
		}
	}
	os.RemoveAll(installCheckpointDir(p))
	s.updateInstallIndex(p, false)
	return p, nil
}

func removeInstallTemporary(p, hash string) error {
	if p == "" {
		return nil
	}
	if _, e := os.Lstat(p); os.IsNotExist(e) {
		return nil
	}
	h, e := fileHash(p)
	if e != nil {
		return e
	}
	if h != hash {
		return errors.New("Temporary installation file changed; it was retained")
	}
	return os.Remove(p)
}

// A missing unique .new file in a ready record proves its no-replace rename
// published the installed file. If it still exists, any destination is not ours.
func installPublished(f InstallFile) bool {
	if f.Phase == "installed" {
		return true
	}
	if f.Phase != "ready" {
		return false
	}
	_, e := os.Lstat(f.Temp)
	return os.IsNotExist(e)
}
func rollbackInstall(p Plan) error {
	if e := loadInstallCheckpoints(p); e != nil {
		return e
	}
	if e := validateInstallRecord(p); e != nil {
		return e
	}
	c := p.Install
	kept := map[string]bool{}
	if len(c.KeptAssets) > 0 {
		for _, rel := range c.KeptAssets {
			kept[strings.ToLower(rel)] = true
		}
	}
	// Fail before changing a single live file if any restore slot conflicts.
	for i, f := range c.Files {
		if c.UndoRoot != "" && !kept[strings.ToLower(f.Rel)] {
			survivor, e := undoInstallCopy(p, f)
			if e != nil {
				return e
			}
			if _, e = verifyVersion(survivor, f.Hash); e != nil {
				return e
			}
		}
		if f.BeforeHash == "" || kept[strings.ToLower(f.Rel)] {
			continue
		}
		dest := p.Steps[i].Dest
		temp := dest + ".wlstudio-restore-" + p.ID
		if _, er := os.Lstat(temp); !os.IsNotExist(er) {
			if _, er = verifyVersion(temp, f.BeforeHash); er != nil {
				return fmt.Errorf("Restore slot occupied · %s. Live files preserved", temp)
			}
		}
	}
	for i := len(c.Files) - 1; i >= 0; i-- {
		f := c.Files[i]
		if kept[strings.ToLower(f.Rel)] {
			continue
		}
		dest := p.Steps[i].Dest
		_, exists, e := installExisting(c.Root, f.Rel)
		if e != nil {
			return e
		}
		dh := ""
		if exists {
			dh, e = fileHash(dest)
			if e != nil {
				return e
			}
		}
		if f.BeforeHash == "" {
			if exists && installPublished(f) {
				if dh != f.Hash {
					return fmt.Errorf("Installed file changed; retained: %s", f.Rel)
				}
				if c.UndoRoot != "" {
					survivor, er := undoInstallCopy(p, f)
					if er != nil {
						return er
					}
					e = removeWithSurvivor(dest, survivor, f.Hash)
				} else {
					e = os.Remove(dest)
				}
				if e != nil {
					return e
				}
			}
			if e = removeInstallTemporary(f.Temp, f.Hash); e != nil {
				return e
			}
			continue
		}
		if exists && dh == f.BeforeHash {
			if f.Hold != "" {
				if _, er := os.Stat(f.Hold); er == nil {
					h, er := fileHash(f.Hold)
					if er != nil {
						return er
					}
					if h != f.Hash && h != f.BeforeHash {
						return errors.New("Holding copy changed; both copies retained")
					}
					os.Remove(f.Hold)
				}
			}
			if e = removeInstallTemporary(f.Temp, f.Hash); e != nil {
				return e
			}
			continue
		}
		if exists && (!installPublished(f) || dh != f.Hash) {
			return fmt.Errorf("Update destination changed; copies retained: %s", f.Rel)
		}
		original := f.Backup
		if f.Hold != "" {
			if h, er := fileHash(f.Hold); er == nil {
				if h == f.BeforeHash {
					original = f.Hold
				} else if h != f.Hash {
					return errors.New("Original changed during replacement; holding and backup copies retained")
				}
			}
		}
		h, er := fileHash(original)
		if er != nil || h != f.BeforeHash {
			return fmt.Errorf("Original backup unavailable; installed file retained: %s", f.Rel)
		}
		// Stage a synced copy first. A failed publish keeps the live file and
		// backup. A complete stage from an earlier attempt is safe to reuse.
		temp := dest + ".wlstudio-restore-" + p.ID
		if _, er = os.Lstat(temp); os.IsNotExist(er) {
			if _, _, e = copyInstallFile(context.Background(), original, temp, nil); e != nil {
				return e
			}
		}
		if _, e = verifyVersion(temp, f.BeforeHash); e != nil {
			return e
		}
		if exists {
			if _, e = verifyVersion(dest, f.Hash); e != nil {
				return e
			}
			if c.UndoRoot != "" {
				survivor, er := undoInstallCopy(p, f)
				if er != nil {
					return er
				}
				if _, er = verifyVersion(survivor, f.Hash); er != nil {
					return er
				}
			}
			e = os.Rename(temp, dest)
		} else {
			e = renameDirectoryNoReplace(temp, dest)
		}
		if e != nil {
			return e
		}
		if _, e = verifyVersion(dest, f.BeforeHash); e != nil {
			return e
		}
		if original == f.Hold {
			if e = removeWithSurvivor(original, dest, f.BeforeHash); e != nil {
				return e
			}
		}
		if e = removeInstallTemporary(f.Temp, f.Hash); e != nil {
			return e
		}
		if f.Hold != "" {
			if h, er := fileHash(f.Hold); er == nil && h == f.Hash {
				os.Remove(f.Hold)
			}
		}
	}
	return nil
}
