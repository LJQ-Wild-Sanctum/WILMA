package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restoreWithSharedAssets(t *testing.T) (*Studio, Plan) {
	t.Helper()
	src, dst := fixture(t), fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	src.config.Metadata[src.metaKey("collections", id)] = Meta{Tags: "restored"}
	z, e := src.export([]string{id}, true)
	auditOK(t, e)
	for _, n := range []string{"Collections/Characters/Hero.json", "Collections/Characters/Hero.PNG", "CustomAssets/Pack/Models/test.obj"} {
		auditOK(t, os.Remove(filepath.Join(dst.config.Library, n)))
	}
	p, e := dst.importPlan(z)
	auditOK(t, e)
	p, e = dst.commitReviewed(p.ID)
	auditOK(t, e)
	put(t, dst.config.Library, "MySaves/Showroom/Added.json", []byte(`{"props":[{"MeshPath":"Pack/Models/test.obj"}]}`))
	return dst, p
}

func TestV2SelectiveZIPUndoAndInterruptedResume(t *testing.T) {
	for _, crash := range []bool{false, true} {
		s, p := restoreWithSharedAssets(t)
		r, e := s.reviewZIPUndo(p.ID)
		auditOK(t, e)
		if len(r.Plan.Steps) != 2 || len(r.Plan.ZIPKept) != 1 || len(r.Survivors) != 2 {
			t.Fatal("unexpected review", r)
		}
		if s.undoWithZIPReview(p.ID, "incorrect") == nil {
			t.Fatal("unreviewed operation accepted")
		}
		if crash {
			interrupted := r.Plan
			interrupted.Status = "undoing"
			auditOK(t, s.journal(interrupted))
			first := interrupted.Steps[0]
			auditOK(t, copyFile(first.Dest, r.Survivors[0]))
			auditOK(t, removeWithSurvivor(first.Dest, r.Survivors[0], first.Hash))
			reopened, e := newStudio(s.dir, true)
			auditOK(t, e)
			if len(reopened.startupRecovery) != 1 {
				t.Fatal("interrupted restore was lost")
			}
			auditOK(t, reopened.resumeChange(interrupted))
			s = reopened
		} else {
			auditOK(t, s.undoWithZIPReview(p.ID, r.Digest))
		}
		for i, st := range r.Plan.Steps {
			if !auditGone(st.Dest) {
				t.Fatal("save or preview left behind", st.Dest)
			}
			_, e := verifyVersion(r.Survivors[i], st.Hash)
			auditOK(t, e)
		}
		for _, st := range r.Plan.ZIPKept {
			_, e := verifyVersion(st.Dest, st.Hash)
			auditOK(t, e)
		}
		if auditGone(filepath.Join(s.config.Library, "MySaves/Showroom/Added.json")) {
			t.Fatal("later creation was touched")
		}
		if _, ok := s.config.Metadata[s.metaKey("collections", "collections:Collections/Characters/Hero.json")]; ok {
			t.Fatal("labels of removed save remained")
		}
		if kept := s.history()[0].ZIPKept; len(kept) != 1 {
			t.Fatal("lost retained record", kept)
		}
	}
}
func TestV2SelectiveZIPUndoChangedPair(t *testing.T) {
	s, p := restoreWithSharedAssets(t)
	r, e := s.reviewZIPUndo(p.ID)
	auditOK(t, e)
	put(t, s.config.Library, "Collections/Characters/Hero.PNG", []byte("edited preview"))
	if s.undoWithZIPReview(p.ID, r.Digest) == nil {
		t.Fatal("edited paired preview accepted")
	}
	for _, st := range p.Steps {
		if auditGone(st.Dest) {
			t.Fatal("partial Undo", st)
		}
	}
}
func TestV2BackupVerifyCorruptContent(t *testing.T) {
	s := fixture(t)
	path, e := s.export([]string{"collections:Collections/Characters/Hero.json"}, false)
	auditOK(t, e)
	for _, corrupt := range []bool{false, true} {
		if corrupt {
			corruptArchiveCRC(t, path, "Collections/Characters/Hero.json")
		}
		j, e := s.startVerifyBackup(filepath.Base(path))
		auditOK(t, e)
		done := waitInstallJob(t, s, j)
		if corrupt != (done.Status == "failed") {
			t.Fatal("wrong integrity result", done)
		}
		if corrupt && !strings.Contains(done.Error, "Hero.json") {
			t.Fatal("failure did not identify affected file")
		}
	}
}
func TestV2InstallKeepBothNeverRenamesAssets(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/Spring.json", []byte("authored"))
	put(t, s.config.Library, "Collections/Spring (2).PNG", []byte("orphaned preview"))
	session := testInstallSession(t, s, packageFixture(t, "Spring", "", "a"))
	p := testInstallPlan(t, s, session, "separate")
	if p.Install.Packages[0].SaveName != "Spring (3).json" || session.Packages[0].SaveName != "Spring.json" {
		t.Fatal("numbered copy did not isolate the session")
	}
	_, e := s.commitInstall(context.Background(), p, installTestProgress)
	auditOK(t, e)
	for _, path := range []string{"Collections/Spring (3).json", "Collections/Spring (3).png", "CustomAssets/Spring/Models/mesh.obj"} {
		if auditGone(filepath.Join(s.config.Library, path)) {
			t.Fatal(path)
		}
	}
	put(t, s.config.Library, "CustomAssets/Spring/Models/mesh.obj", []byte("other"))
	pkg := session.Packages[0]
	if _, e = s.buildInstallPlan(context.Background(), session, []InstallChoice{{ID: pkg.ID, Folder: pkg.Folder, Policy: "separate"}}, installTestProgress); e == nil {
		t.Fatal("asset conflict was silently bypassed")
	}
}
func TestV2InstallReferencesResolvedAcrossBatchAndRechecked(t *testing.T) {
	s := fixture(t)
	other := archiveFixture(t, map[string][]byte{"Loan/Loan.json": []byte(`{"version":18,"level":"","props":[{"MeshPath":"Spring/Models/mesh.obj"},{"MeshPath":"Pack/Models/test.obj"},{"MeshPath":"Else/Models/lost.obj"}],"characters":[]}`)})
	j, e := s.startInstallPrepare([]string{other, packageFixture(t, "Spring", "", "abc")}, "")
	auditOK(t, e)
	done := waitInstallJob(t, s, j)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	session := done.Result["session"].(*InstallSession)
	var choices []InstallChoice
	for _, pkg := range session.Packages {
		choices = append(choices, InstallChoice{ID: pkg.ID, Folder: pkg.Folder, Policy: "add"})
	}
	p, e := s.buildInstallPlan(context.Background(), session, choices, installTestProgress)
	auditOK(t, e)
	states := map[string]InstallDependency{}
	for _, d := range p.Install.Dependencies {
		states[d.Path] = d
	}
	if states["Spring/Models/mesh.obj"].Users != 2 || states["Pack/Models/test.obj"].Status != "library" || states["Else/Models/lost.obj"].Status != "missing" {
		t.Fatal(states)
	}
	warnings := strings.Join(p.Install.Packages[0].Warnings, " ")
	if !strings.Contains(warnings, "lost.obj") || strings.Contains(warnings, "mesh.obj") || strings.Contains(warnings, "test.obj") {
		t.Fatal("incorrect warnings", warnings)
	}
	put(t, s.config.Library, "CustomAssets/Pack/Models/test.obj", []byte("changed"))
	if _, e = s.commitInstall(context.Background(), p, installTestProgress); e == nil || !auditGone(filepath.Join(s.config.Library, "Collections/Loan.json")) {
		t.Fatal("stale local dependency allowed installation")
	}
}
func TestV2InstallUndoReviewRechecksSharedAndPreservesCopies(t *testing.T) {
	s := fixture(t)
	session := testInstallSession(t, s, packageFixture(t, "Night", "", "mesh"))
	p, e := s.commitInstall(context.Background(), testInstallPlan(t, s, session, "add"), installTestProgress)
	auditOK(t, e)
	s.finishInstallStage(p.Install.Stage)
	review := func() string {
		j, e := s.installUndoTask(p.ID, true, "")
		auditOK(t, e)
		done := waitInstallJob(t, s, j)
		if done.Status != "complete" {
			t.Fatal(done.Error)
		}
		return done.Result["digest"].(string)
	}
	digest := review()
	put(t, s.config.Library, "MySaves/Showroom/Added.json", []byte(`{"props":[{"MeshPath":"Night/Models/mesh.obj"}]}`))
	j, e := s.installUndoTask(p.ID, false, digest)
	auditOK(t, e)
	if done := waitInstallJob(t, s, j); done.Status != "failed" {
		t.Fatal("stale review was accepted")
	}
	j, e = s.installUndoTask(p.ID, false, review())
	auditOK(t, e)
	done := waitInstallJob(t, s, j)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	root := done.Result["undoRoot"].(string)
	for _, f := range p.Install.Files {
		if f.Kind == "assets" {
			_, e = verifyVersion(filepath.Join(s.config.Library, f.Rel), f.Hash)
		} else {
			_, e = verifyVersion(filepath.Join(root, f.Rel), f.Hash)
		}
		auditOK(t, e)
	}
}
func TestV2InstallIdenticalInAnotherFolder(t *testing.T) {
	s := fixture(t)
	archive := packageFixture(t, "Aster", "", "a")
	session := testInstallSession(t, s, archive)
	for _, f := range session.Packages[0].Files {
		if f.Rel == "Aster.json" {
			auditOK(t, copyFile(f.Source, filepath.Join(s.config.Library, "Collections/Characters/Aster.json")))
		}
	}
	s.doScan(s.config)
	j, e := s.startInstallPrepare([]string{archive}, "")
	auditOK(t, e)
	done := waitInstallJob(t, s, j)
	p := done.Result["session"].(*InstallSession).Packages[0]
	if len(p.AlsoInstalled) != 1 || p.AlsoInstalled[0] != "Collections/Characters" {
		t.Fatal(p.AlsoInstalled, p.Error)
	}
}

