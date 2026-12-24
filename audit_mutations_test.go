package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Adapted from the Test 4 audit. Assertions now require safe outcomes.
func auditOK(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func auditGone(path string) bool { _, e := os.Lstat(path); return os.IsNotExist(e) }
func TestAuditCopiedImportUndoReplacedSource(t *testing.T) {
	s := inboxFixture(t)
	src := incomingPNG(t, t.TempDir(), "Art.png", 91, 53)
	before, e := fileHash(src)
	auditOK(t, e)
	p := previewImport(t, s, importRequestFor(t, s, src))
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	dst := p.Rows[0].Destination
	after, e := fileHash(dst)
	auditOK(t, e)
	if before != after {
		t.Fatal("unexpected initial content")
	}
	incomingPNG(t, filepath.Dir(src), "Art.png", 47, 31)
	replaced, e := fileHash(src)
	auditOK(t, e)
	if replaced == before {
		t.Fatal("unexpected unchanged source")
	}
	j, e := s.startMediaImportUndo(done.Result["undo"].(string))
	auditOK(t, e)
	u := waitEditorJob(t, s, j)
	t.Logf("copied PNG V1, replaced original path with PNG V2, Undo status=%s, V1 destination gone=%t, input is V2=%t", u.Status, auditGone(dst), replaced != before)
	if u.Status != "failed" || auditGone(dst) || wsSum([]byte(wsGet(t, dst))) != before {
		t.Fatal("Test 5 safety condition failed")
	}
}
func TestAuditInterruptedMoveStagedConflictingOriginal(t *testing.T) {
	s := inboxFixture(t)
	src := incomingPNG(t, t.TempDir(), "Art.png", 91, 53)
	auditOK(t, s.save())
	before, e := fileHash(src)
	auditOK(t, e)
	info, e := os.Stat(src)
	auditOK(t, e)
	// Simulate process termination after same-volume rename at media_import.go:345, before prepared record at 377.
	id := uid()
	st := Step{Source: src, SourceRoot: filepath.Dir(src), Dest: filepath.Join(s.config.Media, "Imported.png"), DestRoot: s.config.Media, Hash: before, Size: info.Size(), Modified: info.ModTime().UnixNano(), ImportStage: filepath.Join(s.config.Media, ".wlstudio-incoming-"+id+"-0.part")}
	p := Plan{ID: id, Action: "mediaimport", Status: "applying", MediaImport: &MediaImportChange{Mode: "move", Root: s.config.Media}, Steps: []Step{st}}
	auditOK(t, s.journal(p))
	auditOK(t, renameDirectoryNoReplace(src, st.ImportStage))
	incomingPNG(t, filepath.Dir(src), "Art.png", 47, 31)
	replacement, e := fileHash(src)
	auditOK(t, e)
	if replacement == before {
		t.Fatal("unchanged source")
	}
	again, e := newStudio(s.dir, true)
	auditOK(t, e)
	after, e := fileHash(src)
	auditOK(t, e)
	t.Logf("simulated interrupted move, same source name reused by V2, restart status=%s, V2 unchanged=%t, original V1 stage gone=%t, destination absent=%t, recovery prompts=%d", again.history()[0].Status, after == replacement, auditGone(st.ImportStage), auditGone(st.Dest), len(again.startupRecovery))
	for n := 0; n < 2; n++ {
		if len(again.startupRecovery) != 1 || again.mutationAllowed("move") == nil {
			t.Fatal("missing recovery lock")
		}
		job, er := again.startStartupRecovery(id)
		auditOK(t, er)
		if result := waitEditorJob(t, again, job); result.Status != "failed" {
			t.Fatal(result)
		}
		again, er = newStudio(s.dir, true)
		auditOK(t, er)
		if _, er = verifyVersion(src, replacement); er != nil {
			t.Fatal(er)
		}
		if _, er = verifyVersion(st.ImportStage, before); er != nil {
			t.Fatal(er)
		}
	}
	if after != replacement || auditGone(st.ImportStage) || !auditGone(st.Dest) {
		t.Fatal("Test 5 safety condition failed")
	}
}
func TestAuditBackupImportUndoSharedAsset(t *testing.T) {
	src := fixture(t)
	const hero = "collections:Collections/Characters/Hero.json"
	const asset = "CustomAssets/Pack/Models/test.obj"
	z, e := src.export([]string{hero}, true)
	auditOK(t, e)
	dst := fixture(t)
	for _, n := range []string{"Collections/Characters/Hero.json", "Collections/Characters/Hero.PNG", asset} {
		auditOK(t, os.Remove(filepath.Join(dst.config.Library, n)))
	}
	p, e := dst.importPlan(z)
	auditOK(t, e)
	_, e = dst.commitReviewed(p.ID)
	auditOK(t, e)
	if auditGone(filepath.Join(dst.config.Library, asset)) {
		t.Fatal("asset was not restored")
	}
	const linked = "MySaves/Showroom/Later.json"
	put(t, dst.config.Library, linked, []byte(`{"props":[{"MeshPath":"Pack/Models/test.obj"}]}`))
	dst.doScan(dst.config)
	if dst.undo(p.ID) == nil {
		t.Fatal("unguarded asset removal")
	}
	t.Logf("ZIP restore added save, preview and mesh. Added later scene pointing at mesh, then Undo. Later scene exists=%t, mesh gone=%t, ZIP remains=%t", !auditGone(filepath.Join(dst.config.Library, linked)), auditGone(filepath.Join(dst.config.Library, asset)), !auditGone(z))
	if auditGone(filepath.Join(dst.config.Library, asset)) {
		t.Fatal("Test 5 safety condition failed")
	}
}
func TestAuditBackupRoundTrip(t *testing.T) {
	s := fixture(t)
	ids := []string{}
	for i := 0; i < 300; i++ {
		name := fmt.Sprintf("Clip%03d.mp4", i)
		put(t, s.config.Media, name, []byte("synthetic"))
		id := "media:" + name
		ids = append(ids, id)
		s.config.Metadata[s.metaKey("media", id)] = Meta{Notes: strings.Repeat("a", 3900)}
	}
	s.doScan(s.config)
	z, e := s.export(ids, false)
	auditOK(t, e)
	rows, e := s.backups()
	auditOK(t, e)
	if len(rows) != 1 {
		t.Fatal("missing ZIP")
	}
	zr, e := zip.OpenReader(z)
	auditOK(t, e)
	defer zr.Close()
	var manifest uint64
	for _, f := range zr.File {
		if f.Name == "WLStudio-manifest.json" {
			manifest = f.UncompressedSize64
		}
	}
	dst := fixture(t)
	_, err := dst.importPlan(z)
	t.Logf("300 items x 3900-byte Notes. Export OK, manifest bytes=%d, catalogue items=%d error=%q, clean destination restore review error=%v", manifest, rows[0].Items, rows[0].Error, err)
	if err != nil || manifest <= 1<<20 || rows[0].Error != "" {
		t.Fatal("Test 5 safety condition failed")
	}
}
func TestAuditInstallUndoRestoreSlotOccupied(t *testing.T) {
	s := fixture(t)
	first := testInstallSession(t, s, packageFixture(t, "Test Pack", "", "old mesh"))
	p, e := s.commitInstall(context.Background(), testInstallPlan(t, s, first, "add"), installTestProgress)
	auditOK(t, e)
	s.finishInstallStage(p.Install.Stage)
	second := testInstallSession(t, s, packageFixture(t, "Test Pack", "", "new mesh"))
	p, e = s.commitInstall(context.Background(), testInstallPlan(t, s, second, "update"), installTestProgress)
	auditOK(t, e)
	s.finishInstallStage(p.Install.Stage)
	dst := p.Steps[0].Dest
	// Fault injection, create an occupied restore slot. Also possible after a crash copying the restore file.
	temp := dst + ".wlstudio-restore-" + p.ID
	auditOK(t, os.WriteFile(temp, []byte("partial"), 0600))
	j, e := s.startInstallUndo(p.ID)
	auditOK(t, e)
	done := waitInstallJob(t, s, j)
	again, e := newStudio(s.dir, true)
	auditOK(t, e)
	status := ""
	for _, r := range again.history() {
		if r.ID == p.ID {
			status = r.Status
		}
	}
	t.Logf("update undo occupied temp, error=%q, live asset missing=%t, original backup retained=%t, restart status=%q, recovery prompts=%d, new move gate=%v", done.Error, auditGone(dst), !auditGone(p.Install.Files[0].Backup), status, len(again.startupRecovery), again.mutationAllowed("move"))
	if auditGone(dst) || status != "recovery required" || len(again.startupRecovery) != 1 || again.mutationAllowed("move") == nil {
		t.Fatal("Test 5 safety condition failed")
	}
}
func TestAuditMoveUndoEditedLabelsAndTimestamp(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	old := filepath.Join(s.config.Library, "Collections/Characters/Hero.json")
	stamp := time.Date(2022, 1, 1, 1, 1, 1, 0, time.UTC)
	auditOK(t, os.Chtimes(old, stamp, stamp))
	s.doScan(s.config)
	s.config.Metadata[s.metaKey("collections", id)] = Meta{Tags: "original"}
	p, e := s.plan("move", []string{id}, "", "Collections/Props", "")
	auditOK(t, e)
	_, e = s.commitReviewed(p.ID)
	auditOK(t, e)
	dest := "collections:Collections/Props/Hero.json"
	s.config.Metadata[s.metaKey("collections", dest)] = Meta{Tags: "newer", Notes: "important"}
	auditOK(t, s.save())
	if s.undo(p.ID) == nil || s.config.Metadata[s.metaKey("collections", dest)].Notes != "important" {
		t.Fatal("later work lost")
	}
	s.config.Metadata[s.metaKey("collections", dest)] = Meta{Tags: "original"}
	auditOK(t, s.undo(p.ID))
	st, e := os.Stat(old)
	auditOK(t, e)
	m := s.config.Metadata[s.metaKey("collections", id)]
	t.Logf("move, edit destination labels, undo. Restored tag=%q, notes=%q, original modified time retained=%t", m.Tags, m.Notes, st.ModTime().Equal(stamp))
	if m.Tags != "original" || m.Notes != "" || !st.ModTime().Equal(stamp) {
		t.Fatal("Test 5 safety condition failed")
	}
}
func TestAuditUndoAcrossRoots(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	rootA := s.config.Library
	p, e := s.plan("move", []string{id}, "", "Collections/Props", "")
	auditOK(t, e)
	_, e = s.commitReviewed(p.ID)
	auditOK(t, e)
	rootB := fixture(t).config.Library
	auditOK(t, s.connect("library", rootB))
	s.doScan(s.config)
	if s.undo(p.ID) == nil {
		t.Fatal("disconnected Undo permitted")
	}
	t.Logf("moved in A, connected B. Undo while B active wrote disconnected A=%t", !auditGone(filepath.Join(rootA, "Collections/Characters/Hero.json")))
}
func TestAuditUncommittedRestoreStages(t *testing.T) {
	src := fixture(t)
	put(t, src.config.Media, "Sample.mp4", make([]byte, 1<<20))
	src.doScan(src.config)
	z, e := src.export([]string{"media:Sample.mp4"}, false)
	auditOK(t, e)
	s := fixture(t)
	auditOK(t, s.save())
	for i := 0; i < 3; i++ {
		_, e = s.importPlan(z)
		auditOK(t, e)
	}
	again, e := newStudio(s.dir, true)
	auditOK(t, e)
	files, e := filepath.Glob(filepath.Join(again.dir, "import-stage", "*", "Media", "Sample.mp4"))
	auditOK(t, e)
	var n int64
	for _, file := range files {
		info, e := os.Stat(file)
		auditOK(t, e)
		n += info.Size()
	}
	t.Logf("three uncommitted restore previews, restart. staged files=%d, staged bytes=%d, active plans=%d", len(files), n, len(again.plans))
	if len(files) != 0 {
		t.Fatal("Test 5 safety condition failed")
	}
}
func TestAuditMalformedSaveBackup(t *testing.T) {
	s := fixture(t)
	put(t, s.config.Library, "Collections/Characters/Hero.json", []byte(`{"partial":`))
	_, exportErr := s.export([]string{"collections:Collections/Characters/Hero.json"}, true)
	rows, e := s.backups()
	auditOK(t, e)
	if len(rows) != 0 || exportErr == nil {
		t.Fatal("published incomplete backup")
	}
}
func TestAuditStaleDuplicateKeeper(t *testing.T) {
	s := fixture(t)
	for _, n := range []string{"Keeper.mp4", "Extra.mp4"} {
		put(t, s.config.Media, n, []byte("identical"))
	}
	s.doScan(s.config)
	r, e := runDuplicates(context.Background(), s.snapshot(), "media", installTestProgress)
	auditOK(t, e)
	groups := r["groups"].([]Dup)
	if len(groups) != 1 {
		t.Fatal("expected duplicate group")
	}
	name := "media:Extra.mp4"
	p, e := s.duplicateCleanup([]string{name}, map[string]string{name: groups[0].Hash}, map[string]string{name: "media:Keeper.mp4"})
	auditOK(t, e)
	put(t, s.config.Media, "Keeper.mp4", []byte("replaced!"))
	_, e = s.commitReviewed(p.ID)
	if e == nil || auditGone(p.Steps[0].Source) {
		t.Fatal("keeper changed")
	}
}
func TestAuditDeletionSampleLimit(t *testing.T) {
	s, ids := deletionFixture(t, 1, 1<<20)
	p, e := s.permanentPlan(ids)
	auditOK(t, e)
	step := p.Steps[0]
	before, e := fileHash(step.Source)
	auditOK(t, e)
	f, e := os.OpenFile(step.Source, os.O_WRONLY, 0600)
	auditOK(t, e)
	_, e = f.WriteAt([]byte("edited"), 512<<10)
	auditOK(t, e)
	auditOK(t, f.Close())
	stamp := time.Unix(0, step.Modified)
	auditOK(t, os.Chtimes(step.Source, stamp, stamp))
	after, e := fileHash(step.Source)
	auditOK(t, e)
	if before == after {
		t.Fatal("unchanged synthetic file")
	}
	p, e = s.commitReviewed(p.ID)
	if e == nil || auditGone(step.Source) {
		t.Fatal("midpoint change missed")
	}
	t.Logf("1MiB same-file content changed at midpoint, mtime restored, Linux status=%s, source gone=%t", p.Status, auditGone(step.Source))
}
func TestAuditProfileCorruption(t *testing.T) {
	s := fixture(t)
	auditOK(t, s.save())
	put(t, s.dir, "settings.json", []byte(`{"library":`))
	reopened, e := newStudio(s.dir, true)
	t.Logf("restart with truncated settings profile returns %v", e)
	if e != nil || len(reopened.startupRecovery) == 0 || reopened.mutationAllowed("move") == nil {
		t.Fatal("Test 5 safety condition failed")
	}
}
func auditLogicalIO(t *testing.T) (int64, int64) {
	b, e := os.ReadFile("/proc/self/io")
	if e != nil {
		t.Skip("Linux I/O statistics not available")
	}
	var r, w int64
	_, e = fmt.Sscanf(string(b), "rchar: %d\nwchar: %d", &r, &w)
	auditOK(t, e)
	return r, w
}
func TestAuditDeleteJournalScaling(t *testing.T) {
	for _, n := range []int{50, 100, 200} {
		s, ids := deletionFixture(t, n, 0)
		p, e := s.permanentPlan(ids)
		auditOK(t, e)
		_, w := auditLogicalIO(t)
		start := time.Now()
		p, e = s.commitReviewed(p.ID)
		dur := time.Since(start)
		_, w2 := auditLogicalIO(t)
		auditOK(t, e)
		info, e := os.Stat(filepath.Join(s.dir, "journal", p.ID+".json"))
		auditOK(t, e)
		t.Logf("N=%d ×13 bytes synthetic MP4 name. Permanent delete commit wall=%v, process bytes written=%d, final journal size=%d", n, dur, w2-w, info.Size())
	}
}
func TestAuditMoveCost(t *testing.T) {
	s, ids := deletionFixture(t, 1, 64<<20)
	start := time.Now()
	r0, w0 := auditLogicalIO(t)
	p, e := s.plan("move", ids, "", "Moved", "")
	auditOK(t, e)
	r1, w1 := auditLogicalIO(t)
	preview := time.Since(start)
	start = time.Now()
	_, e = s.commitReviewed(p.ID)
	auditOK(t, e)
	r2, w2 := auditLogicalIO(t)
	elapsed := time.Since(start)
	t.Logf("64 MiB sparse same-volume move. Preview wall=%v logical bytes read=%d written=%d. Commit wall=%v logical bytes read=%d written=%d", preview, r1-r0, w1-w0, elapsed, r2-r1, w2-w1)
}
func TestAuditInstallMissingReferenceQuickReview(t *testing.T) {
	if _, e := exec.LookPath("node"); e != nil {
		t.Skip("requires Node")
	}
	s := fixture(t)
	z := archiveFixture(t, map[string][]byte{"Sky/Sky.json": []byte(`{"version":18,"level":"Showroom","characters":[],"props":[{"MeshPath":"Sky/Models/absent.obj"}]}`)})
	j, e := s.startInstallPrepare([]string{z}, "")
	auditOK(t, e)
	prep := waitInstallJob(t, s, j)
	if prep.Status != "complete" {
		t.Fatal(prep.Error)
	}
	session := prep.Result["session"].(*InstallSession)
	pkg := session.Packages[0]
	j, e = s.startInstallPlan(session.ID, []InstallChoice{{ID: pkg.ID, Folder: pkg.Folder, Policy: "add"}})
	auditOK(t, e)
	plan := waitInstallJob(t, s, j)
	if plan.Status != "complete" {
		t.Fatal(plan.Error)
	}
	data, e := json.Marshal([]Job{prep, plan})
	auditOK(t, e)
	// Use actual Test 4 functions with stubbed DOM and transport. Observe generated confirmation HTML.
	js := `
const fs=require("fs"), vm=require("vm"), [prep,plan]=JSON.parse(fs.readFileSync(0,'utf8'));
const context={state:{scan:{folders:{scenes:["MySaves/Showroom"]}}},document:{createElement:()=>({}),body:{appendChild(){}},addEventListener(){}}, $:()=>({addEventListener(){}}),catalogFields:[],bytes:String,esc:String,modal:(title,html)=>{context.title=title; context.html=html},mountReviewPages:(sel,rows,fn)=>{context.html+=rows.map(fn).join("")}};
vm.createContext(context);
for(const script of ["web/installer.js","web/companion.js"])vm.runInContext(fs.readFileSync(script,"utf8"),context);
context.installerTask=async (action)=>{context.action=action};
(async()=>{await context.installerResult(prep);await context.installerResult(plan); console.log(JSON.stringify({action:context.action, modal:context.title, mentionsMissingMesh:context.html.includes("absent.obj"), mentionsWarnings:context.html.includes("Referenced file")}));
if(context.action!=="installpreview"||!context.html.includes("installGameClosed")||!context.html.includes("absent.obj"))process.exitCode=1;})();
`
	cmd := exec.Command("node", "-e", js)
	cmd.Stdin = bytes.NewReader(data)
	out, e := cmd.CombinedOutput()
	t.Logf("package warnings=%v, Node VM on real JS and Go result, fake DOM and transport, %s", pkg.Warnings, out)
	auditOK(t, e)
	j, e = s.startInstallCommit(plan.Result["planID"].(string))
	auditOK(t, e)
	result := waitInstallJob(t, s, j)
	t.Logf("install status=%s, missing mesh remains absent=%t", result.Status, auditGone(filepath.Join(s.config.Library, "CustomAssets/Sky/Models/absent.obj")))
	if result.Status != "complete" {
		t.Fatal(result.Error)
	}
}
func TestAuditDuplicateUndoLoneCopy(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	p, e := s.plan("duplicate", []string{id}, "Spare", "", "")
	auditOK(t, e)
	_, e = s.commitReviewed(p.ID)
	auditOK(t, e)
	for _, st := range p.Steps {
		auditOK(t, os.Remove(st.Source))
	}
	s.doScan(s.config)
	e = s.undo(p.ID)
	if e == nil || auditGone(p.Steps[0].Dest) || auditGone(p.Steps[1].Dest) {
		t.Fatal("lost save pair")
	}
	t.Logf("duplicate save and preview, manually remove original pair, refresh, Undo copy. Original and copy paths all missing=%t", auditGone(p.Steps[0].Source) && auditGone(p.Steps[0].Dest) && auditGone(p.Steps[1].Source) && auditGone(p.Steps[1].Dest))
}
func TestAuditBackupRestoreSkippedSaveLabels(t *testing.T) {
	src := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	thumb := uid() + ".png"
	incomingPNG(t, filepath.Join(src.dir, "thumbnails"), thumb, 51, 39)
	src.config.Metadata[src.metaKey("collections", id)] = Meta{Tags: "old archive", Thumbnail: thumb}
	z, e := src.export([]string{id}, false)
	auditOK(t, e)
	dst := fixture(t)
	key := dst.metaKey("collections", id)
	dst.config.Metadata[key] = Meta{Tags: "current", Notes: "important"}
	p, e := dst.importPlan(z)
	auditOK(t, e)
	_, e = dst.commitReviewed(p.ID)
	auditOK(t, e)
	m := dst.config.Metadata[key]
	if m.Notes != "important" || m.Tags != "current" || m.Thumbnail != thumb {
		t.Fatal(m)
	}
	t.Logf("identical save + preview, ZIP with absent custom thumbnail, restore plan steps=%d (only thumbnail), skipped save current tags became %q, notes=%q", len(p.Steps), m.Tags, m.Notes)
	auditOK(t, dst.undo(p.ID))
	if dst.config.Metadata[key].Notes != "important" {
		t.Fatal("original labels were not recoverable")
	}
}
