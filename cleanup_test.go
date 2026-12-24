package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleBackup(t *testing.T) (snapshot, wsPlan, backupInfo, workshopReq) {
	t.Helper()
	root, dir, _, p := wsStart(t)
	if e := wsApply(dir, p, wsQuiet); e != nil {
		t.Fatal(e)
	}
	s := snapshot{root: root, dir: dir}
	list, e := backupList(s)
	if e != nil || len(list) != 1 || list[0].State != "ready" || list[0].Warning != "" {
		t.Fatal(e, list)
	}
	b := list[0]
	return s, p, b, workshopReq{ID: p.ID, Token: b.Token, Closed: true, Verified: true}
}
func TestCleanupVerifiedBackupOnly(t *testing.T) {
	s, p, b, q := sampleBackup(t)
	save := filepath.Join(s.root, p.Changes[0].Path)
	current := wsGet(t, save)
	other := wsPut(t, filepath.Dir(s.root), "WILMA-Recovery-other/Assets/1", "untouched")
	n, e := deleteBackup(context.Background(), s, q, wsQuiet)
	if e != nil || n < b.Bytes || b.Bytes != int64(4+len(wsExample)) {
		t.Fatal(e, b.Bytes, n)
	}
	if _, e = os.Stat(wsHold(p)); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e = wsReadPlan(s.dir, s.root, p.ID); e == nil {
		t.Fatal("old Undo still active")
	}
	if wsGet(t, save) != current || wsGet(t, other) != "untouched" || wsGet(t, filepath.Join(s.root, "CustomAssets/Bay/Textures/A.png")) != "text" {
		t.Fatal("installed file affected")
	}
	if _, e = deleteBackup(context.Background(), s, q, wsQuiet); e == nil {
		t.Fatal("stale confirmation accepted")
	}
}
func TestCleanupBlocksUnverified(t *testing.T) {
	for _, test := range []string{"no consent", "open game", "wrong library", "stale", "extra", "edited", "subdir", "missing live", "missing kept", "changed manifest", "save", "link", "unfinished", "stopped"} {
		t.Run(test, func(t *testing.T) {
			s, p, b, q := sampleBackup(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch test {
			case "no consent":
				q.Verified = false
			case "open game":
				q.Closed = false
			case "wrong library":
				s.root = t.TempDir()
			case "stale":
				q.Token = "x"
			case "extra":
				wsPut(t, b.Folder, "notes.txt", "own")
			case "edited":
				wsPut(t, b.Folder, "Assets/Textures/A.png", "xxxx")
			case "subdir":
				wsPut(t, b.Folder, "Assets/other/x.txt", "test")
			case "missing live":
				os.Remove(filepath.Join(s.root, p.Changes[0].Path))
			case "missing kept":
				os.Remove(filepath.Join(s.root, "CustomAssets/Bay/Textures/A.png"))
			case "changed manifest":
				wsPut(t, b.Folder, "manifest.json", "{}")
			case "save":
				wsPut(t, b.Folder, "save-0.json", strings.Repeat("x", len(wsExample)))
			case "link":
				path := filepath.Join(b.Folder, "Assets/Textures/A.png")
				os.Remove(path)
				if e := os.Symlink(filepath.Join(s.root, "CustomAssets/Bay/Textures/A.png"), path); e != nil {
					t.Skip(e)
				}
			case "unfinished":
				rec, _ := wsReadPlan(s.dir, s.root, p.ID)
				rec.Done = false
				atomicJSON(b.journal, rec)
				u, _ := backupRecord(s, filepath.Base(b.journal))
				q.Token = u.Token
			case "stopped":
				cancel()
			}
			if _, e := deleteBackup(ctx, s, q, wsQuiet); e == nil {
				t.Fatal("accepted unsafe deletion")
			}
			for _, path := range []string{b.journal, filepath.Join(b.Folder, "save-0.json"), filepath.Join(b.Folder, "Assets/Textures/A.png")} {
				if _, e := os.Lstat(path); e != nil {
					t.Fatal(e)
				}
			}
		})
	}
}
func TestCleanupAfterUndo(t *testing.T) {
	s, p, _, _ := sampleBackup(t)
	if e := wsUndo(s.dir, p, wsQuiet); e != nil {
		t.Fatal(e)
	}
	list, _ := backupList(s)
	if len(list) != 1 || list[0].State != "restored" {
		t.Fatal(list)
	}
	if _, e := deleteBackup(context.Background(), s, workshopReq{ID: p.ID, Token: list[0].Token, Closed: true, Verified: true}, wsQuiet); e != nil {
		t.Fatal(e)
	}
	if wsGet(t, filepath.Join(s.root, p.Changes[0].Path)) != wsExample || wsGet(t, filepath.Join(s.root, "CustomAssets/Bay (1)/Textures/A.png")) != "text" {
		t.Fatal("restored files touched")
	}
}
func TestCleanupResume(t *testing.T) {
	s, _, b, q := sampleBackup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, e := deleteBackup(ctx, s, q, func(v string) {
		if strings.HasPrefix(v, "Removing backup") {
			cancel()
		}
	})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	list, _ := backupList(s)
	if len(list) != 1 || list[0].State != "paused" {
		t.Fatal(list)
	}
	q.Token = list[0].Token
	extra := wsPut(t, b.Folder, "personal.txt", "mine")
	if _, e = deleteBackup(context.Background(), s, q, wsQuiet); e == nil || wsGet(t, extra) != "mine" {
		t.Fatal("unrelated file")
	}
	os.Remove(extra)
	if _, e = deleteBackup(context.Background(), s, q, wsQuiet); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(b.Folder); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestCleanupTextures(t *testing.T) {
	root, dir, _, _ := wsStart(t)
	s := snapshot{root: root, dir: dir}
	var r resizeRecord
	rel := "CustomAssets/Bay/Textures/A.png"
	if e := r.write(s, rel, []byte("text"), []byte("new")); e != nil {
		t.Fatal(e)
	}
	r.Done = true
	if e := atomicJSON(r.file(dir), r); e != nil {
		t.Fatal(e)
	}
	list, _ := backupList(s)
	if len(list) != 1 || list[0].Bytes != 4 {
		t.Fatal(list)
	}
	if _, e := deleteBackup(context.Background(), s, workshopReq{ID: r.ID, Token: list[0].Token, Closed: true, Verified: true}, wsQuiet); e != nil {
		t.Fatal(e)
	}
	if wsGet(t, filepath.Join(root, rel)) != "new" {
		t.Fatal("installed file changed")
	}
}

func TestCleanupMultiFolder(t *testing.T) {
	root, dir, f, p := wsStart(t)
	wsPut(t, root, "CustomAssets/Bay (3)/Textures/A.png", "text")
	wsPut(t, root, "MySaves/Showroom/House.json", strings.Replace(wsExample, "Bay (1)", "Bay (3)", 1))
	p, e := wsMany(context.Background(), root, []wsPair{p.Pair, {From: "Bay (3)", To: "Bay"}}, wsQuiet, true)
	if e != nil {
		t.Fatal(e)
	}
	p.ID = uid()
	if e = wsApply(dir, p, wsQuiet); e != nil {
		t.Fatal(e)
	}
	s := snapshot{root: root, dir: dir}
	list, e := backupList(s)
	if e != nil || len(list) != 1 || list[0].Items != 2 {
		t.Fatal(e, list)
	}
	before := wsGet(t, f)
	if _, e = deleteBackup(context.Background(), s, workshopReq{ID: p.ID, Token: list[0].Token, Closed: true, Verified: true}, wsQuiet); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(wsHold(p)); !os.IsNotExist(e) || wsGet(t, f) != before {
		t.Fatal("Wrong files removed")
	}
}