func TestV2InstallLooseSaveAndAmbiguousRoot(t *testing.T) {
	s := fixture(t)
	payload := []byte(`{"version":18,"props":[],"characters":[],"level":"Showroom"}`)
	for _, extra := range []string{"", "Meshes/model.obj", "Other.png", "file.scr"} {
		files := map[string][]byte{"Loose.json": payload, "Loose.PNG": []byte("image")}
		if extra != "" {
			files[extra] = []byte("extra")
		}
		path := archiveFixture(t, files)
		if extra != "" {
			if _, e := inspectInstallPackage(context.Background(), PackageSource{Path: path, Name: "loose.zip"}, t.TempDir(), installTestProgress); e == nil {
				t.Fatal("ambiguous root accepted", extra)
			}
			continue
		}
		session := testInstallSession(t, s, path)
		p := testInstallPlan(t, s, session, "add")
		if len(p.Steps) != 2 || p.Install.Packages[0].Folder != "MySaves/Showroom" {
			t.Fatal(p)
		}
	}
}
func TestV2InstallSharedUpdateImpactAndRevalidation(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "CustomAssets/Summer/Models/mesh.obj", []byte("original"))
	put(t, s.config.Library, "MySaves/Showroom/First.json", []byte(`{"props":[{"MeshPath":"Summer/Models/mesh.obj"}]}`))
	put(t, s.config.Library, "MySaves/Showroom/Broken.json", []byte("bad"))
	session := testInstallSession(t, s, packageFixture(t, "Summer", "", "new"))
	p := testInstallPlan(t, s, session, "update")
	warnings := strings.Join(p.Install.UpdateImpact, " ")
	if !strings.Contains(warnings, "Direct reference · MySaves/Showroom/First.json") || !strings.Contains(warnings, "Could not read · MySaves/Showroom/Broken.json") {
		t.Fatal(warnings)
	}
	put(t, s.config.Library, "MySaves/Showroom/Second.json", []byte(`{"props":[{"MeshPath":"Summer/Models/mesh.obj"}]}`))
	if _, e := s.commitInstall(context.Background(), p, installTestProgress); e == nil {
		t.Fatal("accepted stale replacement impact")
	}
	b, e := os.ReadFile(filepath.Join(s.config.Library, "CustomAssets/Summer/Models/mesh.obj"))
	auditOK(t, e)
	if string(b) != "original" {
		t.Fatal("original lost")
	}
}
func TestV2InstallUndoRetainsLaterLabelsAndPreview(t *testing.T) {
	s := fixture(t)
	archive := archiveFixture(t, map[string][]byte{"Loose.json": []byte(`{"version":18,"props":[],"characters":[],"level":""}`)})
	session := testInstallSession(t, s, archive)
	p, e := s.commitInstall(context.Background(), testInstallPlan(t, s, session, "add"), installTestProgress)
	auditOK(t, e)
	check := func() {
		j, e := s.startInstallUndo(p.ID)
		auditOK(t, e)
		if done := waitInstallJob(t, s, j); done.Status != "failed" {
			t.Fatal("later user data ignored", done.Status)
		}
		if auditGone(p.Steps[0].Dest) {
			t.Fatal("original removed")
		}
	}
	key := s.metaKey("collections", p.Items[0])
	s.config.Metadata[key] = Meta{Notes: "written later"}
	check()
	delete(s.config.Metadata, key)
	put(t, s.config.Library, "Collections/Loose.PNG", []byte("new"))
	check()
}
func TestV2InstallUndoCorruptedSurvivorLeavesLiveSet(t *testing.T) {
	s := fixture(t)
	session := testInstallSession(t, s, packageFixture(t, "Frost", "", "model"))
	p, e := s.commitInstall(context.Background(), testInstallPlan(t, s, session, "add"), installTestProgress)
	auditOK(t, e)
	p.Install.UndoRoot = filepath.Join(s.dir, "recovery", "install-undo-"+p.ID)
	auditOK(t, stageInstallUndo(context.Background(), p, map[string]bool{}, installTestProgress))
	put(t, p.Install.UndoRoot, p.Install.Files[0].Rel, []byte("bad survivor"))
	if e := rollbackInstall(p); e == nil {
		t.Fatal("damaged survivor accepted")
	}
	for _, st := range p.Steps {
		_, e := verifyVersion(st.Dest, st.Hash)
		auditOK(t, e)
	}
}
