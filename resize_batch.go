package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Prepare the whole batch before a single installed file is changed. The
// verified smaller files are also our replacement files, so they don't need
// to be copied again. Staging and live files must share a volume. A failed
// rename is a stop, never a fallback to deleting a live texture.
func (r resizeRecord) prepared(i int) string {
	return filepath.Join(r.hold(), fmt.Sprintf("%05d.pending", i))
}
func (r *resizeRecord) prepare(s snapshot, rel string, b, out []byte) error {
	path, e := resizedPath(s.root, rel)
	if e != nil {
		return e
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() {
		return wsBlock(e, path)
	}
	if gameRunning() {
		return errors.New("Close Wild Life first")
	}
	if r.ID == "" {
		if e = r.begin(s); e != nil {
			return e
		}
	}
	if e = checkBackupFolder(r.hold()); e != nil {
		return e
	}
	i := len(r.Changes)
	c := wsChange{Path: rel, Before: wsSum(b), After: wsSum(out)}
	r.Changes = append(r.Changes, c)
	if e = wsWrite(r.original(i), b, 0600); e != nil {
		return e
	}
	return wsWrite(r.prepared(i), out, st.Mode().Perm())
}

// Two durable copies of the complete intent, followed by one completion
// checkpoint. Interruption needs no mutable per-file cursor. Restore compares
// the current bytes to the two hashes of each item.
func (r resizeRecord) seal(s snapshot) error {
	if e := checkBackupFolder(r.hold()); e != nil {
		return e
	}
	data, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	if e = wsWrite(filepath.Join(r.hold(), "manifest.json"), data, 0600); e != nil {
		return e
	}
	return wsWrite(r.file(s.dir), data, 0600)
}
func (r resizeRecord) applyPrepared(ctx context.Context, s snapshot, show wsProgress) error {
	for i, c := range r.Changes {
		if err := ctx.Err(); err != nil {
			return err
		}
		show(fmt.Sprintf("Installing texture %d / %d · %s", i+1, len(r.Changes), c.Path))
		path, e := resizedPath(s.root, c.Path)
		if e != nil {
			return e
		}
		if _, e = verifyVersion(r.original(i), c.Before); e != nil {
			return e
		}
		stage := r.prepared(i)
		tmp, e := verifyVersion(stage, c.After)
		if e != nil {
			return e
		}
		live, e := verifyVersion(path, c.Before)
		if e != nil {
			return e
		}
		if gameRunning() || !sameVersion(stage, tmp) || !sameVersion(path, live) {
			return fmt.Errorf("Close Wild Life and recheck %s. File identity could not be confirmed", c.Path)
		}
		if e = os.Rename(stage, path); e != nil {
			return e
		}
		if _, e = verifyVersion(path, c.After); e != nil {
			return e
		}
	}
	return nil
}

// Remove only known, uninstalled generated images. Keep every unknown entry
// for inspection. Complete and restored records never depend on these files.
func (r resizeRecord) clearPrepared() {
	if checkBackupFolder(r.hold()) != nil {
		return
	}
	for i, c := range r.Changes {
		name := r.prepared(i)
		if st, e := verifyVersion(name, c.After); e == nil && sameVersion(name, st) {
			_ = os.Remove(name)
		}
	}
}
func (r resizeRecord) cancelPreparation(s snapshot) {
	r.clearPrepared()
	if checkBackupFolder(r.hold()) != nil {
		return
	}
	for i, c := range r.Changes {
		if path, e := resizedPath(s.root, c.Path); e == nil {
			_ = removeWithSurvivor(r.original(i), path, c.Before)
		}
	}
	_ = os.Remove(r.hold()) // succeeds only if empty
}
