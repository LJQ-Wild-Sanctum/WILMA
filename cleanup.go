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
)

// Only journals created in this profile can select a recovery directory.
// Never accept paths or file lists from the web view.
type backupInfo struct {
	ID, Kind, Date, Folder, State, Token, Warning string
	Bytes                                         int64
	Items, Files                                  int
	Detail                                        []string
	journal                                       string
	changes                                       []wsChange
	pairs                                         []wsPair
	expected                                      []byte
}
type cleanupEntry struct {
	verified   os.FileInfo // Only for this pass. A resumed deletion hashes remaining files again.
	Path, Hash string
	Size       int64
	Dir        bool
}
type cleanupReceipt struct {
	Journal string
	Files   []cleanupEntry
}

func validBackupID(id string) bool {
	return len(id) == 32 && strings.Trim(id, "0123456789abcdef") == ""
}
func backupRecord(s snapshot, name string) (b backupInfo, err error) {
	invalid := errors.New("Unrecognised backup record")
	base := name
	b.State = "ready"
	if strings.HasSuffix(base, ".discarding") {
		base = strings.TrimSuffix(base, ".discarding")
		b.State = "paused"
	}
	if strings.HasSuffix(base, ".restored") {
		base = strings.TrimSuffix(base, ".restored")
		if b.State != "paused" {
			b.State = "restored"
		}
	}
	if !strings.HasSuffix(base, ".json") {
		return b, invalid
	}
	switch {
	case strings.HasPrefix(base, "asset-merge-"):
		b.Kind = "merge"
		b.ID = strings.TrimSuffix(strings.TrimPrefix(base, "asset-merge-"), ".json")
	case strings.HasPrefix(base, "resize-"):
		b.Kind = "resize"
		b.ID = strings.TrimSuffix(strings.TrimPrefix(base, "resize-"), ".json")
	default:
		return b, invalid
	}
	if !validBackupID(b.ID) || !filepath.IsAbs(s.root) {
		return b, invalid
	}
	b.journal = filepath.Join(s.dir, name)
	if st, e := os.Lstat(b.journal); e != nil || !st.Mode().IsRegular() || st.Size() > 128<<20 {
		return b, invalid
	}
	raw, e := os.ReadFile(b.journal)
	if e != nil {
		return b, e
	}
	b.Token = wsSum(append([]byte(name), raw...))
	done := false
	if b.Kind == "merge" {
		var p wsPlan
		if json.Unmarshal(raw, &p) != nil || p.Root != s.root || p.ID != b.ID {
			return b, invalid
		}
		b.Folder = wsHold(p)
		b.Date = p.Date
		b.changes = p.Changes
		b.pairs = p.pairs()
		done = p.Done
		for _, pair := range b.pairs {
			if !wsName(pair.From) || !wsName(pair.To) || pair.Bytes <= 0 || len(pair.Signature) != 64 {
				return b, invalid
			}
			b.Detail = append(b.Detail, pair.From+" → "+pair.To)
			if b.State != "restored" {
				b.Bytes += pair.Bytes
				b.Files += pair.Files
			}
		}
		b.Items = len(b.pairs)
		p.Done = false
		b.expected, _ = json.MarshalIndent(p, "", "  ")
	} else {
		var r resizeRecord
		if json.Unmarshal(raw, &r) != nil || r.Root != s.root || r.ID != b.ID {
			return b, invalid
		}
		b.Folder = r.hold()
		b.Date = r.Date
		b.changes = r.Changes
		done = r.Done
		b.Items = len(r.Changes)
		r.Done = false
		b.expected, _ = json.MarshalIndent(r, "", "  ")
	}
	if len(b.changes) == 0 {
		return b, invalid
	}
	if !done && b.State == "ready" {
		b.State = "incomplete"
		b.Warning = "Finish recovery before deleting this backup."
	}
	for i, c := range b.changes {
		b.Detail = append(b.Detail, c.Path)
		if len(c.Before) != 64 {
			return b, invalid
		}
		if b.State != "paused" {
			st, e := os.Lstat(filepath.Join(b.Folder, b.saved(i)))
			if e != nil || !st.Mode().IsRegular() {
				b.Warning = "A backup file is unavailable. Check the recovery folder."
			} else {
				b.Bytes += st.Size()
				b.Files++
			}
		}
	}
	if b.State == "paused" {
		b.Files = 0
		b.Bytes = 0
		if _, e := os.Lstat(b.Folder); !os.IsNotExist(e) {
			if e = wsWalk(context.Background(), b.Folder, func(_, rel string, st os.FileInfo) error {
				if !st.IsDir() && rel != "manifest.json" {
					b.Bytes += st.Size()
					b.Files++
				}
				return nil
			}); e != nil {
				b.Warning = "Cannot check the remaining backup files."
			}
		}
	}
	return b, nil
}
func (b backupInfo) saved(i int) string {
	if b.Kind == "merge" {
		return fmt.Sprintf("save-%d.json", i)
	}
	return fmt.Sprintf("%05d.orig", i)
}
func backupList(s snapshot) ([]backupInfo, error) {
	entries, e := os.ReadDir(s.dir)
	if e != nil {
		return nil, e
	}
	list := []backupInfo{}
	for _, f := range entries {
		if !f.IsDir() {
			if b, e := backupRecord(s, f.Name()); e == nil {
				list = append(list, b)
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Date > list[j].Date })
	return list, nil
}

// Match the original operation's manifest, saved originals and full folder
// signatures before retiring Undo. Never remove an unrecognised file.
func inspectBackup(ctx context.Context, s snapshot, b backupInfo, show wsProgress) (cleanupReceipt, error) {
	var rec cleanupReceipt
	rec.Journal = filepath.Base(b.journal)
	if b.Warning != "" || b.State == "incomplete" {
		return rec, errors.New("Incomplete backup. Use recovery first")
	}
	if b.State == "paused" {
		raw, e := os.ReadFile(b.journal + ".approved")
		if e != nil || json.Unmarshal(raw, &rec) != nil || rec.Journal+".discarding" != filepath.Base(b.journal) {
			return rec, errors.New("Missing cleanup receipt. Keep the remaining files")
		}
		return rec, nil
	}
	if b.State != "ready" && b.State != "restored" {
		return rec, errors.New("Unknown backup status")
	}
	if e := checkBackupFolder(b.Folder); e != nil {
		return rec, e
	}
	names, e := os.ReadDir(b.Folder)
	if e != nil {
		return rec, e
	}
	moved := len(b.pairs)
	if b.State == "restored" {
		moved = 0
	}
	if len(names) != len(b.changes)+1+moved {
		return rec, errors.New("Unexpected or missing backup files. Nothing deleted")
	}
	m := filepath.Join(b.Folder, "manifest.json")
	if st, e := os.Lstat(m); e != nil || !st.Mode().IsRegular() {
		return rec, errors.New("Missing backup manifest")
	}
	raw, e := os.ReadFile(m)
	if e != nil || string(raw) != string(b.expected) {
		return rec, errors.New("Backup manifest changed. Nothing deleted")
	}
	rec.Files = append(rec.Files, cleanupEntry{Path: "manifest.json", Hash: wsSum(raw), Size: int64(len(raw))})
	for i, c := range b.changes {
		if ctx.Err() != nil {
			return rec, ctx.Err()
		}
		rel := b.saved(i)
		path := filepath.Join(b.Folder, rel)
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() {
			return rec, errors.New("Missing original file")
		}
		if b.State == "ready" {
			live, e := safe(s.root, c.Path)
			if e != nil {
				return rec, e
			}
			if now, e := os.Lstat(live); e != nil || !now.Mode().IsRegular() || now.Size() == 0 {
				return rec, fmt.Errorf("Check the installed file first · %s", c.Path)
			}
		}
		rec.Files = append(rec.Files, cleanupEntry{Path: rel, Hash: c.Before, Size: st.Size()})
	}
	for i := 0; i < moved; i++ {
		pair := b.pairs[i]
		name := "Assets"
		if i > 0 {
			name += fmt.Sprint(i)
		}
		dir := filepath.Join(b.Folder, name)
		if e := checkBackupFolder(dir); e != nil {
			return rec, e
		}
		list, e := wsInventory(ctx, dir)
		if e != nil {
			return rec, e
		}
		rec.Files = append(rec.Files, cleanupEntry{Path: name, Dir: true})
		sig, e := wsDigestFiles(ctx, dir, list, show, func(en wsEntry, hash string, initial os.FileInfo) {
			rec.Files = append(rec.Files, cleanupEntry{Path: name + "/" + en.Path, Hash: hash, Size: en.Size, Dir: en.Dir, verified: initial})
		})
		if e != nil {
			return rec, e
		}
		if sig != pair.Signature {
			return rec, fmt.Errorf("Backup folder changed · %s. Nothing deleted", pair.From)
		}
		keep, e := safe(s.root, "CustomAssets/"+pair.To)
		if e != nil {
			return rec, e
		}
		if e = checkBackupFolder(keep); e != nil {
			return rec, fmt.Errorf("Kept folder is missing · %s", pair.To)
		}
		for _, x := range list {
			if !x.Dir {
				st, e := os.Lstat(filepath.Join(keep, x.Path))
				if e != nil || !st.Mode().IsRegular() || st.Size() == 0 && x.Size != 0 {
					return rec, fmt.Errorf("Check the kept copy first · %s/%s", pair.To, x.Path)
				}
			}
		}
	}
	return rec, nil
}
func checkBackupFolder(p string) error {
	st, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !st.IsDir() || st.Mode()&(os.ModeIrregular|os.ModeSymlink) != 0 {
		return errors.New("Recovery folder must be a regular directory")
	}
	return nil
}

// Removal is limited to previewed file names under one verified recovery
// directory. Retire the undo record before the first removal. After an
// interruption a new confirmation is required to finish the remaining list.
func deleteBackup(ctx context.Context, s snapshot, q workshopReq, show wsProgress) (int64, error) {
	if !q.Closed || !q.Verified || q.Token == "" || gameRunning() || !validBackupID(q.ID) {
		return 0, errors.New("Test your files in game and close Wild Life first")
	}
	var b backupInfo
	for _, prefix := range []string{"asset-merge-", "resize-"} {
		for _, suffix := range []string{".json", ".json.restored", ".json.discarding", ".json.restored.discarding"} {
			row, e := backupRecord(s, prefix+q.ID+suffix)
			if e == nil && row.Token == q.Token {
				b = row
				break
			}
		}
	}
	if b.journal == "" {
		return 0, errors.New("Backup changed. Reopen Manage backups")
	}
	if e := validateLiveRecovery(s, b, show); e != nil {
		return 0, e
	}
	rec, e := inspectBackup(ctx, s, b, show)
	if e != nil {
		return 0, e
	}
	paused := b.State == "paused"
	if paused {
		if _, e = os.Lstat(b.Folder); os.IsNotExist(e) {
			return 0, finishDiscard(b.journal)
		}
	}
	if e = checkBackupFolder(b.Folder); e != nil {
		return 0, e
	}
	root, e := os.OpenRoot(b.Folder)
	if e != nil {
		return 0, e
	}
	defer root.Close()
	initial, e := root.Stat(".")
	if e != nil {
		return 0, e
	}
	byPath := map[string]cleanupEntry{}
	for _, x := range rec.Files {
		if !filepath.IsLocal(x.Path) || filepath.ToSlash(filepath.Clean(x.Path)) != x.Path || x.Path == "." || strings.ContainsAny(x.Path, ":\\") || x.Dir != (x.Hash == "") {
			return 0, errors.New("Invalid cleanup record")
		}
		if _, ok := byPath[x.Path]; ok {
			return 0, errors.New("Duplicate cleanup entry")
		}
		byPath[x.Path] = x
	}
	checked := map[string]os.FileInfo{}
	e = wsWalk(ctx, b.Folder, func(path, rel string, st os.FileInfo) error {
		x, ok := byPath[rel]
		if !ok || x.Dir != st.IsDir() || !x.Dir && st.Size() != x.Size {
			return fmt.Errorf("Unexpected backup entry · %s", rel)
		}
		if x.verified != nil && (!os.SameFile(x.verified, st) || !x.verified.ModTime().Equal(st.ModTime())) {
			return fmt.Errorf("Backup changed during verification · %s", rel)
		}
		if !x.Dir && x.verified == nil {
			show("Checking backup · " + rel)
			if hash, e := hashContext(ctx, path); e != nil || hash != x.Hash {
				return fmt.Errorf("Backup changed · %s", rel)
			}
		}
		checked[rel] = st
		return nil
	})
	if e != nil {
		return 0, e
	}
	if !paused && len(checked) != len(rec.Files) {
		return 0, errors.New("Missing backup entries")
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if gameRunning() {
		return 0, errors.New("Close Wild Life first")
	}
	if b.Kind == "merge" && !strings.Contains(filepath.Base(b.journal), ".json.restored") {
		sources := map[string]wsPair{}
		all := map[string]bool{}
		for _, pair := range b.pairs {
			sources[wsKey(pair.From)] = pair
			all[wsKey(pair.From)], all[wsKey(pair.To)] = true, true
		}
		plan := wsPlan{Root: s.root}
		if e = scanMergeConsumers(ctx, &plan, sources, all, map[string]bool{}, nil, show, false); e != nil {
			return 0, e
		}
		if len(plan.Reasons) > 0 {
			return 0, fmt.Errorf("Keep this backup. A new or uncertain dependency needs review · %s", plan.Reasons[0])
		}
	}
	if e = validateLiveRecovery(s, b, show); e != nil {
		return 0, e
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if gameRunning() {
		return 0, errors.New("Close Wild Life before removing backups")
	}
	if !paused {
		current, e := backupRecord(s, filepath.Base(b.journal))
		if e != nil || current.Token != q.Token || current.Warning != "" {
			return 0, errors.New("Backup changed during checks")
		}
		pending := b.journal + ".discarding"
		if _, e = os.Lstat(pending); !os.IsNotExist(e) {
			return 0, errors.New("Another cleanup is pending")
		}
		if e = atomicJSON(pending+".approved", rec); e != nil {
			return 0, e
		}
		if e = renameDirectoryNoReplace(b.journal, pending); e != nil {
			return 0, e
		}
		b.journal = pending
	}
	var removed int64
	for i := len(rec.Files) - 1; i >= 0; i-- {
		x := rec.Files[i]
		st := checked[x.Path]
		if st == nil {
			continue
		}
		if ctx.Err() != nil {
			return removed, ctx.Err()
		}
		p := filepath.FromSlash(x.Path)
		now, e := root.Lstat(p)
		if e != nil || !os.SameFile(st, now) || now.Mode() != st.Mode() || !x.Dir && (st.Size() != now.Size() || !st.ModTime().Equal(now.ModTime())) {
			return removed, fmt.Errorf("Cleanup paused · %s changed. Review Manage backups", x.Path)
		}
		show(fmt.Sprintf("Removing backup files · %d / %d", len(rec.Files)-i, len(rec.Files)))
		if e = root.Remove(p); e != nil {
			return removed, fmt.Errorf("Cleanup paused. Close other apps and resume under Manage backups · %w", e)
		}
		removed += x.Size
	}
	if st, e := os.Lstat(b.Folder); e != nil || !os.SameFile(st, initial) {
		return removed, errors.New("Recovery folder changed. Check Manage backups")
	}
	root.Close()
	if e = os.Remove(b.Folder); e != nil {
		return removed, e
	}
	return removed, finishDiscard(b.journal)
}
func finishDiscard(journal string) error {
	if e := os.Remove(journal); e != nil {
		return e
	}
	return os.Remove(journal + ".approved")
}

// On resume the original manifest may have already been retired. Check the
// current live result and any older chain before every cleanup attempt.
func validateLiveRecovery(s snapshot, b backupInfo, show wsProgress) error {
	restored := strings.Contains(filepath.Base(b.journal), ".json.restored")
	changed := map[string]bool{}
	for _, c := range b.changes {
		path, e := safe(s.root, c.Path)
		if e != nil {
			return e
		}
		want := c.After
		if restored {
			want = c.Before
		}
		if _, e = verifyVersion(path, want); e != nil {
			return e
		}
		changed[wsKey(c.Path)] = true
	}
	for _, pair := range b.pairs {
		name := pair.To
		if restored {
			name = pair.From
		}
		keep, e := safe(s.root, "CustomAssets/"+name)
		if e != nil {
			return e
		}
		if e = wsCheckTree(keep, pair.Signature, show); e != nil {
			return e
		}
	}
	if !restored {
		list, e := backupList(s)
		if e != nil {
			return e
		}
		for _, other := range list {
			if other.ID == b.ID || other.State == "restored" {
				continue
			}
			for _, c := range other.changes {
				if changed[wsKey(c.Path)] {
					return fmt.Errorf("Another recovery point uses %s. Restore the newest operation first", c.Path)
				}
			}
		}
	}
	return nil
}
