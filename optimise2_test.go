package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stagedTextures(t *testing.T) (snapshot, resizeRecord) {
	t.Helper()
	s := snapshot{root: t.TempDir(), dir: t.TempDir()}
	var r resizeRecord
	for _, rel := range []string{"CustomAssets/A/Floor_Albedo.png", "CustomAssets/B/Tile_BaseColor.png"} {
		live := wsPut(t, s.root, rel, "source"+rel)
		reviewErr(t, r.prepare(s, rel, []byte("source"+rel), []byte("derived"+rel)))
		if wsGet(t, live) != "source"+rel {
			t.Fatal("preparation changed a live texture")
		}
	}
	reviewErr(t, r.seal(s))
	return s, r
}

func TestOptimisePreparedCrashReplay(t *testing.T) {
	s, r := stagedTextures(t)
	func() {
		defer func() {
			if recover() != "power cut" {
				t.Fatal("interruption expected")
			}
		}()
		_ = r.applyPrepared(context.Background(), s, func(msg string) {
			if strings.HasPrefix(msg, "Installing texture 2") {
				panic("power cut")
			}
		})
	}()
	for i, c := range r.Changes {
		want := c.Before
		if i == 0 {
			want = c.After
		}
		_, e := verifyVersion(filepath.Join(s.root, c.Path), want)
		reviewErr(t, e)
	}
	loaded, e := loadResize(s, r.ID)
	reviewErr(t, e)
	if loaded.Done || len(loaded.Changes) != 2 {
		t.Fatal("intent missing")
	}
	reviewErr(t, loaded.restore(s, wsQuiet))
	for i, c := range r.Changes {
		_, e = verifyVersion(filepath.Join(s.root, c.Path), c.Before)
		reviewErr(t, e)
		if _, e = os.Lstat(r.prepared(i)); !os.IsNotExist(e) {
			t.Fatal("known staging file still present")
		}
	}
	list, e := backupList(s)
	reviewErr(t, e)
	if len(list) != 1 || list[0].State != "restored" {
		t.Fatal(list)
	}
	_, e = inspectBackup(context.Background(), s, list[0], wsQuiet)
	reviewErr(t, e)
}
func TestOptimiseRejectConflict(t *testing.T) {
	for _, which := range []string{"installed", "backup", "stage"} {
		t.Run(which, func(t *testing.T) {
			s, r := stagedTextures(t)
			path := filepath.Join(s.root, r.Changes[0].Path)
			target := map[string]string{"installed": path, "backup": r.original(0), "stage": r.prepared(0)}[which]
			reviewErr(t, os.WriteFile(target, []byte("later edit"), 0600))
			if r.applyPrepared(context.Background(), s, wsQuiet) == nil {
				t.Fatal("replaced a changed file")
			}
			r.clearPrepared()
			if wsGet(t, target) != "later edit" {
				t.Fatal("removed a later edit")
			}
			if which != "installed" {
				_, e := verifyVersion(path, r.Changes[0].Before)
				reviewErr(t, e)
			}
		})
	}
}
func TestOptimiseImpact(t *testing.T) {
	s := fixture(t)
	root := s.config.Library
	rel := "CustomAssets/Chair/Seat_BaseColor.png"
	target := reviewTexture(t, root, rel, 2048)
	save := `{"TexturePath":"Chair/Seat_BaseColor.png","Texture":"Chair/Seat_BaseColor.png"}`
	f := wsPut(t, root, "Collections/Props/Chair.json", save)
	wsPut(t, root, "MySaves/Showroom/Projects/Chair.json", save)
	wsPut(t, root, "CustomPoses/Check.json", `{"MeshPath":"Chair/missing.glb","sound":"Chair/missing.wav"}`)
	s.doScan(s.config)
	snap := s.snapshot()
	q := workshopReq{IDs: []string{"assets:" + rel}, Generation: snap.at, Limit: 1024, Quality: 92, Format: "same"}
	ctx := context.Background()
	impact, e := reviewTextureImpact(ctx, snap, q, wsQuiet)
	reviewErr(t, e)
	if len(impact.Saves) != 2 || impact.Token == "" {
		t.Fatal(impact)
	}
	q.Token = impact.Token
	links, e := wsLinkCache(ctx, snap, wsQuiet, false)
	reviewErr(t, e)
	if len(links.Issues) != 1 || len(links.Issues[0].Missing) != 2 {
		t.Fatal(links.Issues)
	}
	s.rememberLinks(snap, links)
	uses, e := s.usedBy(q.IDs[0])
	reviewErr(t, e)
	if len(uses["consumers"].([]Item)) != 2 {
		t.Fatal("reverse mapping missing")
	}
	for _, p := range []string{f, target} {
		data := wsGet(t, p)
		stamp, e := os.Stat(p)
		reviewErr(t, e)
		modified := strings.ReplaceAll(data, "Chair", "Other")
		if p == target {
			modified = data[:len(data)-1] + "x"
		}
		overwrite := func(content string) {
			reviewErr(t, os.WriteFile(p, []byte(content), 0600))
			reviewErr(t, os.Chtimes(p, stamp.ModTime(), stamp.ModTime()))
		}
		overwrite(modified)
		if _, e = reviewTextureImpact(ctx, snap, q, wsQuiet); e == nil {
			t.Fatal("same-stamp change missed", p)
		}
		overwrite(data)
	}
	_, e = reviewTextureImpact(ctx, snap, q, wsQuiet)
	reviewErr(t, e)
	wsPut(t, root, "CustomPoses/Added.json", save)
	if _, e = reviewTextureImpact(ctx, snap, q, wsQuiet); e == nil {
		t.Fatal("new save missed")
	}
	wsPut(t, root, "CustomPoses/Added.json", "{")
	s.doScan(s.config)
	snap = s.snapshot()
	q.Generation = snap.at
	q.Token = ""
	if _, e = reviewTextureImpact(ctx, snap, q, wsQuiet); e == nil {
		t.Fatal("unreadable save ignored")
	}
}
func TestOptimiseRetirementDependencies(t *testing.T) {
	for _, rel := range []string{"Collections/New.json", "CustomAssets/Other/new.gltf"} {
		t.Run(rel, func(t *testing.T) {
			s, p, b, q := sampleBackup(t)
			wsPut(t, s.root, rel, `{"texture":"Bay\u0020(1)/Textures/A.png"}`)
			n, e := deleteBackup(context.Background(), s, q, wsQuiet)
			if e == nil || n != 0 || !strings.Contains(e.Error(), rel) {
				t.Fatal(n, e)
			}
			if wsGet(t, filepath.Join(b.Folder, "Assets/Textures/A.png")) != "text" {
				t.Fatal("backup missing")
			}
			_, e = wsReadPlan(s.dir, s.root, p.ID)
			reviewErr(t, e)
		})
	}
}
func TestOptimiseKeeperChangedDuringCommit(t *testing.T) {
	root, dir, save, p := wsStart(t)
	e := wsApply(dir, p, func(msg string) {
		if strings.HasPrefix(msg, "Verifying kept folder") {
			wsPut(t, root, "CustomAssets/Bay/Textures/A.png", "later edit")
		}
	})
	if e == nil || wsGet(t, save) != wsExample || wsGet(t, filepath.Join(root, "CustomAssets/Bay (1)/Textures/A.png")) != "text" {
		t.Fatal("lost rollback", e)
	}
}
