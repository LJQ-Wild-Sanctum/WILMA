package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func packageFixture(t *testing.T, rootName, level, asset string) string {
	t.Helper()
	data := map[string]any{"version": 18, "level": level, "props": []any{map[string]any{"MeshPath": rootName + "/Models/mesh.obj"}}, "characters": []any{map[string]any{}}}
	b, _ := json.Marshal(data)
	return archiveFixture(t, map[string][]byte{rootName + "/" + rootName + ".json": b, rootName + "/" + rootName + ".png": []byte("preview"), rootName + "/Models/mesh.obj": []byte(asset), rootName + "/Models/mesh.mtl": []byte("material"), rootName + "/Textures/texture.png": []byte("texture")})
}
func archiveFixture(t *testing.T, files map[string][]byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "content.wlsave")
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	for name, b := range files {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		w.Write(b)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	f.Close()
	return p
}
func installTestProgress(int, int, string) error { return nil }
func testInstallSession(t *testing.T, s *Studio, archive string) *InstallSession {
	t.Helper()
	id := uid()
	dir := filepath.Join(s.dir, "install-stage", id)
	os.MkdirAll(dir, 0700)
	p, e := inspectInstallPackage(context.Background(), PackageSource{Path: archive, Name: filepath.Base(archive)}, dir, installTestProgress)
	if e != nil {
		t.Fatal(e)
	}
	session := &InstallSession{ID: id, Root: s.config.Library, Dir: dir, Packages: []InstallPackage{p}}
	if s.installs == nil {
		s.installs = map[string]*InstallSession{}
	}
	s.installs[id] = session
	return session
}
func testInstallPlan(t *testing.T, s *Studio, session *InstallSession, policy string) Plan {
	t.Helper()
	pkg := session.Packages[0]
	p, e := s.buildInstallPlan(context.Background(), session, []InstallChoice{{ID: pkg.ID, Folder: pkg.Folder, Policy: policy}}, installTestProgress)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func waitInstallJob(t *testing.T, s *Studio, j Job) Job {
	t.Helper()
	return waitInstallJobWithin(t, s, j, 30*time.Second)
}
func waitInstallJobWithin(t *testing.T, s *Studio, j Job, budget time.Duration) Job {
	t.Helper()
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		r, e := s.getJob(j.ID, false)
		if e != nil {
			t.Fatal(e)
		}
		if r.Status != "running" {
			return r
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("installation job timed out")
	return Job{}
}
func TestCommunityPackageRoutingAndExactSaveBytes(t *testing.T) {
	for _, level := range []string{"", "Showroom", "NewWildLifeMap"} {
		t.Run(level, func(t *testing.T) {
			s := fixture(t)
			archive := packageFixture(t, "New Pack", level, "o new")
			session := testInstallSession(t, s, archive)
			pkg := session.Packages[0]
			if pkg.Level != level || pkg.Characters != 1 || pkg.Props != 1 || pkg.FilesCount != 5 || !pkg.HasPreview {
				t.Fatal(pkg)
			}
			p := testInstallPlan(t, s, session, "add")
			p, e := s.commitInstall(context.Background(), p, installTestProgress)
			if e != nil {
				t.Fatal(e)
			}
			save := pkg.Folder + "/New Pack.json"
			z, _ := zip.OpenReader(archive)
			for _, f := range z.File {
				if f.Name == "New Pack/New Pack.json" {
					r, _ := f.Open()
					var expected bytes.Buffer
					expected.ReadFrom(r)
					r.Close()
					actual, _ := os.ReadFile(filepath.Join(s.config.Library, filepath.FromSlash(save)))
					if !bytes.Equal(actual, expected.Bytes()) {
						t.Fatal("save bytes were changed")
					}
				}
			}
			z.Close()
			if _, e = os.Stat(filepath.Join(s.config.Library, "CustomAssets/New Pack/Models/mesh.obj")); e != nil {
				t.Fatal(e)
			}
			if _, e = s.get(itemID(pkg.Kind, save)); e != nil {
				t.Fatal("live index was not updated", e)
			}
			if p.Status != "complete" {
				t.Fatal(p.Status)
			}
		})
	}
}
func TestInstallerReusesIdenticalAndRequiresBackupForUpdates(t *testing.T) {
	s := fixture(t)
	first := testInstallSession(t, s, packageFixture(t, "New Pack", "", "old mesh"))
	p := testInstallPlan(t, s, first, "add")
	if _, e := s.commitInstall(context.Background(), p, installTestProgress); e != nil {
		t.Fatal(e)
	}
	second := testInstallSession(t, s, packageFixture(t, "New Pack", "", "new mesh"))
	pkg := second.Packages[0]
	if _, e := s.buildInstallPlan(context.Background(), second, []InstallChoice{{ID: pkg.ID, Folder: pkg.Folder, Policy: "add"}}, installTestProgress); e == nil {
		t.Fatal("update without backup accepted")
	}
	p = testInstallPlan(t, s, second, "update")
	if p.Install.Updated != 1 || p.Install.Reused != 4 || p.Install.Added != 0 {
		t.Fatal(p.Install)
	}
	p, e := s.commitInstall(context.Background(), p, installTestProgress)
	if e != nil {
		t.Fatal(e)
	}
	f := p.Install.Files[0]
	original, _ := os.ReadFile(f.Backup)
	if string(original) != "old mesh" {
		t.Fatal("backup not preserved")
	}
	s.finishInstallStage(p.Install.Stage)
	j, e := s.startInstallUndo(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	j = waitInstallJob(t, s, j)
	if j.Status != "complete" {
		t.Fatal(j.Error)
	}
	b, _ := os.ReadFile(filepath.Join(s.config.Library, "CustomAssets/New Pack/Models/mesh.obj"))
	if string(b) != "old mesh" {
		t.Fatal("updated original not restored")
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/New Pack.json")); e != nil {
		t.Fatal("reused save was removed")
	}
}
func TestInstallUndoPreservesNewAssetsSharedWithLegacySaves(t *testing.T) {
	s := fixture(t)
	session := testInstallSession(t, s, packageFixture(t, "Shared Pack", "", "mesh"))
	p := testInstallPlan(t, s, session, "add")
	p, e := s.commitInstall(context.Background(), p, installTestProgress)
	if e != nil {
		t.Fatal(e)
	}
	s.finishInstallStage(p.Install.Stage)
	put(t, s.config.Library, "MySaves/OldWildLifeMap/UsesImport.json", []byte(`{"props":[{"mesh":"Shared Pack/Models/mesh.obj"}]}`))
	j, e := s.startInstallUndo(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	j = waitInstallJob(t, s, j)
	if j.Status != "complete" {
		t.Fatal(j.Error)
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Shared Pack.json")); !os.IsNotExist(e) {
		t.Fatal("installed save not removed")
	}
	for _, n := range []string{"Models/mesh.obj", "Models/mesh.mtl", "Textures/texture.png"} {
		if _, e = os.Stat(filepath.Join(s.config.Library, "CustomAssets/Shared Pack", n)); e != nil {
			t.Fatal("shared folder was partially deleted", n)
		}
	}
}
func TestInstallUndoRemovesUnusedAssetsAndProtectsChangedSave(t *testing.T) {
	s := fixture(t)
	session := testInstallSession(t, s, packageFixture(t, "Unused Pack", "", "mesh"))
	p := testInstallPlan(t, s, session, "add")
	p, e := s.commitInstall(context.Background(), p, installTestProgress)
	if e != nil {
		t.Fatal(e)
	}
	s.finishInstallStage(p.Install.Stage)
	target := filepath.Join(s.config.Library, "Collections/Unused Pack.json")
	original, _ := os.ReadFile(target)
	os.WriteFile(target, []byte("changed"), 0600)
	j, e := s.startInstallUndo(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitInstallJob(t, s, j); done.Status != "failed" {
		t.Fatal("changed save undo accepted")
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "CustomAssets/Unused Pack/Models/mesh.obj")); e != nil {
		t.Fatal("failed undo removed an asset")
	}
	os.WriteFile(target, original, 0600)
	j, e = s.startInstallUndo(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitInstallJob(t, s, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "CustomAssets/Unused Pack/Models/mesh.obj")); !os.IsNotExist(e) {
		t.Fatal("unused asset not removed")
	}
}
func TestInstallCancellationAndDestinationRacesPreserveOtherFiles(t *testing.T) {
	s := fixture(t)
	session := testInstallSession(t, s, packageFixture(t, "Cancel Pack", "", "mesh"))
	p := testInstallPlan(t, s, session, "add")
	ctx, cancel := context.WithCancel(context.Background())
	written := 0
	_, e := s.commitInstall(ctx, p, func(done, total int, msg string) error {
		if strings.HasPrefix(msg, "Installing ") && !strings.Contains(msg, "bytes") {
			written++
			if written == 2 {
				cancel()
			}
		}
		return ctx.Err()
	})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Cancel Pack.json")); !os.IsNotExist(e) {
		t.Fatal("cancelled installation left a save")
	}
	session = testInstallSession(t, s, packageFixture(t, "Race Pack", "", "mesh"))
	p = testInstallPlan(t, s, session, "add")
	injected := false
	dest := p.Steps[0].Dest
	expected, _ := os.ReadFile(p.Steps[0].Source)
	_, e = s.commitInstall(context.Background(), p, func(done, total int, msg string) error {
		if !injected && strings.Contains(msg, "bytes") {
			injected = true
			os.WriteFile(dest, expected, 0600)
		}
		return nil
	})
	if e == nil {
		t.Fatal("occupied destination replaced")
	}
	b, _ := os.ReadFile(dest)
	if !bytes.Equal(b, expected) {
		t.Fatal("rollback removed a file it did not create")
	}
}
func TestInstallRejectsChangedReusedFileAndStage(t *testing.T) {
	s := fixture(t)
	session := testInstallSession(t, s, packageFixture(t, "Existing Pack", "", "mesh"))
	p := testInstallPlan(t, s, session, "add")
	if _, e := s.commitInstall(context.Background(), p, installTestProgress); e != nil {
		t.Fatal(e)
	}
	second := testInstallSession(t, s, packageFixture(t, "Existing Pack", "", "mesh"))
	p = testInstallPlan(t, s, second, "add")
	put(t, s.config.Library, "CustomAssets/Existing Pack/Models/mesh.obj", []byte("changed"))
	if _, e := s.commitInstall(context.Background(), p, installTestProgress); e == nil {
		t.Fatal("changed reused file accepted")
	}
	session = testInstallSession(t, s, packageFixture(t, "Stage Pack", "", "mesh"))
	p = testInstallPlan(t, s, session, "add")
	os.WriteFile(p.Steps[0].Source, []byte("changed"), 0600)
	if _, e := s.commitInstall(context.Background(), p, installTestProgress); e == nil {
		t.Fatal("changed staging payload accepted")
	}
}
func TestInstallerRejectsUnsafeAndAmbiguousArchives(t *testing.T) {
	jsonBytes := []byte(`{"version":18,"level":"","props":[],"characters":[]}`)
	for name, files := range map[string]map[string][]byte{"traversal": {"Pack/Pack.json": jsonBytes, "Pack/../outside.obj": []byte("bad")}, "absolute": {"Pack/Pack.json": jsonBytes, "/absolute.obj": []byte("bad")}, "runnable": {"Pack/Pack.json": jsonBytes, "Pack/Models/run.exe": []byte("bad")}, "case duplicate": {"Pack/Pack.json": jsonBytes, "Pack/PACK.JSON": jsonBytes}, "multiple saves": {"Pack/Pack.json": jsonBytes, "Pack/Other.json": jsonBytes}, "unknown world": {"Pack/Pack.json": []byte(`{"version":18,"level":"OtherWorld","props":[],"characters":[]}`)}, "backup": {"WLStudio-manifest.json": []byte(`{}`), "Pack/Pack.json": jsonBytes}} {
		t.Run(name, func(t *testing.T) {
			_, e := inspectInstallPackage(context.Background(), PackageSource{Path: archiveFixture(t, files), Name: "bad.zip"}, t.TempDir(), installTestProgress)
			if e == nil {
				t.Fatal("bad archive accepted")
			}
		})
	}
}
func TestInstallerCaseInsensitiveUpdatesKeepOriginalFilename(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/CASE PACK.JSON", []byte("old"))
	put(t, s.config.Library, "CustomAssets/case pack/Models/MESH.OBJ", []byte("old mesh"))
	session := testInstallSession(t, s, packageFixture(t, "Case Pack", "", "new mesh"))
	p := testInstallPlan(t, s, session, "update")
	p, e := s.commitInstall(context.Background(), p, installTestProgress)
	if e != nil {
		t.Fatal(e)
	}
	if p.Items[0] != "collections:Collections/CASE PACK.JSON" {
		t.Fatal("item ID casing mismatch", p.Items)
	}
	entries, e := os.ReadDir(filepath.Join(s.config.Library, "Collections"))
	if e != nil {
		t.Fatal(e)
	}
	matches := 0
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), "Case Pack.json") {
			matches++
			if entry.Name() != "CASE PACK.JSON" {
				t.Fatal("original filename spelling lost", entry.Name())
			}
		}
	}
	if matches != 1 {
		t.Fatal("expected exactly one updated file", matches)
	}
	current, e := os.ReadFile(filepath.Join(s.config.Library, "Collections/CASE PACK.JSON"))
	if e != nil || string(current) == "old" {
		t.Fatal("original filename did not receive new bytes", e)
	}
}
func TestDiscordShortcutValidationAndPersistence(t *testing.T) {
	s := fixture(t)
	exe := filepath.Join(t.TempDir(), "Wild Life Mod Manager.exe")
	os.WriteFile(exe, []byte("configured target"), 0600)
	c := Shortcuts{Discord: []DiscordShortcut{{Name: "Community", URL: "https://discord.gg/example123"}, {Name: "Server", URL: "https://discord.com/channels/123456789012345678/234567890123456789"}}, ModManager: exe}
	if e := s.setShortcuts(c); e != nil {
		t.Fatal(e)
	}
	loaded, e := newStudio(s.dir)
	if e != nil || loaded.config.Shortcuts.ModManager != exe || len(loaded.config.Shortcuts.Discord) != 2 {
		t.Fatal(e)
	}
	for _, u := range []string{"http://discord.gg/code", "https://discord.gg.evil.com/code", "javascript:alert(1)", "https://discord.com@evil.com/invite/code", "https://discord.gg/code?redirect=evil", "https://discord.com/channels/@me/123456789"} {
		if _, e := validDiscordURL(u); e == nil {
			t.Fatal("unsafe Discord URL accepted", u)
		}
	}
	if e := validCompanionPath(exe + " --argument"); e == nil {
		t.Fatal("command arguments accepted")
	}
}

