package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func removeEmptyFolderRecovery(p Plan) error {
	f := p.FolderMove
	if f == nil || f.To != ".wlstudio-recovery/folders/"+p.ID {
		return errors.New("Invalid folder recovery")
	}
	base, err := folderLocation(f.Root, f.To)
	if err != nil {
		return err
	}
	dirs := []string{}
	err = filepath.WalkDir(base, func(path string, d os.DirEntry, e error) error {
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil {
			return e
		}
		if !d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return errors.New("Recovery contains additional files; they were retained")
		}
		dirs = append(dirs, path)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		if !strings.HasPrefix(dir, base) {
			return errors.New("Invalid recovery path")
		}
		if err = os.Remove(dir); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
