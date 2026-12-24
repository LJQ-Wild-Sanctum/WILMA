package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A recorded pathname or timestamp cannot establish that the bytes survived.
// Read the whole file, and reject replaced handles, links and special files.
func verifyVersion(path, want string) (os.FileInfo, error) {
	conflict := fmt.Errorf("File conflict at %s. The recorded bytes could not be verified. Keep both versions and check the original path", path)
	if len(want) != 64 {
		return nil, conflict
	}
	real, e := filepath.EvalSymlinks(path)
	if e != nil || !strings.EqualFold(real, filepath.Clean(path)) {
		return nil, conflict
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() {
		return nil, conflict
	}
	h, e := legacyHash(context.Background(), path, Step{}, nil, 0, 0, "")
	if e != nil || h != want || !sameVersion(path, st) {
		return nil, conflict
	}
	return st, nil
}
func sameVersion(p string, prev os.FileInfo) bool {
	cur, e := os.Lstat(p)
	return e == nil && cur.Mode().IsRegular() && os.SameFile(prev, cur) && cur.Size() == prev.Size() && cur.ModTime().Equal(prev.ModTime())
}
func setStepTime(path string, st Step) error {
	if st.Modified == 0 {
		return nil
	}
	stamp := time.Unix(0, st.Modified)
	return os.Chtimes(path, stamp, stamp)
}

func (s *Studio) connectedPlan(p Plan) error {
	check := func(root string) error {
		if root == "" || root != s.config.Library && root != s.config.Media && root != s.dir {
			return fmt.Errorf("Reconnect the original library before continuing · %s", root)
		}
		return nil
	}
	if p.Install != nil {
		if p.Install.Root != s.config.Library {
			return errors.New("Reconnect the installation library")
		}
		return nil
	}
	if p.MediaImport != nil {
		root := p.MediaImport.Root
		if root != "" && root == s.config.Media {
			return nil
		}
		for _, lib := range s.config.MediaLibraries {
			if root != "" && lib.Path == root {
				return nil
			}
		}
		return fmt.Errorf("Reconnect the Media library · %s", root)
	}
	if p.FolderMove != nil && p.FolderMove.Root != s.root(p.FolderMove.Kind) {
		return errors.New("Reconnect the original folder library")
	}
	for _, st := range p.Steps {
		if p.Action != "import" {
			if e := check(st.SourceRoot); e != nil {
				return e
			}
		}
		if e := check(st.DestRoot); e != nil {
			return e
		}
	}
	return nil
}

// An edited export is not identical to the input. Preserve the output outside
// the active index. ZIP restore inputs are temporary and can also disappear.
func undoSurvivor(p Plan, st Step, i int) (string, error) {
	if !p.MediaEdit && p.Action != "import" {
		return st.Source, nil
	}
	if !validBackupID(p.ID) {
		return "", errors.New("Invalid operation ID")
	}
	return safe(st.DestRoot, filepath.Join(".wlstudio-recovery", "undo", p.ID, fmt.Sprintf("%05d.orig", i)))
}
func preflightRollback(p Plan) error {
	for i, st := range p.Steps {
		if e := checkStep(st); e != nil {
			return e
		}
		if st.QuickHash {
			return errors.New("A full content hash is required to recover this rename")
		}
		keep, e := undoSurvivor(p, st, i)
		if e != nil {
			return e
		}
		_, de := os.Lstat(st.Dest)
		if de != nil && !os.IsNotExist(de) {
			return de
		}
		if de == nil {
			if _, e = verifyVersion(st.Dest, st.Hash); e != nil {
				return e
			}
		}
		_, se := os.Lstat(keep)
		if se == nil || !os.IsNotExist(se) || p.Action == "duplicate" && !p.MediaEdit {
			if _, e = verifyVersion(keep, st.Hash); e != nil {
				return e
			}
		} else if de != nil && !p.MediaEdit && p.Action != "import" {
			return fmt.Errorf("Neither copy is accessible · %s", st.Source)
		}
	}
	return nil
}

func restoreFiles(p Plan) error {
	if e := preflightRollback(p); e != nil {
		return e
	}
	// Materialise every missing original before removing any member of a pair.
	for i, st := range p.Steps {
		if _, e := os.Lstat(st.Dest); os.IsNotExist(e) {
			continue
		}
		keep, e := undoSurvivor(p, st, i)
		if e != nil {
			return e
		}
		if _, e = os.Lstat(keep); os.IsNotExist(e) {
			if p.Action == "duplicate" && !p.MediaEdit {
				return fmt.Errorf("Original disappeared · %s", keep)
			}
			if e = copyFile(st.Dest, keep); e != nil {
				return e
			}
			if e = setStepTime(keep, st); e != nil {
				return e
			}
		}
	}
	if e := preflightRollback(p); e != nil {
		return e
	}
	for i, st := range p.Steps {
		if _, e := os.Lstat(st.Dest); os.IsNotExist(e) {
			continue
		}
		keep, e := undoSurvivor(p, st, i)
		if e != nil {
			return e
		}
		if e = removeWithSurvivor(st.Dest, keep, st.Hash); e != nil {
			return e
		}
	}
	return nil
}

func verifyKeepers(p Plan) error {
	for h, path := range p.Keepers {
		for _, st := range p.Steps {
			if strings.EqualFold(st.Source, path) {
				return errors.New("A keeper cannot also be removed")
			}
		}
		if _, e := verifyVersion(path, h); e != nil {
			return fmt.Errorf("Keeper changed. Check duplicates again · %w", e)
		}
	}
	return nil
}