func TestInstallerSuppliedContentPackages(t *testing.T) {
	dir := os.Getenv("WL_INSTALL_SAMPLE_DIR")
	if dir == "" {
		t.Skip("Set WL_INSTALL_SAMPLE_DIR for optional real-package checks")
	}
	cases := []struct {
		name, kind, level string
		files             int
		preview           bool
	}{
		{"RH-12 _Elephant killer_.wlsave", "collections", "", 46, true},
		{"LjQ_Caitlyn.wlsave", "collections", "", 9, false},
		{"Goblin Cave_001_v06_Maya Dirty scene_walkable.wlsave", "scenes", "Showroom", 12, true},
		{"LjQ - Backrooms Builder.wlsave", "scenes", "Showroom", 58, true},
		{"Herzha_Maya.zip", "collections", "", 12, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := fixture(t)
			source := filepath.Join(dir, tc.name)
			before, e := fileHash(source)
			if e != nil {
				t.Fatal(e)
			}
			session := testInstallSession(t, s, source)
			pkg := session.Packages[0]
			if pkg.Kind != tc.kind || pkg.Level != tc.level || pkg.FilesCount != tc.files || pkg.HasPreview != tc.preview {
				t.Fatal("package detection mismatch", pkg)
			}
			p := testInstallPlan(t, s, session, "add")
			p, e = s.commitInstall(context.Background(), p, installTestProgress)
			if e != nil {
				t.Fatal(e)
			}
			for _, st := range p.Steps {
				h, e := fileHash(st.Dest)
				if e != nil || h != st.Hash {
					t.Fatal("installed bytes differ", st.Dest)
				}
			}
			after, _ := fileHash(source)
			if before != after {
				t.Fatal("input package changed")
			}
			s.finishInstallStage(p.Install.Stage)
			j, e := s.startInstallUndo(p.ID)
			if e != nil {
				t.Fatal(e)
			}
			if done := waitInstallJob(t, s, j); done.Status != "complete" {
				t.Fatal(done.Error)
			}
			for _, f := range p.Install.Files {
				if _, e = os.Stat(filepath.Join(s.config.Library, filepath.FromSlash(f.Rel))); !os.IsNotExist(e) {
					t.Fatal("unshared installed file retained", f.Rel)
				}
			}
		})
	}
}

