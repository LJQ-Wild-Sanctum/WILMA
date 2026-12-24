package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Never use the installer archive or its short-lived stage as proof that an
// installed version is recoverable. Store a byte-verified survivor for Undo.
func undoInstallCopy(p Plan, f InstallFile) (string, error) {
	dir := filepath.Dir(filepath.Dir(p.Install.Stage))
	want := filepath.Join(dir, "recovery", "install-undo-"+p.ID)
	if !validBackupID(p.ID) || p.Install.UndoRoot != want {
		return "", errors.New("Invalid Undo copy location")
	}
	dst, _, e := installExisting(dir, "recovery/install-undo-"+p.ID+"/"+f.Rel)
	if e != nil {
		return "", e
	}
	if dst != filepath.Join(want, filepath.FromSlash(f.Rel)) {
		return "", errors.New("Undo copy destination changed. Check Recovery")
	}
	return dst, nil
}
func stageInstallUndo(ctx context.Context, p Plan, keep map[string]bool, progress func(int, int, string) error) error {
	for i, f := range p.Install.Files {
		if keep[strings.ToLower(f.Rel)] {
			continue
		}
		if e := progress(i, len(p.Install.Files), "Saving a verified Undo copy · "+f.Rel); e != nil {
			return e
		}
		dst, e := undoInstallCopy(p, f)
		if e != nil {
			return e
		}
		if _, e = os.Lstat(dst); os.IsNotExist(e) {
			// A previous interruption can leave an incomplete temporary. Never
			// overwrite an occupied path, even if an old record claims it belongs to us.
			temp := filepath.Join(filepath.Dir(dst), ".wilma-undo-"+uid()+".tmp")
			hash, n, er := copyInstallFile(ctx, p.Steps[i].Dest, temp, nil)
			if er != nil {
				return er
			}
			if hash != f.Hash || n != f.Size {
				return fmt.Errorf("File changed during Undo. Copies retained · %s", f.Rel)
			}
			if _, er = verifyVersion(temp, f.Hash); er != nil {
				return er
			}
			if er = renameDirectoryNoReplace(temp, dst); er != nil {
				return er
			}
		}
		if _, e = verifyVersion(dst, f.Hash); e != nil {
			return e
		}
	}
	return ctx.Err()
}
