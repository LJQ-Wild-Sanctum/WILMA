package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func renameTestProfile(kind string) RenameProfile {
	return RenameProfile{Name: "Folder naming", Kind: kind, Template: "{folders} - {name}", FolderDepth: 3, KeepOriginal: true, Start: 1, Digits: 3, Conflict: "keepboth"}
}
func renameTestPlan(t *testing.T, s *Studio, p RenameProfile, ids []string) Plan {
	t.Helper()
	j, e := s.startRenamePreview(p, ids)
	if e != nil {
		t.Fatal(e)
	}
	j = finishNewJob(t, s, j)
	if j.Status != "complete" {
		t.Fatal(j.Error)
	}
	plan, ok := j.Result["plan"].(Plan)
	if !ok {
		t.Fatal(j.Result)
	}
	return plan
}
func applyTestRename(t *testing.T, s *Studio, p Plan) {
	t.Helper()
	j, e := s.startOrganizerCommit(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	if j = finishNewJob(t, s, j); j.Status != "complete" || j.Kind != "renameapply" {
		t.Fatal(j)
	}
}

func TestFolderNamingTokensAndMissingProperties(t *testing.T) {
	it := Item{Kind: "media", Name: "0", Folder: "Studio/Game/Images/Outfits", Ext: ".webp", Width: 2160, Height: 3840, Duration: 12.25, Animation: "animated", Meta: Meta{Creator: "Artist", Theme: "Fantasy"}}
	p := renameTestProfile("media")
	p.FolderDepth = 2
	p.Template = "{folders} - {name} - {resolution} - {orientation} - {dimensions} - {duration} - {n}"
	n, e := proposedRename(it, "/Library", p, 0)
	if e != nil || n != "Images - Outfits - 0 - 4K - Portrait - 2160x3840 - 12.25s - 001" {
		t.Fatal(n, e)
	}
	it.Width, it.Height = 1197, 1801
	p.Template = "{name} - {resolution} - {dimensions}"
	n, e = proposedRename(it, "/Library", p, 0)
	if e != nil || n != "0 - 1080p - 1197x1801" {
		t.Fatal(n, e)
	}
	it.Width = 0
	if _, e = proposedRename(it, "/Library", p, 0); e == nil {
		t.Fatal("unknown dimensions silently named")
	}
	p = renameTestProfile("scenes")
	n, e = proposedRename(Item{Kind: "scenes", Folder: "MySaves/Showroom/Story/Chapter", Name: "0", Ext: ".json"}, "/SandboxSaveGames", p, 0)
	if e != nil || n != "Story - Chapter - 0" {
		t.Fatal(n, e)
	}
	p.Template = "{name} - {resolution}"
	if validateRenameProfile(p) == nil {
		t.Fatal("media properties accepted for game saves")
	}
	p = renameTestProfile("media")
	p.Template = "{folders}"
	if validateRenameProfile(p) == nil {
		t.Fatal("lost original name without explicit opt-out")
	}
	p.KeepOriginal = false
	if e = validateRenameProfile(p); e != nil {
		t.Fatal(e)
	}
	p.Template = "{folders} - {name}"
	p.FolderDepth = 0
	longFolder := strings.Repeat("Long folder ", 10) + "End"
	longItem := Item{Kind: "media", Name: "0", Ext: ".jpg", Folder: longFolder}
	if got, e := proposedRename(longItem, "/Library", p, 0); e != nil || got != longFolder+" - 0" {
		t.Fatal("Chosen folder text was silently truncated", got, e)
	}
	p.Template = "{unknown}"
	if validateRenameProfile(p) == nil {
		t.Fatal("unsupported token")
	}
	p = renameTestProfile("media")
	p.FolderDepth = 0
	p.Template = "{folders} - {name}"
	it.Width = 1197
	it.Name = "Studio - Game - Images - Outfits - 0"
	n, e = proposedRename(it, "/Library", p, 0)
	if e != nil || n != it.Name {
		t.Fatal("duplicate prefix", n, e)
	}
}
func TestFolderRenameKeepsWLSaveThumbnailsAndUndo(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	key := s.metaKey("collections", id)
	s.config.Metadata[key] = Meta{Creator: "Ava", Favorite: true, Notes: "keep"}
	s.doScan(s.config)
	original, _ := os.ReadFile(filepath.Join(s.config.Library, "Collections/Characters/Hero.json"))
	p := renameTestPlan(t, s, renameTestProfile("collections"), []string{id})
	if !p.Renamed || !p.Organized || len(p.Steps) != 2 || !p.Steps[0].QuickHash {
		t.Fatal(p)
	}
	applyTestRename(t, s, p)
	name := "collections:Collections/Characters/Characters - Hero.json"
	it, e := s.get(name)
	if e != nil || it.Meta.Creator != "Ava" || !it.Meta.Favorite {
		t.Fatal(it, e)
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Characters/Characters - Hero.PNG")); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(s.config.Library, it.Path))
	if !bytes.Equal(b, original) {
		t.Fatal("JSON bytes changed")
	}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.get(id); e != nil {
		t.Fatal(e)
	}
	if s.config.Metadata[key].Creator != "Ava" {
		t.Fatal("labels lost")
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Characters/Hero.PNG")); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections")); e != nil {
		t.Fatal("master folder changed")
	}
}
func TestFolderRenameCollisionsAndSkipOnlyConflicts(t *testing.T) {
	for _, policy := range []string{"keepboth", "skip"} {
		t.Run(policy, func(t *testing.T) {
			s := fixture(t)
			put(t, s.config.Media, "Album/0.jpg", []byte("zero"))
			put(t, s.config.Media, "Album/1.jpg", []byte("one"))
			put(t, s.config.Media, "Album/Album - 0.JPG", []byte("unrelated"))
			s.doScan(s.config)
			p := renameTestProfile("media")
			p.Conflict = policy
			plan := renameTestPlan(t, s, p, []string{"media:Album/0.jpg", "media:Album/1.jpg"})
			applyTestRename(t, s, plan)
			if policy == "skip" {
				if len(plan.Items) != 1 || !existsFold(filepath.Join(s.config.Media, "Album/0.jpg")) {
					t.Fatal(plan)
				}
			} else if !existsFold(filepath.Join(s.config.Media, "Album/Album - 0 (2).jpg")) {
				t.Fatal("free numbered name missing", plan)
			}
			if !existsFold(filepath.Join(s.config.Media, "Album/Album - 1.jpg")) {
				t.Fatal("non-conflicting file skipped")
			}
			b, _ := os.ReadFile(filepath.Join(s.config.Media, "Album/Album - 0.JPG"))
			if string(b) != "unrelated" {
				t.Fatal("existing destination changed")
			}
		})
	}
}
func TestRenameChangedFilesAndLateCollisionAreBlocked(t *testing.T) {
	for _, change := range []string{"source", "destination", "labels"} {
		t.Run(change, func(t *testing.T) {
			s := fixture(t)
			id := "collections:Collections/Characters/Hero.json"
			p := renameTestPlan(t, s, renameTestProfile("collections"), []string{id})
			switch change {
			case "source":
				put(t, s.config.Library, "Collections/Characters/Hero.json", []byte("changed"))
			case "destination":
				put(t, s.config.Library, "Collections/Characters/Characters - Hero.json", []byte("unrelated"))
			case "labels":
				s.config.Metadata[s.metaKey("collections", id)] = Meta{Notes: "new notes"}
			}
			j, e := s.startOrganizerCommit(p.ID)
			if e == nil {
				j = finishNewJob(t, s, j)
				if j.Status != "failed" {
					t.Fatal(j)
				}
			}
			if !existsFold(filepath.Join(s.config.Library, "Collections/Characters/Hero.json")) {
				t.Fatal("original moved after change")
			}
		})
	}
}
func TestRenameLargeSparseMediaIsBoundedAndPreservesAnalysis(t *testing.T) {
	s := fixture(t)
	path := filepath.Join(s.config.Media, "Album", "0.mp4")
	os.MkdirAll(filepath.Dir(path), 0700)
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(9 << 30); e != nil {
		f.Close()
		t.Skip(e)
	}
	f.Close()
	put(t, s.config.Media, "Album/Other.mp4", []byte("other"))
	s.doScan(s.config)
	id := "media:Album/0.mp4"
	other := "media:Album/Other.mp4"
	st, _ := os.Stat(path)
	otherSt, _ := os.Stat(filepath.Join(s.config.Media, "Album/Other.mp4"))
	d := MediaDetails{Size: st.Size(), Modified: st.ModTime().UnixNano(), Width: 3840, Height: 2160, Duration: 42, Fingerprints: []string{"123456789abcdef0:708090"}, SamplesRead: true, Poster: "0123456789abcdef0123456789abcdef.jpg"}
	s.mediaCache[path] = d
	s.mediaCache[filepath.Join(s.config.Media, "Album/Other.mp4")] = MediaDetails{Size: otherSt.Size(), Modified: otherSt.ModTime().UnixNano(), Fingerprints: d.Fingerprints}
	s.config.Metadata[s.metaKey("media", id)] = Meta{Creator: "Artist", Moments: `[{"id":"moment","label":"keep"}]`}
	s.doScan(s.config)
	if e = s.saveMediaVersionReport(s.snapshot(), map[string]any{"checked": 2, "reused": 2, "pairs": []map[string]any{{"a": id, "b": other, "matchingFrames": 1, "sampledFrames": 1, "reason": "keep reason", "method": "visual"}}}); e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	p := renameTestPlan(t, s, renameTestProfile("media"), []string{id})
	applyTestRename(t, s, p)
	if time.Since(start) > 3*time.Second {
		t.Fatal("rename read a multi-GB file", time.Since(start))
	}
	newPath := filepath.Join(s.config.Media, "Album/Album - 0.mp4")
	if !reflect.DeepEqual(s.mediaCache[newPath], d) {
		t.Fatal("analysis lost")
	}
	if s.config.Metadata[s.metaKey("media", "media:Album/Album - 0.mp4")].Creator != "Artist" {
		t.Fatal("labels lost")
	}
	report, e := s.savedMediaVersions()
	if e != nil || report["omittedChanged"] != 0 {
		t.Fatal(report, e)
	}
	pairs := report["pairs"].([]map[string]any)
	if len(pairs) != 1 || pairs[0]["a"] != "media:Album/Album - 0.mp4" || pairs[0]["reason"] != "keep reason" {
		t.Fatal(report)
	}
	if e = s.undo(p.ID); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(s.mediaCache[path], d) {
		t.Fatal("undo lost fingerprints")
	}
	report, e = s.savedMediaVersions()
	if e != nil || report["omittedChanged"] != 0 || report["pairs"].([]map[string]any)[0]["a"] != id {
		t.Fatal(report, e)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("undo read whole video", time.Since(start))
	}
}
func TestRenamePresetsPersistAndDoNotChangeAssignments(t *testing.T) {
	s := fixture(t)
	p := renameTestProfile("collections")
	if e := s.saveRenameProfile(p, false); e != nil {
		t.Fatal(e)
	}
	again, e := newStudio(s.dir)
	if e != nil || len(again.config.Renamers) != 1 {
		t.Fatal(e)
	}
	p = again.config.Renamers[0]
	if p.Template != "{folders} - {name}" {
		t.Fatal(p)
	}
	if e = again.saveRenameProfile(p, true); e != nil {
		t.Fatal(e)
	}
}
func TestAnimationHeadersAndWebPDimensions(t *testing.T) {
	dir := t.TempDir()
	palette := color.Palette{color.Black, color.White}
	frame := image.NewPaletted(image.Rect(0, 0, 8, 6), palette)
	for _, animated := range []bool{false, true} {
		name := "still.gif"
		g := &gif.GIF{Image: []*image.Paletted{frame}, Delay: []int{5}}
		if animated {
			name = "animated.gif"
			g.Image = append(g.Image, frame)
			g.Delay = append(g.Delay, 5)
		}
		path := filepath.Join(dir, name)
		f, _ := os.Create(path)
		if e := gif.EncodeAll(f, g); e != nil {
			t.Fatal(e)
		}
		f.Close()
		st, _ := os.Stat(path)
		d := readImageDimensions(path, st)
		want := "still"
		if animated {
			want = "animated"
		}
		if d.Animation != want || d.Width != 8 || d.Height != 6 {
			t.Fatal(d)
		}
	}
	chunk := func(kind string, payload []byte) []byte {
		b := append([]byte(kind), make([]byte, 4)...)
		binary.LittleEndian.PutUint32(b[4:], uint32(len(payload)))
		b = append(b, payload...)
		if len(payload)%2 != 0 {
			b = append(b, 0)
		}
		return b
	}
	x := make([]byte, 10)
	x[0] = 2
	x[4], x[5] = 0x7f, 0x07
	x[7], x[8] = 0x37, 0x04 // 1920x1080
	fr := make([]byte, 16)
	fr[12] = 100
	body := append([]byte("WEBP"), chunk("VP8X", x)...)
	body = append(body, chunk("ANIM", make([]byte, 6))...)
	body = append(body, chunk("ANMF", fr)...)
	body = append(body, chunk("ANMF", fr)...)
	data := append([]byte("RIFF"), make([]byte, 4)...)
	binary.LittleEndian.PutUint32(data[4:], uint32(len(body)))
	data = append(data, body...)
	path := filepath.Join(dir, "animation.webp")
	os.WriteFile(path, data, 0600)
	st, _ := os.Stat(path)
	d := readImageDimensions(path, st)
	if d.Animation != "animated" || d.Width != 1920 || d.Height != 1080 || d.Duration != .2 || d.Frames != 2 {
		t.Fatal(d)
	}
	data[20] = 0
	os.WriteFile(path, data, 0600)
	st, _ = os.Stat(path)
	d = readImageDimensions(path, st)
	if d.Animation != "still" {
		t.Fatal(d)
	}
	// A PNG animation control chunk can be detected without decoding IDAT.
	var out bytes.Buffer
	png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 9, 7)))
	data = out.Bytes()
	ctl := make([]byte, 20)
	binary.BigEndian.PutUint32(ctl[:4], 8)
	copy(ctl[4:8], "acTL")
	binary.BigEndian.PutUint32(ctl[8:12], 2)
	data = append(append(append([]byte{}, data[:33]...), ctl...), data[33:]...)
	path = filepath.Join(dir, "animated.apng")
	os.WriteFile(path, data, 0600)
	st, _ = os.Stat(path)
	d = readImageDimensions(path, st)
	if d.Animation != "animated" || d.Width != 9 || d.Height != 7 {
		t.Fatal(d)
	}
	path = filepath.Join(dir, "bad.webp")
	os.WriteFile(path, []byte("not an image"), 0600)
	st, _ = os.Stat(path)
	d = readImageDimensions(path, st)
	if d.Animation != "unknown" || d.Width != 0 {
		t.Fatal("corrupt WebP classified as still", d)
	}
}
func TestImageIndexUpgradeRetainsMediaFingerprints(t *testing.T) {
	s := fixture(t)
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 12)))
	put(t, s.config.Media, "Still.png", b.Bytes())
	put(t, s.config.Library, "CustomAssets/Pack/Textures/Still.png", b.Bytes())
	s.doScan(s.config)
	path := filepath.Join(s.config.Media, "Still.png")
	st, _ := os.Stat(path)
	d := MediaDetails{Size: st.Size(), Modified: st.ModTime().UnixNano(), Fingerprints: []string{"123456789abcdef0:708090"}, SamplesRead: true}
	s.mediaCache[path] = d
	dim := s.imageCache[path]
	dim.Animation = ""
	s.imageCache[path] = dim
	assetPath := filepath.Join(s.config.Library, "CustomAssets/Pack/Textures/Still.png")
	assetDim := s.imageCache[assetPath]
	assetDim.Animation = ""
	s.imageCache[assetPath] = assetDim
	s.doScan(s.config)
	if s.scan.ReadImages != 1 || s.imageCache[assetPath].Animation != "" {
		t.Fatal("Media animation update needlessly reread cached game textures", s.scan.ReadImages)
	}
	if !reflect.DeepEqual(s.mediaCache[path], d) {
		t.Fatal("reading animation headers invalidated old visual samples")
	}
	if s.imageCache[path].Animation != "still" {
		t.Fatal(s.imageCache[path])
	}
	s.doScan(s.config)
	if s.scan.ReadImages != 0 {
		t.Fatal("animation metadata not cached", s.scan.ReadImages)
	}
}
func TestSimilarityBroaderModesFindPreviouslyMissedFrames(t *testing.T) {
	a := mediaVersionCandidate{Item{ID: "a", Ext: ".mp4"}, MediaDetails{Duration: 60, Fingerprints: []string{}}}
	b := mediaVersionCandidate{Item{ID: "b", Ext: ".mp4"}, MediaDetails{Duration: 60.8, Fingerprints: []string{}}}
	for i := 0; i < 6; i++ {
		a.details.Fingerprints = append(a.details.Fingerprints, fmt.Sprintf("%016x:708090", uint64(0x1020304050607080+uint64(i)*101)))
		v := parseMediaFingerprint(a.details.Fingerprints[i]).hash ^ 0x0101010101010101
		if i >= 4 {
			v = ^v
		}
		b.details.Fingerprints = append(b.details.Fingerprints, fmt.Sprintf("%016x:708090", v))
	}
	strict, _, e := findMediaVersionsWithOptions(context.Background(), []mediaVersionCandidate{a, b}, mediaMatchOptions{"strict", 5000}, func(int, string) error { return nil })
	if e != nil || len(strict) != 0 {
		t.Fatal(strict, e)
	}
	for _, mode := range []string{"balanced", "broad"} {
		pairs, _, e := findMediaVersionsWithOptions(context.Background(), []mediaVersionCandidate{a, b}, mediaMatchOptions{mode, 5000}, func(int, string) error { return nil })
		if e != nil || len(pairs) != 1 || pairs[0]["matchingFrames"] != 4 {
			t.Fatal(mode, pairs, e)
		}
	}
}
func TestSimilarityContinuesAfterReportLimitAndKeepsStrongMatches(t *testing.T) {
	rng := rand.New(rand.NewSource(51))
	entries := []mediaVersionCandidate{}
	for i := 0; i < 230; i++ {
		f := fmt.Sprintf("%016x:708090", rng.Uint64())
		entries = append(entries, mediaVersionCandidate{Item{ID: fmt.Sprintf("%d-a", i), Ext: ".png"}, MediaDetails{Fingerprints: []string{f}}}, mediaVersionCandidate{Item{ID: fmt.Sprintf("%d-b", i), Ext: ".png"}, MediaDetails{Fingerprints: []string{f}}})
	}
	visited := 0
	pairs, truncated, e := findMediaVersionsWithOptions(context.Background(), entries, mediaMatchOptions{"strict", 200}, func(i int, _ string) error { visited = i + 1; return nil })
	if e != nil || !truncated || len(pairs) != 200 || visited != len(entries) {
		t.Fatal(e, truncated, len(pairs), visited)
	}
	pairs, truncated, e = findMediaVersionsWithOptions(context.Background(), entries, mediaMatchOptions{"strict", 5000}, func(int, string) error { return nil })
	if e != nil || truncated || len(pairs) != 230 {
		t.Fatal(e, truncated, len(pairs))
	}
}
func TestMetadataLeadsDoNotTreatDurationAloneAsDuplicates(t *testing.T) {
	entries := []mediaVersionCandidate{{Item{ID: "a", Name: "Lara rooftop 1080p", Ext: ".mp4"}, MediaDetails{Duration: 12.001}}, {Item{ID: "b", Name: "Lara rooftop 4k", Ext: ".mp4"}, MediaDetails{Duration: 12.01}}, {Item{ID: "c", Name: "Different scene", Ext: ".mp4"}, MediaDetails{Duration: 12.001}}, {Item{ID: "d", Name: "0", Ext: ".jpg"}, MediaDetails{}}, {Item{ID: "e", Name: "0", Ext: ".jpg"}, MediaDetails{}}}
	pairs, _, e := findMediaVersionsWithOptions(context.Background(), entries, mediaMatchOptions{"metadata", 5000}, func(int, string) error { return nil })
	if e != nil || len(pairs) != 1 || pairs[0]["method"] != "metadata" {
		t.Fatal(pairs, e)
	}
	if normalizedMediaName("Lara_Rooftop_2160p_HEVC") != "lara rooftop" {
		t.Fatal("quality words not removed")
	}
}
func TestCachedComparisonUsesOldFingerprintsWithoutDecoding(t *testing.T) {
	s := fixture(t)
	for _, name := range []string{"First.mp4", "Second.mp4"} {
		put(t, s.config.Media, name, []byte("no actual video; old analysis supplied"))
	}
	s.doScan(s.config)
	s.mu.Lock()
	for _, it := range s.scan.Items {
		if it.Kind == "media" {
			path := filepath.Join(s.config.Media, it.Path)
			st, _ := os.Stat(path)
			s.mediaCache[path] = MediaDetails{Size: st.Size(), Modified: st.ModTime().UnixNano(), Duration: 12, Width: 1920, Height: 1080, Fingerprints: []string{"123456789abcdef0:708090", "123456789abcdef1:708090", "123456789abcdef2:708090", "123456789abcdef3:708090", "123456789abcdef4:708090", "123456789abcdef5:708090"}}
		}
	}
	s.mu.Unlock()
	s.persistMediaCache()
	s.save()
	before, _ := os.ReadFile(filepath.Join(s.dir, "media-details-cache.json"))
	r, e := s.cachedMediaVersionsOptions(context.Background(), s.snapshot(), nil, MediaAnalysisOptions{MatchMode: "broad"}, func(int, int, string) error { return nil })
	if e != nil || len(r["pairs"].([]map[string]any)) != 1 {
		t.Fatal(r, e)
	}
	after, _ := os.ReadFile(filepath.Join(s.dir, "media-details-cache.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("cached comparison rewrote old analysis")
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	report, e := again.savedMediaVersions()
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(report)
	if !bytes.Contains(b, []byte(`"matchMode":"broad"`)) {
		t.Fatal(string(b))
	}
}
func TestBatchedSamplesRetainLegacyPositions(t *testing.T) {
	if !mediaToolsAvailable("") {
		t.Skip("local tools missing")
	}
	path := filepath.Join(t.TempDir(), "test.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=12", "-t", "3", "-c:v", "libx264", "-threads", "1", "-y", path)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	d, e := probeMedia(context.Background(), "", path)
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	actual, poster, e := sampleVideoFingerprints(context.Background(), "", path, d)
	batched := time.Since(start)
	if e != nil || len(actual) != 6 || len(poster) == 0 {
		t.Fatal(e, actual)
	}
	start = time.Now()
	for i, fraction := range []float64{.08, .24, .40, .56, .72, .88} {
		b, e := sampleMedia(context.Background(), "", path, d.Duration*fraction)
		if e != nil {
			t.Fatal(e)
		}
		im, e := png.Decode(bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		want := fingerprintImage(im)
		if actual[i] != want {
			t.Fatalf("batch changed sample position %d: %s vs %s", i, actual[i], want)
		}
	}
	t.Logf("six independent decodes: %s; two batched decodes: %s", time.Since(start), batched)
}