func TestInterruptedInstallUpdateRestoresOriginals(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/Crash Pack.json", []byte("original save"))
	put(t, s.config.Library, "CustomAssets/Crash Pack/Models/mesh.obj", []byte("original mesh"))
	session := testInstallSession(t, s, packageFixture(t, "Crash Pack", "", "new mesh"))
	p := testInstallPlan(t, s, session, "update")
	p.Status = "applying"
	for i := range p.Install.Files {
		f := &p.Install.Files[i]
		dest := p.Steps[i].Dest
		f.Temp = filepath.Join(filepath.Dir(dest), fmt.Sprintf(".wlstudio-install-%s-%d.new", p.ID, i))
		if f.BeforeHash != "" {
			f.Hold = filepath.Join(filepath.Dir(dest), fmt.Sprintf(".wlstudio-install-%s-%d.old", p.ID, i))
		}
		if f.BeforeHash != "" {
			if e := copyFile(dest, f.Backup); e != nil {
				t.Fatal(e)
			}
			if e := renameDirectoryNoReplace(dest, f.Hold); e != nil {
				t.Fatal(e)
			}
		}
		if e := copyFile(f.Source, f.Temp); e != nil {
			t.Fatal(e)
		}
		f.Phase = "ready"
		if e := checkpointInstallFile(p, i); e != nil {
			t.Fatal(e)
		}
		if e := renameDirectoryNoReplace(f.Temp, dest); e != nil {
			t.Fatal(e)
		}
	}
	// Persist a pre-publication manifest: recovery must consult the small checkpoints.
	for i := range p.Install.Files {
		p.Install.Files[i].Phase = ""
	}
	if e := s.journal(p); e != nil {
		t.Fatal(e)
	}
	if _, e := newStudio(s.dir); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(s.config.Library, "Collections/Crash Pack.json"))
	if string(b) != "original save" {
		t.Fatal("original save not restored")
	}
	b, _ = os.ReadFile(filepath.Join(s.config.Library, "CustomAssets/Crash Pack/Models/mesh.obj"))
	if string(b) != "original mesh" {
		t.Fatal("original mesh not restored")
	}
}
func TestInstallStatusRemainsResponsiveDuringWrites(t *testing.T) {
	s := fixture(t)
	session := testInstallSession(t, s, packageFixture(t, "Paused Pack", "", "mesh"))
	p := testInstallPlan(t, s, session, "add")
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	paused := false
	go func() {
		if e := s.reserveInstall(); e != nil {
			done <- e
			return
		}
		defer s.releaseInstall()
		_, e := s.commitInstall(context.Background(), p, func(_, _ int, msg string) error {
			if !paused && strings.HasPrefix(msg, "Installing ") {
				paused = true
				close(entered)
				<-release
			}
			return nil
		})
		done <- e
	}()
	<-entered
	got := make(chan struct{})
	go func() { s.snapshot(); close(got) }()
	select {
	case <-got:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("installation blocked status")
	}
	if e := s.mutationAllowed("connect"); e == nil {
		t.Fatal("concurrent library change allowed")
	}
	if e := s.mutationAllowed("canceljob"); e != nil {
		t.Fatal("cancellation blocked")
	}
	close(release)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}
