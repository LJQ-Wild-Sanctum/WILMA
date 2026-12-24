package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func pendingChange(p Plan) bool {
	if pendingDeletionRecovery(p) {
		return true
	}
	switch p.Status {
	case "applying", "undoing", "recovery required", "deleting", "purging", "purge incomplete":
		return true
	}
	return false
}
func (s *Studio) profileProblem(name string, e error) {
	s.profileFaults = append(s.profileFaults, StartupRecovery{ID: name, Status: "Profile unavailable", Kind: "inspect", Root: s.dir, Error: fmt.Sprintf("Preserve %s and restore a verified profile copy with WILMA closed. %v", name, e)})
	s.startupRecovery = s.profileFaults
}

// Inspect Optimise journals independently of the visible backup list. A torn
// record is a reason to block writes, never evidence of a finished operation.
func (s *Studio) optimisePending() []StartupRecovery {
	list := []StartupRecovery{}
	entries, e := os.ReadDir(s.dir)
	if e != nil {
		return []StartupRecovery{{Kind: "inspect", Root: s.dir, Error: e.Error()}}
	}
	for _, f := range entries {
		name := f.Name()
		if !(strings.HasPrefix(name, "asset-merge-") || strings.HasPrefix(name, "resize-")) || !strings.HasSuffix(name, ".json") {
			continue
		}
		row := StartupRecovery{ID: name, Kind: "inspect", Status: "Unreadable recovery record", Root: s.dir, Error: "Keep the profile record and sibling manifest. Inspect both before restoring a verified record."}
		var rec struct {
			ID, Root string
			Done     bool
		}
		info, err := os.Lstat(filepath.Join(s.dir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() > 128<<20 {
			list = append(list, row)
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil || json.Unmarshal(raw, &rec) != nil || !validBackupID(rec.ID) || !filepath.IsAbs(rec.Root) {
			list = append(list, row)
			continue
		}
		snap := snapshot{root: rec.Root, dir: s.dir}
		b, err := backupRecord(snap, name)
		if err != nil {
			list = append(list, row)
			continue
		}
		if rec.Done {
			continue
		}
		row.Kind = b.Kind
		row.ID = b.ID
		row.Root = rec.Root
		row.Error = b.Folder
		row.Status = "Interrupted " + b.Kind
		row.Files = b.Files
		row.Bytes = b.Bytes
		list = append(list, row)
	}
	return list
}
func (s *Studio) resumeOptimise(row StartupRecovery, show wsProgress) error {
	snap := s.snapshot()
	if snap.root == "" || snap.root != row.Root {
		return fmt.Errorf("Original library required · %s", row.Root)
	}
	if row.Kind == "resize" {
		r, e := loadResize(snap, row.ID)
		if e != nil {
			return e
		}
		if r.Done {
			return errors.New("Recovery status changed. Reopen WILMA")
		}
		return r.restore(snap, show)
	}
	p, e := wsReadPlan(s.dir, snap.root, row.ID)
	if e != nil {
		return e
	}
	if p.Done {
		return errors.New("Merge status changed. Reopen WILMA")
	}
	return wsUndo(s.dir, p, show)
}
func (s *Studio) resumeChange(p Plan) error {
	if gameRunning() {
		return errors.New("Close Wild Life before restoring")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.connectedPlan(p); e != nil {
		return e
	}
	for key, m := range p.MetaAfter {
		if current, ok := s.config.Metadata[key]; ok && current != m && current != p.MetaBefore[key] {
			return fmt.Errorf("Labels changed · %s. Kept all files", key)
		}
	}
	for key, m := range p.MetaBefore {
		if current, ok := s.config.Metadata[key]; ok && current != m && current != p.MetaAfter[key] {
			return fmt.Errorf("Original labels changed · %s", key)
		}
	}
	if p.Install != nil {
		if e := validateInstallRecord(p); e != nil {
			return e
		}
		kept, e := findSharedInstallAssets(context.Background(), p, func(int, int, string) error { return nil })
		if e != nil {
			return e
		}
		p.Install.KeptAssets = append(p.Install.KeptAssets, kept...)
	}
	if e := rollbackFiles(p); e != nil {
		p.Status = "recovery required"
		p.Error = e.Error()
		if er := s.journal(p); er != nil {
			return fmt.Errorf("%v. Journal: %w", e, er)
		}
		return e
	}
	for k := range p.MetaAfter {
		delete(s.config.Metadata, k)
	}
	if p.Action != "duplicate" {
		for k, v := range p.MetaBefore {
			s.config.Metadata[k] = v
		}
	}
	restoreFolderCovers(&s.config, p)
	if e := s.save(); e != nil {
		return e
	}
	p.Status = "rolled back"
	p.Error = ""
	return s.journal(p)
}
