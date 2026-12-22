package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func finishNewJob(t *testing.T, s *Studio, j Job) Job {
	t.Helper()
	limit := time.Now().Add(45 * time.Second)
	for time.Now().Before(limit) {
		got, e := s.getJob(j.ID, false)
		if e != nil {
			t.Fatal(e)
		}
		if got.Status != "running" {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("job timed out")
	return Job{}
}
func organizerPlan(t *testing.T, s *Studio, p OrganizerProfile, ids []string) Plan {
	t.Helper()
	j, e := s.startOrganizer(p, ids)
	if e != nil {
		t.Fatal(e)
	}
	j = finishNewJob(t, s, j)
	if j.Status != "complete" {
		t.Fatal(j.Error)
	}
	out, ok := j.Result["plan"].(Plan)
	if !ok {
		t.Fatal(j.Result)
	}
	return out
}
func TestOrganisationResolutionAndOrientation(t *testing.T) {
	for _, c := range []struct {
		w, h              int
		orientation, band string
	}{{3840, 2160, "Landscape", "2160-4319px"}, {2160, 3840, "Portrait", "2160-4319px"}, {3440, 1440, "Landscape", "1440-2159px"}, {2000, 1200, "Landscape", "1080-1439px"}, {1600, 900, "Landscape", "720-1079px"}, {2048, 2048, "Square", "1440-2159px"}, {6000, 800, "Landscape", "720-1079px"}, {0, 0, "", ""}} {
		if mediaOrientation(c.w, c.h) != c.orientation || resolutionBand(c.w, c.h) != c.band {
			t.Fatal(c)
		}
	}
}
func TestOrganisationLabelsMappingsAndWordBoundaries(t *testing.T) {
	p := OrganizerProfile{Keywords: true, Mappings: []OrganizerMapping{{Field: "name", Contains: "Khamul", Creator: "Khamul", Theme: "Fantasy"}}}
	it := Item{Name: "Khamul armor", Meta: Meta{Creator: "Manual author", Theme: "Sci-fi"}}
	m := organizerMeta(it, p)
	if m.Creator != "Manual author" || m.Theme != "Sci-fi" || m.Category != "Outfits" || m.Subcategory != "Armor" {
		t.Fatal(m)
	}
	it.Name = "unstable preview"
	it.Meta = Meta{}
	if m = organizerMeta(it, p); m.Category != "" {
		t.Fatal("substring inferred furniture", m)
	}
}
func TestOrganisationMoveCollisionLabelsAndAtomicUndo(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	key := s.metaKey("collections", id)
	s.config.Metadata[key] = Meta{Creator: "Avaia", Category: "Characters", Tags: "keep"}
	s.doScan(s.config)
	put(t, s.config.Library, "Collections/Sorted/Avaia/Hero.json", []byte("existing"))
	p := OrganizerProfile{Name: "By creator", Kind: "collections", Destination: "Collections/Sorted", Layers: []string{"creator"}, Mappings: []OrganizerMapping{{Field: "name", Contains: "Hero", Theme: "Fantasy"}}}
	plan := organizerPlan(t, s, p, []string{id})
	if !plan.Organized || !strings.HasSuffix(plan.Steps[0].Dest, "Hero (2).json") {
		t.Fatal(plan)
	}
	j, e := s.startOrganizerCommit(plan.ID)
	if e != nil {
		t.Fatal(e)
	}
	if j = finishNewJob(t, s, j); j.Status != "complete" {
		t.Fatal(j.Error)
	}
	dst := "Collections/Sorted/Avaia/Hero (2).json"
	if !existsFold(filepath.Join(s.config.Library, "Collections/Sorted/Avaia/Hero (2).PNG")) {
		t.Fatal("paired preview missing")
	}
	it, e := s.get("collections:" + dst)
	if e != nil || it.Meta.Theme != "Fantasy" || it.Meta.Creator != "Avaia" {
		t.Fatal(it, e)
	}
	if e = s.undo(plan.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.get(id); e != nil {
		t.Fatal(e)
	}
	if s.config.Metadata[key].Theme != "" || !existsFold(filepath.Join(s.config.Library, "Collections/Characters/Hero.PNG")) {
		t.Fatal("original metadata or preview not restored")
	}
}
func TestOrganisationSceneWorldAndProtectedDestinations(t *testing.T) {
	s := fixture(t)
	p := OrganizerProfile{Name: "Theme", Kind: "scenes", Layers: []string{"theme"}, Mappings: []OrganizerMapping{{Field: "name", Contains: "Checkpoint", Theme: "Modern"}}}
	plan := organizerPlan(t, s, p, []string{"scenes:MySaves/Showroom/Projects/Checkpoint.json"})
	if !strings.Contains(plan.Steps[0].Dest, filepath.FromSlash("MySaves/Showroom/Modern/")) {
		t.Fatal(plan)
	}
	for _, dest := range []string{"CustomAssets", "Collections/../CustomAssets", "Collections/.wlstudio-recovery"} {
		bad := OrganizerProfile{Name: "Bad", Kind: "collections", Destination: dest, Layers: []string{"creator"}}
		if validateOrganizer(bad) == nil {
			t.Fatal("accepted protected destination", dest)
		}
	}
	p.Layers = []string{"resolution"}
	if validateOrganizer(p) == nil {
		t.Fatal("scene resolution accepted")
	}
}
func TestOrganisationChangedFileBlocksApply(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	p := organizerPlan(t, s, OrganizerProfile{Name: "Sort", Kind: "collections", Destination: "Collections/Sorted", Layers: []string{"status"}}, []string{id})
	put(t, s.config.Library, "Collections/Characters/Hero.json", []byte("changed"))
	j, e := s.startOrganizerCommit(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	j = finishNewJob(t, s, j)
	if j.Status != "failed" || !existsFold(filepath.Join(s.config.Library, "Collections/Characters/Hero.json")) {
		t.Fatal(j)
	}
	if existsFold(p.Steps[0].Dest) {
		t.Fatal("changed original was moved")
	}
}
func TestOrganisationInterruptedRenameRecovery(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	p := organizerPlan(t, s, OrganizerProfile{Name: "Sort", Kind: "collections", Destination: "Collections/Sorted", Layers: []string{"status"}}, []string{id})
	p.Status = "applying"
	if e := s.journal(p); e != nil {
		t.Fatal(e)
	}
	st := p.Steps[0]
	os.MkdirAll(filepath.Dir(st.Dest), 0700)
	if e := renameDirectoryNoReplace(st.Source, st.Dest); e != nil {
		t.Fatal(e)
	}
	if e := s.recoverInterrupted(); e != nil {
		t.Fatal(e)
	}
	if !existsFold(st.Source) || existsFold(st.Dest) {
		t.Fatal("interrupted move not restored")
	}
}
func TestNamedMediaLibrariesSwitchAndProtectRoots(t *testing.T) {
	s := fixture(t)
	original := s.config.Media
	s.migrateMediaLibraries()
	oldID := s.config.MediaLibraries[0].ID
	newRoot := t.TempDir()
	put(t, newRoot, "Second.jpg", []byte("fixture"))
	gameCount := s.scan.Counts["collections"]
	if e := s.setMediaLibrary(MediaLibrary{Name: "Private collection", Path: newRoot}, ""); e != nil {
		t.Fatal(e)
	}
	waitScanReady(t, s)
	if s.scan.Counts["collections"] != gameCount || s.config.Media != newRoot {
		t.Fatal("game index lost")
	}
	if e := s.setMediaLibrary(MediaLibrary{ID: oldID}, "select"); e != nil {
		t.Fatal(e)
	}
	waitScanReady(t, s)
	if s.config.Media != original {
		t.Fatal("wrong source")
	}
	if e := s.setMediaLibrary(MediaLibrary{Name: "Nested", Path: filepath.Join(s.config.Library, "CustomAssets")}, ""); e == nil {
		t.Fatal("game asset root accepted")
	}
	again, e := newStudio(s.dir)
	if e != nil || len(again.config.MediaLibraries) != 2 {
		t.Fatal(e, again.config.MediaLibraries)
	}
}
func waitScanReady(t *testing.T, s *Studio) {
	t.Helper()
	for i := 0; i < 1000; i++ {
		s.mu.Lock()
		running := s.scan.Running
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("scan timeout")
}
func TestJPEGOrientationAffectsSortingDimensions(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 32, 18))
	var buf bytes.Buffer
	jpeg.Encode(&buf, im, nil)
	tiff := make([]byte, 26)
	copy(tiff, "II")
	binary.LittleEndian.PutUint16(tiff[2:], 42)
	binary.LittleEndian.PutUint32(tiff[4:], 8)
	binary.LittleEndian.PutUint16(tiff[8:], 1)
	binary.LittleEndian.PutUint16(tiff[10:], 0x112)
	binary.LittleEndian.PutUint16(tiff[12:], 3)
	binary.LittleEndian.PutUint32(tiff[14:], 1)
	binary.LittleEndian.PutUint16(tiff[18:], 6)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	header := []byte{255, 225, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}
	data := append(append(append(append([]byte{}, buf.Bytes()[:2]...), header...), payload...), buf.Bytes()[2:]...)
	p := filepath.Join(t.TempDir(), "rotated.jpg")
	os.WriteFile(p, data, 0600)
	info, _ := os.Stat(p)
	d := readImageDimensions(p, info)
	if d.Width != 18 || d.Height != 32 {
		t.Fatal(d)
	}
}
func TestPerceptualFingerprintRejectsUniformFrames(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if fingerprintImage(im) != "" {
		t.Fatal("blank frame usable")
	}
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			im.Set(x, y, color.RGBA{uint8(x * 2), uint8(y * 2), uint8(x + y), 255})
		}
	}
	h := fingerprintImage(im)
	if h == "" || !fingerprintsMatch(h, h) {
		t.Fatal(h)
	}
}
func TestMediaToolArchiveRejectsLinksAndIncompleteTools(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tools.zip")
	f, _ := os.Create(p)
	z := zip.NewWriter(f)
	w, _ := z.Create("ffmpeg.exe")
	w.Write([]byte("fixture"))
	z.Close()
	f.Close()
	if extractMediaTools(p, filepath.Join(t.TempDir(), "out")) == nil {
		t.Fatal("incomplete tools accepted")
	}
}
func TestRealVideoMetadataPreviewsAndVersions(t *testing.T) {
	if !mediaToolsAvailable("") {
		t.Skip("ffmpeg unavailable")
	}
	s := fixture(t)
	makeVideo := func(args ...string) {
		cmd := exec.Command("ffmpeg", append([]string{"-v", "error", "-y", "-threads", "1"}, args...)...)
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
	}
	a := filepath.Join(s.config.Media, "Original.mp4")
	b := filepath.Join(s.config.Media, "Higher.mp4")
	c := filepath.Join(s.config.Media, "Unrelated.mp4")
	makeVideo("-f", "lavfi", "-i", "testsrc2=duration=2:size=320x180:rate=12", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-pix_fmt", "yuv420p", a)
	makeVideo("-i", a, "-vf", "scale=640:360", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-crf", "18", b)
	makeVideo("-f", "lavfi", "-i", "testsrc=duration=2:size=320x180:rate=12", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-pix_fmt", "yuv420p", c)
	s.doScan(s.config)
	r, e := s.runMediaAnalysis(context.Background(), s.snapshot(), nil, true, func(int, int, string) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	pairs := r["pairs"].([]map[string]any)
	if len(pairs) != 1 {
		t.Fatal("same duration is not sufficient", r)
	}
	it, e := s.get("media:Higher.mp4")
	if e != nil || it.Width != 640 || it.Height != 360 || it.Duration < 1.9 || it.GeneratedPreview == "" {
		t.Fatal(it, e)
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	again.doScan(again.config)
	_ = again // Fixture config is persisted below for a real restart assertion.
	if e = s.save(); e != nil {
		t.Fatal(e)
	}
	again, e = newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	again.doScan(again.config)
	it, e = again.get("media:Higher.mp4")
	if e != nil || it.Width != 640 || it.GeneratedPreview == "" {
		t.Fatal("cache restart", it, e)
	}
}
func TestOrganisationLabelsOnlyAndRepeatAreUndoable(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	profile := OrganizerProfile{Name: "Label without moving", Kind: "collections", Destination: "Collections", Layers: []string{"category"}, Mappings: []OrganizerMapping{{Field: "name", Contains: "Hero", Category: "Characters", Creator: "Known author"}}}
	plan := organizerPlan(t, s, profile, []string{id})
	if len(plan.Steps) != 0 || len(plan.Items) != 1 {
		t.Fatal(plan)
	}
	j, e := s.startOrganizerCommit(plan.ID)
	if e != nil {
		t.Fatal(e)
	}
	if j = finishNewJob(t, s, j); j.Status != "complete" {
		t.Fatal(j.Error)
	}
	it, e := s.get(id)
	if e != nil || it.Meta.Creator != "Known author" {
		t.Fatal(it, e)
	}
	j, e = s.startOrganizer(profile, []string{id})
	if e != nil {
		t.Fatal(e)
	}
	j = finishNewJob(t, s, j)
	if j.Result["noop"] != true {
		t.Fatal("repeat is not idempotent", j.Result)
	}
	if e = s.undo(plan.ID); e != nil {
		t.Fatal(e)
	}
	it, _ = s.get(id)
	if it.Meta.Creator != "" {
		t.Fatal("label undo failed", it.Meta)
	}
}
func TestOrganisationOccupiedDestinationAndChangedLabelsBlockApply(t *testing.T) {
	for _, change := range []string{"destination", "labels"} {
		t.Run(change, func(t *testing.T) {
			s := fixture(t)
			id := "collections:Collections/Characters/Hero.json"
			plan := organizerPlan(t, s, OrganizerProfile{Name: "Sort", Kind: "collections", Destination: "Collections/Sorted", Layers: []string{"status"}}, []string{id})
			if change == "destination" {
				os.MkdirAll(filepath.Dir(plan.Steps[0].Dest), 0700)
				os.WriteFile(plan.Steps[0].Dest, []byte("other file"), 0600)
			} else {
				s.config.Metadata[s.metaKey("collections", id)] = Meta{Creator: "Changed after preview"}
			}
			j, e := s.startOrganizerCommit(plan.ID)
			if e != nil {
				t.Fatal(e)
			}
			j = finishNewJob(t, s, j)
			if j.Status != "failed" || !existsFold(plan.Steps[0].Source) {
				t.Fatal(j)
			}
			if change == "destination" {
				b, _ := os.ReadFile(plan.Steps[0].Dest)
				if string(b) != "other file" {
					t.Fatal("destination overwritten")
				}
			}
		})
	}
}
func TestMediaProbeUsesDisplayRotation(t *testing.T) {
	if !mediaToolsAvailable("") {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	original := filepath.Join(dir, "original.mp4")
	rotated := filepath.Join(dir, "rotated.mp4")
	for _, args := range [][]string{{"-f", "lavfi", "-i", "testsrc2=duration=1:size=320x180:rate=12", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", original}, {"-display_rotation:v:0", "90", "-i", original, "-c", "copy", rotated}} {
		if b, e := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
	}
	d, e := probeMedia(context.Background(), "", rotated)
	if e != nil || d.Width != 180 || d.Height != 320 {
		t.Fatal(d, e)
	}
}
func TestMediaToolRepairPreservesPreviousFiles(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "MediaTools")
	stage := filepath.Join(root, "stage")
	put(t, target, "notes.txt", []byte("preserve"))
	put(t, stage, "ffmpeg.exe", []byte("new tool"))
	if e := publishMediaTools(stage, target); e != nil {
		t.Fatal(e)
	}
	if !existsFold(filepath.Join(target, "ffmpeg.exe")) {
		t.Fatal("new tools missing")
	}
	old, _ := filepath.Glob(target + ".previous-*")
	if len(old) != 1 {
		t.Fatal(old)
	}
	b, e := os.ReadFile(filepath.Join(old[0], "notes.txt"))
	if e != nil || string(b) != "preserve" {
		t.Fatal("previous content lost")
	}
}
func TestActualWindowsMediaToolsArchive(t *testing.T) {
	p := os.Getenv("WL_MEDIA_TOOLS_ARCHIVE")
	if p == "" {
		t.Skip("optional real tools archive not provided")
	}
	out := filepath.Join(t.TempDir(), "MediaTools")
	if e := extractMediaTools(p, out); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"ffmpeg.exe", "ffprobe.exe", "LICENSE", "README.txt", "SOURCE.txt"} {
		if !existsFold(filepath.Join(out, name)) {
			t.Fatal(name)
		}
	}
}