func TestInstallerMultipartAuthenticationAndCleanup(t *testing.T) {
	s := fixture(t)
	url, srv, e := s.serve()
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	origin := strings.Split(url, "/?")[0]
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	r, e := client.Get(url)
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	archive := packageFixture(t, "Upload Pack", "", "mesh")
	payload, _ := os.ReadFile(archive)
	makeRequest := func(withOrigin bool) *http.Request {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, _ := mw.CreateFormFile("packages", "Upload Pack.wlsave")
		part.Write(payload)
		mw.Close()
		req, _ := http.NewRequest("POST", origin+"/api/install/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if withOrigin {
			req.Header.Set("Origin", origin)
		}
		return req
	}
	r, e = client.Do(makeRequest(false))
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("cross-origin upload accepted")
	}
	r, e = client.Do(makeRequest(true))
	if e != nil {
		t.Fatal(e)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatal(string(b))
	}
	var result struct {
		UploadID string `json:"uploadID"`
	}
	json.Unmarshal(b, &result)
	j, e := s.startInstallPrepare(nil, result.UploadID)
	if e != nil {
		t.Fatal(e)
	}
	j = waitInstallJob(t, s, j)
	if j.Status != "complete" {
		t.Fatal(j.Error)
	}
	session := j.Result["session"].(*InstallSession)
	stage, upload := session.Dir, session.UploadDir
	if e = s.discardInstall(session.ID); e != nil {
		t.Fatal(e)
	}
	for _, dir := range []string{stage, upload} {
		if _, e = os.Stat(dir); !os.IsNotExist(e) {
			t.Fatal("discard retained temporary data")
		}
	}
}
