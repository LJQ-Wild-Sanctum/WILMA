package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func inboxFixture(t *testing.T) *Studio { s := fixture(t); s.migrateMediaLibraries(); return s }

func incomingPNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	im.Set(0, 0, color.RGBA{R: 240, A: 255})
	e = png.Encode(f, im)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func importRequestFor(t *testing.T, s *Studio, files ...string) MediaImportRequest {
	t.Helper()
	q := MediaImportRequest{LibraryID: s.config.MediaLibraries[0].ID, Mode: "copy", Policy: "keepboth", Folder: "Incoming", Labels: Meta{Creator: "Test Creator", Theme: "Fantasy", Project: "Test album", Tags: "Example"}}
	for _, path := range files {
		f, e := s.queueIncoming(path, false)
		if e != nil {
			t.Fatal(e)
		}
		q.IDs = append(q.IDs, f.ID)
	}
	return q
}
func previewImport(t *testing.T, s *Studio, q MediaImportRequest) MediaImportPreview {
	t.Helper()
	j, e := s.startMediaImportPreview(q)
	if e != nil {
		t.Fatal(e)
	}
	done := waitEditorJob(t, s, j)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	return done.Result["preview"].(MediaImportPreview)
}
func commitImport(t *testing.T, s *Studio, p MediaImportPreview) Job {
	t.Helper()
	j, e := s.startMediaImportCommit(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	return waitEditorJob(t, s, j)
}
func TestDownloadsInboxIndependentMixedDiscoveryAndRestart(t *testing.T) {
	s := inboxFixture(t)
	dir := t.TempDir()
	incomingPNG(t, dir, "Visible.png", 127, 183)
	incomingPNG(t, dir, "Nested/Hidden.png", 100, 100)
	for _, name := range []string{"Movie.MP4", "Unknown.zip", "Content.wlsave", "Unrelated.exe", "Half.mp4.crdownload", "Empty.png"} {
		b := []byte("example")
		if name == "Empty.png" {
			b = nil
		}
		if e := os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := s.setInboxFolder(dir, false); e != nil {
		t.Fatal(e)
	}
	s.scan.Running = true
	before := s.config
	listing, e := s.inboxList(context.Background(), "downloads", "all", "", 0, 100)
	if e != nil || listing.Total != 4 {
		t.Fatal(listing, e)
	}
	if !reflect.DeepEqual(s.config, before) || len(s.packageBook.Items) != 0 || len(s.mediaCache) != 0 {
		t.Fatal("Listing changed media, packages or metadata")
	}
	if e = s.setInboxFolder(dir, true); e != nil {
		t.Fatal(e)
	}
	listing, e = s.inboxList(context.Background(), "downloads", "image", "", 0, 1)
	if e != nil || listing.Matched != 2 || len(listing.Items) != 1 {
		t.Fatal(listing, e)
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	listing, e = again.inboxList(context.Background(), "downloads", "package", "", 0, 100)
	if e != nil || listing.Matched != 2 || !listing.Recursive {
		t.Fatal(listing, e)
	}
	if e = again.setInboxFolder("", false); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(dir, "Visible.png")); e != nil {
		t.Fatal("Disconnect deleted a source")
	}
}
func TestInboxProtectsConnectedRootsAndChangedOrLinkedSources(t *testing.T) {
	s := inboxFixture(t)
	for _, p := range []string{s.dir, s.config.Library, s.config.Media, filepath.Dir(s.dir)} {
		if e := s.setInboxFolder(p, false); e == nil {
			t.Fatal("Accepted protected overlap", p)
		}
	}
	root := t.TempDir()
	file := incomingPNG(t, root, "Original.png", 20, 30)
	f, e := s.queueIncoming(file, false)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(file, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.resolveIncoming(f.ID); e == nil {
		t.Fatal("Changed source accepted")
	}
	link := filepath.Join(root, "Link.png")
	if e = os.Symlink(file, link); e == nil {
		if _, e = s.queueIncoming(link, false); e == nil {
			t.Fatal("Linked file accepted")
		}
	}
	inside := incomingPNG(t, s.config.Media, "Managed.png", 20, 30)
	if _, e = s.queueIncoming(inside, false); e == nil {
		t.Fatal("Existing Media file accepted as an incoming source")
	}
}
func TestImportPreviewIsLightweightAndAllowedDuringIndexing(t *testing.T) {
	s := inboxFixture(t)
	path := filepath.Join(t.TempDir(), "Large.mp4")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(9 << 30); e != nil {
		f.Close()
		t.Skip("Sparse fixture unavailable")
	}
	f.Close()
	q := importRequestFor(t, s, path)
	s.scan.Running = true
	start := time.Now()
	p := previewImport(t, s, q)
	if time.Since(start) > 3*time.Second {
		t.Fatal("Preview read a whole large video")
	}
	if p.Ready != 1 || p.Bytes != 9<<30 {
		t.Fatal(p)
	}
	done := commitImport(t, s, p)
	if done.Status != "failed" || !strings.Contains(done.Error, "library check") {
		t.Fatal(done)
	}
	if _, e = os.Stat(path); e != nil {
		t.Fatal(e)
	}
}
func TestMediaImportCopyCollisionLabelsCacheAndUndo(t *testing.T) {
	s := inboxFixture(t)
	a := incomingPNG(t, t.TempDir(), "Same.png", 91, 53)
	b := incomingPNG(t, t.TempDir(), "Same.png", 71, 83)
	incomingPNG(t, s.config.Media, "Incoming/sAME.PNG", 15, 15)
	oldCache := MediaDetails{Size: 999, Modified: 1234567, Width: 400, Height: 300, SamplesRead: true, Fingerprints: []string{"kept fingerprint"}}
	oldPath := filepath.Join(s.config.Media, "Already analysed.mp4")
	s.mediaCache[oldPath] = oldCache
	q := importRequestFor(t, s, a, b)
	p := previewImport(t, s, q)
	if p.Ready != 2 || !strings.HasSuffix(p.Rows[0].Relative, "Same (2).png") || !strings.HasSuffix(p.Rows[1].Relative, "Same (3).png") {
		t.Fatal(p)
	}
	before, _ := fileHash(a)
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	for _, row := range p.Rows {
		if _, e := os.Stat(row.File.Path); e != nil {
			t.Fatal("Copy removed source", e)
		}
		h, _ := fileHash(row.Destination)
		original, _ := fileHash(row.File.Path)
		if h != original {
			t.Fatal("Imported bytes differ")
		}
		m := s.config.Metadata[importKey(s.config.Media, row.Relative)]
		if m.Creator != "Test Creator" || m.Project != "Test album" {
			t.Fatal(m)
		}
	}
	if !reflect.DeepEqual(s.mediaCache[oldPath], oldCache) {
		t.Fatal("Import damaged existing fingerprints")
	}
	after, _ := fileHash(a)
	if before != after {
		t.Fatal("Source changed")
	}
	j, e := s.startMediaImportUndo(done.Result["undo"].(string))
	if e != nil {
		t.Fatal(e)
	}
	undone := waitEditorJob(t, s, j)
	if undone.Status != "complete" {
		t.Fatal(undone.Error)
	}
	for _, row := range p.Rows {
		if _, e = os.Stat(row.Destination); !os.IsNotExist(e) {
			t.Fatal("Undo retained copy", e)
		}
	}
	if !reflect.DeepEqual(s.mediaCache[oldPath], oldCache) {
		t.Fatal("Undo damaged old analysis")
	}
}
func TestMediaImportMoveRestoresSourceAndTimestamp(t *testing.T) {
	s := inboxFixture(t)
	source := incomingPNG(t, t.TempDir(), "Move.png", 129, 89)
	stamp := time.Unix(1660000000, 123456789)
	if e := os.Chtimes(source, stamp, stamp); e != nil {
		t.Fatal(e)
	}
	persisted, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	stamp = persisted.ModTime()
	before, _ := fileHash(source)
	q := importRequestFor(t, s, source)
	q.Mode = "move"
	p := previewImport(t, s, q)
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if _, e := os.Stat(source); !os.IsNotExist(e) {
		t.Fatal("Move retained source")
	}
	imported, _ := os.Stat(p.Rows[0].Destination)
	if imported.ModTime().UnixNano() != stamp.UnixNano() {
		t.Fatal("Move changed source timestamp")
	}
	j, e := s.startMediaImportUndo(done.Result["undo"].(string))
	if e != nil {
		t.Fatal(e)
	}
	result := waitEditorJob(t, s, j)
	if result.Status != "complete" {
		t.Fatal(result.Error)
	}
	h, _ := fileHash(source)
	st, _ := os.Stat(source)
	if h != before || st.ModTime().UnixNano() != stamp.UnixNano() {
		t.Fatal("Undo lost original bytes or timestamp")
	}
}
func TestMediaImportTemplateMissingLabelsAndNonstandardDimensions(t *testing.T) {
	s := inboxFixture(t)
	source := incomingPNG(t, t.TempDir(), "Artwork.png", 1197, 1801)
	profile := OrganizerProfile{Name: "Creator type size", Kind: "media", Layers: []string{"creator", "type", "resolution"}}
	if e := s.saveOrganizer(profile, false); e != nil {
		t.Fatal(e)
	}
	profile = s.config.Organizers[0]
	q := importRequestFor(t, s, source)
	q.PresetID = profile.ID
	q.Labels = Meta{}
	p := previewImport(t, s, q)
	if p.Ready != 0 || p.Skipped != 1 || !strings.Contains(p.Rows[0].Skip, "creator") {
		t.Fatal(p)
	}
	if _, e := s.startMediaImportCommit(p.ID); e == nil {
		t.Fatal("Import accepted unresolved labels")
	}
	q.Labels = Meta{Creator: "Mapped creator"}
	p = previewImport(t, s, q)
	if p.Rows[0].Relative != "Incoming/Mapped creator/Images/1080-1439px/Artwork.png" {
		t.Fatal(p.Rows[0])
	}
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
}
func TestMediaImportSkipNamesAndLateChangesPreserveAllFiles(t *testing.T) {
	s := inboxFixture(t)
	source := incomingPNG(t, t.TempDir(), "Art.png", 13, 19)
	dest := incomingPNG(t, s.config.Media, "Incoming/Art.png", 40, 51)
	occupiedHash, _ := fileHash(dest)
	q := importRequestFor(t, s, source)
	q.Policy = "skip"
	p := previewImport(t, s, q)
	if p.Ready != 0 || p.Skipped != 1 {
		t.Fatal(p)
	}
	q.Policy = "keepboth"
	p = previewImport(t, s, q)
	row := p.Rows[0]
	bytes, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(row.Destination, bytes, 0600); e != nil {
		t.Fatal(e)
	}
	done := commitImport(t, s, p)
	if done.Status != "failed" {
		t.Fatal("Late conflict was accepted", done)
	}
	h, _ := fileHash(row.Destination)
	sh, _ := fileHash(source)
	if h != sh {
		t.Fatal("Late identical conflict was removed")
	}
	h, _ = fileHash(dest)
	if h != occupiedHash {
		t.Fatal("Existing file changed")
	}
	if e = os.Remove(row.Destination); e != nil {
		t.Fatal(e)
	}
	p = previewImport(t, s, q)
	if e = os.WriteFile(source, []byte("new bytes"), 0600); e != nil {
		t.Fatal(e)
	}
	done = commitImport(t, s, p)
	if done.Status != "failed" {
		t.Fatal("Changed source was imported")
	}
	if _, e = os.Stat(p.Rows[0].Destination); !os.IsNotExist(e) {
		t.Fatal("Changed source published")
	}
}
func TestMediaImportInactiveLibraryAndRestartPreserveActiveIndex(t *testing.T) {
	s := inboxFixture(t)
	s.doScan(s.config)
	active := s.config.Media
	activeFile := incomingPNG(t, active, "Incoming/Art.png", 29, 31)
	s.doScan(s.config)
	oldItems := append([]Item{}, s.scan.Items...)
	other := t.TempDir()
	s.config.MediaLibraries = append(s.config.MediaLibraries, MediaLibrary{ID: uid(), Name: "Other", Path: other})
	source := incomingPNG(t, t.TempDir(), "Art.png", 37, 49)
	q := importRequestFor(t, s, source)
	q.LibraryID = s.config.MediaLibraries[1].ID
	p := previewImport(t, s, q)
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if !reflect.DeepEqual(oldItems, s.scan.Items) {
		t.Fatal("Inactive import modified active index")
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	again.doScan(again.config)
	if again.inboxBook.Defaults.LibraryID != q.LibraryID || len(again.inboxBook.Defaults.IDs) != 0 || again.inboxBook.Defaults.Labels != (Meta{}) {
		t.Fatal("Import defaults missing or retained selection labels")
	}
	if again.config.Metadata[importKey(other, p.Rows[0].Relative)].Creator != "Test Creator" {
		t.Fatal("Inactive labels lost")
	}
	j, e := again.startMediaImportUndo(done.Result["undo"].(string))
	if e != nil {
		t.Fatal(e)
	}
	u := waitEditorJob(t, again, j)
	if u.Status != "complete" {
		t.Fatal(u.Error)
	}
	if _, e = os.Stat(activeFile); e != nil {
		t.Fatal("Undo altered active file", e)
	}
	if !reflect.DeepEqual(oldItems, again.scan.Items) {
		t.Fatal("Undo altered active index")
	}
}
func TestMediaImportUndoBlocksChangedLabelsAndFiles(t *testing.T) {
	s := inboxFixture(t)
	source := incomingPNG(t, t.TempDir(), "Art.png", 53, 69)
	q := importRequestFor(t, s, source)
	p := previewImport(t, s, q)
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	id := done.Result["undo"].(string)
	key := importKey(s.config.Media, p.Rows[0].Relative)
	m := s.config.Metadata[key]
	changed := m
	changed.Creator = "New label"
	s.config.Metadata[key] = changed
	j, e := s.startMediaImportUndo(id)
	if e != nil {
		t.Fatal(e)
	}
	if u := waitEditorJob(t, s, j); u.Status != "failed" {
		t.Fatal(u)
	}
	s.config.Metadata[key] = m
	if e = os.WriteFile(p.Rows[0].Destination, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	j, e = s.startMediaImportUndo(id)
	if e != nil {
		t.Fatal(e)
	}
	if u := waitEditorJob(t, s, j); u.Status != "failed" {
		t.Fatal(u)
	}
}
func TestInterruptedMediaImportStagesRecoverWithoutTouchingForeignFiles(t *testing.T) {
	for _, phase := range []string{"before-stage", "stage-not-ready", "stage-ready", "published"} {
		t.Run(phase, func(t *testing.T) {
			s := inboxFixture(t)
			source := incomingPNG(t, t.TempDir(), "Art.png", 45, 67)
			dest := filepath.Join(s.config.Media, "Imported.png")
			hash, _ := fileHash(source)
			st, _ := os.Stat(source)
			p := Plan{ID: uid(), Action: "mediaimport", Status: "applying", MediaImport: &MediaImportChange{Mode: "move", Root: s.config.Media}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}}
			stage := filepath.Join(s.config.Media, ".wlstudio-incoming-"+p.ID+"-0.part")
			step := Step{Source: source, SourceRoot: filepath.Dir(source), Dest: dest, DestRoot: s.config.Media, Hash: hash, Size: st.Size(), Modified: st.ModTime().UnixNano(), ImportStage: stage}
			foreign := phase != "published"
			if foreign {
				b, _ := os.ReadFile(source)
				os.WriteFile(dest, b, 0600)
			}
			if phase != "before-stage" {
				if e := os.Rename(source, stage); e != nil {
					t.Fatal(e)
				}
			}
			if phase == "stage-ready" || phase == "published" {
				step.ImportPrepared = true
			}
			if phase == "published" {
				if e := os.Rename(stage, dest); e != nil {
					t.Fatal(e)
				}
			}
			p.Steps = []Step{step}
			if e := s.journal(p); e != nil {
				t.Fatal(e)
			}
			again, e := newStudio(s.dir)
			if e != nil {
				t.Fatal(e)
			}
			h, _ := fileHash(source)
			if h != hash {
				t.Fatal("Recovery lost original", phase)
			}
			if foreign {
				h, _ := fileHash(dest)
				if h != hash {
					t.Fatal("Recovery removed foreign destination", phase)
				}
			} else if _, e = os.Stat(dest); !os.IsNotExist(e) {
				t.Fatal("Published copy not rolled back")
			}
			if rows := again.history(); len(rows) != 1 || rows[0].Status != "rolled back" {
				t.Fatal(rows)
			}
		})
	}
}
func TestInboxUpgradeDoesNotRewriteSavedMediaAnalysis(t *testing.T) {
	s := inboxFixture(t)
	s.mediaCache[filepath.Join(s.config.Media, "Existing.mp4")] = MediaDetails{Width: 1920, Height: 1080, Size: 1000, Modified: 1700000000123456789, PreviewRead: true, SamplesRead: true, Fingerprints: []string{"saved data"}, Poster: "existing.jpg"}
	if e := s.persistMediaCache(); e != nil {
		t.Fatal(e)
	}
	cachePath := filepath.Join(s.dir, "media-details-cache.json")
	before, _ := os.ReadFile(cachePath)
	incomingPNG(t, t.TempDir(), "New.png", 77, 99)
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = again.inboxList(context.Background(), "added", "all", "", 0, 100); e != nil {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(cachePath)
	if !bytes.Equal(before, after) {
		t.Fatal("Opening the inbox rewrote existing analysis")
	}
	var decoded map[string]MediaDetails
	if e = json.Unmarshal(after, &decoded); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(decoded, s.mediaCache) {
		t.Fatal("Saved fingerprints changed")
	}
}
func TestMediaImportCancellationRollsBackCompletedMoves(t *testing.T) {
	s := inboxFixture(t)
	dir := t.TempDir()
	first := incomingPNG(t, dir, "First.png", 20, 30)
	second := filepath.Join(dir, "Second.mp4")
	f, e := os.Create(second)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(256 << 20); e != nil {
		f.Close()
		t.Skip("Sparse fixture unavailable")
	}
	f.Close()
	original, _ := fileHash(first)
	q := importRequestFor(t, s, first, second)
	q.Mode = "move"
	p := previewImport(t, s, q)
	j, e := s.startMediaImportCommit(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(4 * time.Second)
	cancelled := false
	for time.Now().Before(deadline) {
		if _, e = os.Stat(first); os.IsNotExist(e) {
			_, e = s.getJob(j.ID, true)
			if e != nil {
				t.Fatal(e)
			}
			cancelled = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	done := waitEditorJob(t, s, j)
	if !cancelled || done.Status != "cancelled" {
		t.Fatal("Cancellation did not interrupt the multi-file move", cancelled, done)
	}
	h, _ := fileHash(first)
	if h != original {
		t.Fatal("Cancellation lost the completed first move")
	}
	if st, e := os.Stat(second); e != nil || st.Size() != 256<<20 {
		t.Fatal("Cancellation changed the uncompleted source")
	}
	for _, row := range p.Rows {
		if _, e = os.Stat(row.Destination); !os.IsNotExist(e) {
			t.Fatal("Cancellation retained a published destination")
		}
	}
}
func TestMediaImportCrossVolumeMoveAndUndo(t *testing.T) {
	if _, e := os.Stat("/dev/shm"); e != nil {
		t.Skip("Separate memory filesystem unavailable")
	}
	dir, e := os.MkdirTemp("/dev/shm", "wilma-incoming-")
	if e != nil {
		t.Skip(e)
	}
	defer os.RemoveAll(dir)
	s := inboxFixture(t)
	source := incomingPNG(t, dir, "Across.png", 49, 67)
	before, _ := fileHash(source)
	q := importRequestFor(t, s, source)
	q.Mode = "move"
	p := previewImport(t, s, q)
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if _, e = os.Stat(source); !os.IsNotExist(e) {
		t.Fatal("Cross-volume move retained source")
	}
	j, e := s.startMediaImportUndo(done.Result["undo"].(string))
	if e != nil {
		t.Fatal(e)
	}
	u := waitEditorJob(t, s, j)
	if u.Status != "complete" {
		t.Fatal(u.Error)
	}
	after, _ := fileHash(source)
	if after != before {
		t.Fatal("Cross-volume undo lost bytes")
	}
}
func TestDownloadsCollectChecksArchivesBeforeStoringCopies(t *testing.T) {
	s := inboxFixture(t)
	dir := t.TempDir()
	unsupported := archiveFixture(t, map[string][]byte{"Notes.txt": []byte("ordinary download")})
	valid := packageFixture(t, "Inbox Hero", "", "mesh")
	for name, source := range map[string]string{"Ordinary.zip": unsupported, "Hero.wlsave": valid} {
		b, e := os.ReadFile(source)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := s.setInboxFolder(dir, false); e != nil {
		t.Fatal(e)
	}
	listing, e := s.inboxList(context.Background(), "downloads", "package", "", 0, 100)
	if e != nil {
		t.Fatal(e)
	}
	ids := []string{}
	for _, f := range listing.Items {
		ids = append(ids, f.ID)
	}
	s.scan.Running = true
	j, e := s.startInboxCollect(ids)
	if e != nil {
		t.Fatal(e)
	}
	done := waitEditorJob(t, s, j)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if len(s.collectedPackages().Items) != 1 || s.collectedPackages().Items[0].Name != "Inbox Hero" {
		t.Fatal(s.collectedPackages())
	}
	if len(done.Result["unsupported"].(map[string]string)) != 1 {
		t.Fatal(done.Result)
	}
	for _, name := range []string{"Ordinary.zip", "Hero.wlsave"} {
		if _, e = os.Stat(filepath.Join(dir, name)); e != nil {
			t.Fatal("Collection removed an Explorer original", e)
		}
	}
}
func TestMediaCopyUndoPreservesLastCopyAfterDownloadsCleared(t *testing.T) {
	s := inboxFixture(t)
	source := incomingPNG(t, t.TempDir(), "Keep.png", 35, 47)
	q := importRequestFor(t, s, source)
	p := previewImport(t, s, q)
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if e := os.Remove(source); e != nil {
		t.Fatal(e)
	}
	j, e := s.startMediaImportUndo(done.Result["undo"].(string))
	if e != nil {
		t.Fatal(e)
	}
	u := waitEditorJob(t, s, j)
	if u.Status != "failed" || !strings.Contains(u.Error, "remaining Media file") {
		t.Fatal(u)
	}
	if _, e = os.Stat(p.Rows[0].Destination); e != nil {
		t.Fatal("Undo deleted the last copy", e)
	}
}
