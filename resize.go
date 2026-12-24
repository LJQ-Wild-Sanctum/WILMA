package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type resizeRecord struct {
	ID, Root, Date string
	Changes        []wsChange
	Done           bool
}

func (r resizeRecord) file(dir string) string { return filepath.Join(dir, "resize-"+r.ID+".json") }
func (r resizeRecord) hold() string {
	return filepath.Join(filepath.Dir(r.Root), "WILMA-Textures-"+r.ID)
}
func (r resizeRecord) original(i int) string {
	return filepath.Join(r.hold(), fmt.Sprintf("%05d.orig", i))
}
func resizedPath(root, rel string) (string, error) {
	ext := strings.ToLower(filepath.Ext(rel))
	if !strings.HasPrefix(rel, "CustomAssets/") || strings.Contains(rel, "\\") || filepath.ToSlash(filepath.Clean(rel)) != rel || (ext != ".png" && ext != ".jpg" && ext != ".jpeg") {
		return "", errors.New("Invalid texture path")
	}
	if root == "" {
		return "", errors.New("Connect the game folder")
	}
	p, e := safe(root, rel)
	if e != nil {
		return "", e
	}
	cur := root
	for _, seg := range strings.Split(rel, "/") {
		if validName(seg) != nil {
			return "", errors.New("Unsupported texture name")
		}
		cur = filepath.Join(cur, seg)
		st, err := os.Lstat(cur)
		if err != nil || st.Mode()&(os.ModeIrregular|os.ModeSymlink) != 0 || cur == p && !st.Mode().IsRegular() {
			return "", wsBlock(err, cur)
		}
	}
	return p, nil
}
func loadResize(s snapshot, id string) (resizeRecord, error) {
	r := resizeRecord{ID: id}
	if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return r, errors.New("Invalid resize ID")
	}
	b, e := os.ReadFile(r.file(s.dir))
	if e != nil {
		return r, e
	}
	if json.Unmarshal(b, &r) != nil || r.ID != id || r.Root != s.root || len(r.Changes) < 1 || len(r.Changes) > 500 {
		return r, errors.New("Connect the original library")
	}
	return r, nil
}
func resizeHistory(s snapshot) ([]resizeRecord, error) {
	a := []resizeRecord{}
	rows, e := os.ReadDir(s.dir)
	if e != nil {
		return nil, e
	}
	for _, f := range rows {
		n := f.Name()
		if strings.HasPrefix(n, "resize-") && strings.HasSuffix(n, ".json") {
			r, e := loadResize(s, n[7:len(n)-5])
			if e == nil {
				a = append(a, r)
			}
		}
	}
	sort.Slice(a, func(i, j int) bool { return a[i].Date > a[j].Date })
	return a, nil
}
func (r *resizeRecord) begin(s snapshot) error {
	r.Root = s.root
	r.ID = uid()
	r.Date = time.Now().UTC().Format(time.RFC3339Nano)
	if e := os.Mkdir(r.hold(), 0700); e != nil {
		r.ID = ""
		return e
	}
	return nil
}

// Standalone single-image transaction, sharing the same preparation path.
func (r *resizeRecord) write(s snapshot, rel string, b, out []byte) error {
	if r.ID != "" {
		return errors.New("This texture transaction is already sealed")
	}
	if e := r.prepare(s, rel, b, out); e != nil {
		return e
	}
	if e := r.seal(s); e != nil {
		return e
	}
	return r.applyPrepared(context.Background(), s, func(string) {})
}
func (r resizeRecord) restore(s snapshot, show wsProgress) error {
	if gameRunning() {
		return errors.New("Close Wild Life before restoring")
	}
	st, e := os.Lstat(r.hold())
	if e != nil || !st.IsDir() || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return wsBlock(e, r.hold())
	}
	var work []int
	for i, c := range r.Changes {
		show("Checking backups · " + c.Path)
		p, e := resizedPath(s.root, c.Path)
		if e != nil {
			return e
		}
		hash, e := fileHash(p)
		if e != nil {
			return e
		}
		if hash == c.Before {
			continue
		}
		if hash != c.After {
			return fmt.Errorf("Later edit detected · %s. Restore manually from %s", c.Path, r.hold())
		}
		if h, e := fileHash(r.original(i)); e != nil || h != c.Before {
			return errors.New("Backup verification failed")
		}
		work = append(work, i)
	}
	// Persist the pending state before any live replacement. The hashes in
	// Changes are also the resume cursor after a crash between files.
	r.Done = false
	if e = atomicJSON(r.file(s.dir), r); e != nil {
		return e
	}
	for _, i := range work {
		c := r.Changes[i]
		show("Restoring · " + c.Path)
		p, e := resizedPath(s.root, c.Path)
		if e != nil {
			return e
		}
		b, e := wsRead(r.original(i))
		if e != nil || wsSum(b) != c.Before || gameRunning() {
			return errors.New("Restore paused. Check backups and close Wild Life")
		}
		if e = wsSwap(p, c.After, b); e != nil {
			return e
		}
	}
	for _, c := range r.Changes {
		path, er := resizedPath(s.root, c.Path)
		if er != nil {
			return er
		}
		if _, er = verifyVersion(path, c.Before); er != nil {
			return er
		}
	}
	r.clearPrepared()
	return renameDirectoryNoReplace(r.file(s.dir), r.file(s.dir)+".restored")
}
func resizeRun(ctx context.Context, s snapshot, q workshopReq, show wsProgress) (r wsExport, err error) {
	if !q.Closed || gameRunning() || q.Format != "same" || q.Limit == 0 || q.Action != "resize" {
		return r, errors.New("Close Wild Life and use the original file format")
	}
	past, e := resizeHistory(s)
	if e != nil {
		return r, e
	}
	for _, x := range past {
		if !x.Done {
			return r, errors.New("Finish the interrupted resize in Restore textures first")
		}
	}
	var log resizeRecord
	r, err = wsProcess(ctx, s, q, show, &log)
	if log.ID != "" && len(log.Changes) > 0 {
		if err == nil {
			err = ctx.Err()
		}
		if err == nil && q.Token != "" {
			// Recheck the approved affected saves after long image preparation.
			_, err = reviewTextureImpact(ctx, s, q, show)
		}
		if err != nil {
			log.cancelPreparation(s)
			return wsExport{}, fmt.Errorf("No installed files changed. %w", err)
		}
		if err = log.seal(s); err != nil {
			return wsExport{}, fmt.Errorf("No installed files changed. Preserve prepared copies in %s · %w", log.hold(), err)
		}
		err = log.applyPrepared(ctx, s, show)
		if err == nil {
			log.Done = true
			err = atomicJSON(log.file(s.dir), log)
		}
		if err != nil {
			if e = log.restore(s, show); e != nil {
				return r, fmt.Errorf("%v. Check Restore textures and %s · %v", err, log.hold(), e)
			}
			return r, fmt.Errorf("%v. Originals restored", err)
		}
		r.Folder = log.hold()
	}
	return
}
