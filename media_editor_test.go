package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func editorAVFixture(t *testing.T) (*Studio, string) {
	t.Helper()
	if !mediaToolsAvailable("") {
		t.Skip("ffmpeg unavailable")
	}
	s := fixture(t)
	p := filepath.Join(s.config.Media, "Source.mp4")
	graph := "color=c=red:s=320x180:r=24:d=1[a];color=c=green:s=320x180:r=24:d=1[b];color=c=blue:s=320x180:r=24:d=1[c];color=c=yellow:s=320x180:r=24:d=1[d];[a][b][c][d]concat=n=4:v=1:a=0"
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", graph, "-f", "lavfi", "-i", "sine=frequency=600:duration=4", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", p}
	if out, e := exec.Command("ffmpeg", args...).CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	s.doScan(s.config)
	return s, "media:Source.mp4"
}
func editorRequest(info MediaEditorInfo) MediaEditRequest {
	return MediaEditRequest{ID: info.Item.ID, Root: info.Root, Size: info.Size, Modified: info.Modified, Name: "Edited", Folder: "Exports", Format: "mp4", Mode: "keep", Cut: "precise", Quality: "standard", Contrast: 1, FPS: 12}
}
func waitEditorJob(t *testing.T, s *Studio, j Job) Job {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		v, e := s.getJob(j.ID, false)
		if e != nil {
			t.Fatal(e)
		}
		if v.Status != "running" {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("editor job timeout")
	return Job{}
}
func TestMediaRangesKeepRemoveAndRejectEmpty(t *testing.T) {
	r, e := keptMediaRanges([]MediaRange{{1, 2}, {1.5, 3}}, "remove", 4)
	if e != nil || !reflect.DeepEqual(r, []MediaRange{{0, 1}, {3, 4}}) {
		t.Fatal(r, e)
	}
	if _, e = keptMediaRanges([]MediaRange{{0, 4}}, "remove", 4); e == nil {
		t.Fatal("empty output accepted")
	}
	if _, e = keptMediaRanges([]MediaRange{{3, 2}}, "keep", 4); e == nil {
		t.Fatal("backward range accepted")
	}
}
func TestPreciseMediaCutKeepsAudioLabelsOriginalAndUndo(t *testing.T) {
	s, id := editorAVFixture(t)
	key := s.metaKey("media", id)
	s.config.Metadata[key] = Meta{Creator: "Creator", Project: "Series", Category: "Video", Tags: "favourite", Order: 4}
	s.doScan(s.config)
	info, e := s.mediaEditorInfo(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	source := filepath.Join(info.Root, info.Item.Path)
	original, _ := fileHash(source)
	q := editorRequest(info)
	q.Mode = "remove"
	q.Ranges = []MediaRange{{1, 3}}
	j, e := s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	done := waitEditorJob(t, s, j)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	exported := done.Result["path"].(string)
	d, e := probeMedia(context.Background(), s.dir, exported)
	if e != nil || d.Duration < 1.85 || d.Duration > 2.2 {
		t.Fatal(d, e)
	}
	newid := done.Result["id"].(string)
	newinfo, e := s.mediaEditorInfo(context.Background(), newid)
	if e != nil || !newinfo.HasAudio || newinfo.Item.Meta.Creator != "Creator" || newinfo.Item.Meta.Project != "Series" || newinfo.Item.Meta.Order != 0 || newinfo.Item.Meta.Origin == "" {
		t.Fatal(newinfo, e)
	}
	b, e := sampleMedia(context.Background(), s.dir, exported, 1.5)
	if e != nil {
		t.Fatal(e)
	}
	im, e := png.Decode(bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	pixel := color.NRGBAModel.Convert(im.At(40, 40)).(color.NRGBA)
	if pixel.R < 180 || pixel.G < 180 || pixel.B > 80 {
		t.Fatal("removed middle footage was retained", pixel)
	}
	current, _ := fileHash(source)
	if current != original {
		t.Fatal("original was edited")
	}
	if e = s.undo(done.Result["undo"].(string)); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(exported); !os.IsNotExist(e) {
		t.Fatal("undo retained export", e)
	}
	if _, e = s.get(newid); e == nil {
		t.Fatal("undo did not update Media index")
	}
	current, _ = fileHash(source)
	if current != original {
		t.Fatal("undo touched original")
	}
}
func TestFrameGIFImageEditsAndNumberedExports(t *testing.T) {
	s, id := editorAVFixture(t)
	info, e := s.mediaEditorInfo(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		q := editorRequest(info)
		q.Format = "png"
		q.At = 2.5
		q.Name = "Frame"
		j, e := s.startMediaExport(q, false)
		if e != nil {
			t.Fatal(e)
		}
		v := waitEditorJob(t, s, j)
		if v.Status != "complete" {
			t.Fatal(v.Error)
		}
		want := "Frame.png"
		if i == 1 {
			want = "Frame (2).png"
		}
		if filepath.Base(v.Result["path"].(string)) != want {
			t.Fatal(v.Result)
		}
	}
	q := editorRequest(info)
	q.Format = "gif"
	q.Ranges = []MediaRange{{.1, .6}}
	q.MaxEdge = 160
	q.Name = "Loop"
	j, e := s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	v := waitEditorJob(t, s, j)
	if v.Status != "complete" {
		t.Fatal(v.Error)
	}
	f, _ := os.Open(v.Result["path"].(string))
	g, e := gif.DecodeAll(f)
	f.Close()
	if e != nil || len(g.Image) < 2 || g.LoopCount != 0 || g.Config.Width > 160 {
		t.Fatal("GIF was not an animated loop", e)
	}
	imageID := "media:Exports/Frame.png"
	imageInfo, e := s.mediaEditorInfo(context.Background(), imageID)
	if e != nil {
		t.Fatal(e)
	}
	q = editorRequest(imageInfo)
	q.Format = "jpg"
	q.Name = "Cropped"
	q.Crop = MediaCrop{10, 20, 100, 60}
	q.Rotate = 90
	q.Brightness = .1
	q.Contrast = 1.1
	j, e = s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	v = waitEditorJob(t, s, j)
	if v.Status != "complete" {
		t.Fatal(v.Error)
	}
	d, e := probeMedia(context.Background(), s.dir, v.Result["path"].(string))
	if e != nil || d.Width != 60 || d.Height != 100 {
		t.Fatal("crop/rotation dimensions", d, e)
	}
	if _, e := os.Stat(filepath.Join(s.config.Media, "Exports/Frame.png")); e != nil {
		t.Fatal("image original lost", e)
	}
}
func TestMediaExportCancelAndSourceStampValidation(t *testing.T) {
	s, id := editorAVFixture(t)
	info, e := s.mediaEditorInfo(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	q := editorRequest(info)
	q.Modified++
	j, e := s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	v := waitEditorJob(t, s, j)
	if v.Status != "failed" {
		t.Fatal("changed source accepted", v)
	}
	q = editorRequest(info)
	j, e = s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	_, _ = s.getJob(j.ID, true)
	v = waitEditorJob(t, s, j)
	if v.Status != "cancelled" {
		t.Fatal(v)
	}
	matches, _ := filepath.Glob(filepath.Join(info.Root, "Exports", "*"))
	if len(matches) > 0 {
		t.Fatal("cancel published output", matches)
	}
	stages, _ := filepath.Glob(filepath.Join(info.Root, ".wlstudio-editor", "export-*"))
	if len(stages) > 0 {
		t.Fatal("cancel retained staging", stages)
	}
	encoded, e := json.Marshal(info)
	if e != nil {
		t.Fatal(e)
	}
	var shape map[string]any
	_ = json.Unmarshal(encoded, &shape)
	if _, ok := shape["modified"].(string); !ok {
		t.Fatal("source timestamp would lose precision in JavaScript")
	}
}
func TestSavedMomentsSurviveRestartAndMove(t *testing.T) {
	s, id := editorAVFixture(t)
	info, e := s.mediaEditorInfo(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.setMediaMoment(id, MediaMoment{Name: "Favourite", Mode: "keep", Ranges: []MediaRange{{.2, .8}}}, false)
	if e != nil {
		t.Fatal(e)
	}
	s.mu.Lock()
	before := s.config.Metadata[s.metaKey("media", id)].Moments
	s.mu.Unlock()
	p, e := s.plan("move", []string{id}, "", "Saved", "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.commitReviewed(p.ID); e != nil {
		t.Fatal(e)
	}
	moved := "media:Saved/Source.mp4"
	if s.config.Metadata[s.metaKey("media", moved)].Moments != before {
		t.Fatal("move lost bookmarks")
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	again.doScan(again.config)
	it, e := again.get(moved)
	if e != nil || len(readMoments(it.Meta)) != 1 {
		t.Fatal("restart lost bookmarks", e)
	}
	_ = info
}
func TestOldAnalysisUpgradeBackupAndCachedReportRecovery(t *testing.T) {
	s := fixture(t)
	a := filepath.Join(s.config.Media, "A.mp4")
	b := filepath.Join(s.config.Media, "B.mp4")
	_ = os.WriteFile(a, []byte("old cached source A"), 0600)
	_ = os.WriteFile(b, []byte("old cached source B"), 0600)
	fingerprints := []string{"abcd1234abcd1234:8090a0", "abcd1234abcd1234:8090a0", "abcd1234abcd1234:8090a0", "abcd1234abcd1234:8090a0", "abcd1234abcd1234:8090a0", "abcd1234abcd1234:8090a0"}
	for _, p := range []string{a, b} {
		st, _ := os.Stat(p)
		s.mediaCache[p] = MediaDetails{Size: st.Size(), Modified: st.ModTime().UnixNano(), Width: 1920, Height: 1080, Duration: 40, Codec: "h264", Poster: "0123456789abcdef0123456789abcdef.jpg", Fingerprints: fingerprints, SamplesRead: true}
	}
	s.config.Metadata[s.metaKey("media", "media:A.mp4")] = Meta{Creator: "Old creator", Project: "Old series"}
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	if e := s.persistMediaCache(); e != nil {
		t.Fatal(e)
	}
	cachePath := filepath.Join(s.dir, "media-details-cache.json")
	oldCache, _ := os.ReadFile(cachePath)
	oldSettings, _ := os.ReadFile(filepath.Join(s.dir, "settings.json"))
	next, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	next.doScan(next.config)
	newCache, _ := os.ReadFile(cachePath)
	if !bytes.Equal(oldCache, newCache) {
		t.Fatal("opening upgrade rewrote analysis cache")
	}
	backups, _ := filepath.Glob(filepath.Join(s.dir, "UpgradeBackups", "before-0.8.0-*"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	saved, _ := os.ReadFile(filepath.Join(backups[0], "media-details-cache.json"))
	if !bytes.Equal(saved, oldCache) {
		t.Fatal("analysis backup changed bytes")
	}
	saved, _ = os.ReadFile(filepath.Join(backups[0], "settings.json"))
	if !bytes.Equal(saved, oldSettings) {
		t.Fatal("settings backup changed bytes")
	}
	// Neither cached-report recovery nor reopening a saved report invokes tools.
	t.Setenv("PATH", t.TempDir())
	r, e := next.cachedMediaVersions(context.Background(), next.snapshot(), nil, func(int, int, string) error { return nil })
	if e != nil || r["reused"] != 2 || len(r["pairs"].([]map[string]any)) != 1 {
		t.Fatal(r, e)
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	again.doScan(again.config)
	r, e = again.savedMediaVersions()
	if e != nil || len(r["pairs"].([]map[string]any)) != 1 {
		t.Fatal(r, e)
	}
	if !reflect.DeepEqual(again.mediaCache[a].Fingerprints, fingerprints) {
		t.Fatal("fingerprints invalidated")
	}
	newCache, _ = os.ReadFile(cachePath)
	if !bytes.Equal(newCache, oldCache) {
		t.Fatal("cached report rewrote old analysis")
	}
	_ = os.WriteFile(a, []byte("externally changed"), 0600)
	again.doScan(again.config)
	r, e = again.savedMediaVersions()
	if e != nil || len(r["pairs"].([]map[string]any)) != 0 || r["omittedChanged"] != 1 {
		t.Fatal("stale pair retained", r, e)
	}
	if _, e = keptMediaRanges(nil, "bad", 1); e == nil || errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestImageCropCannotEscapeBounds(t *testing.T) {
	info := MediaEditorInfo{Root: "root", Size: 1, Modified: 2, Item: Item{Width: 10, Height: 10}}
	q := editorRequest(info)
	q.Format = "png"
	q.Crop = MediaCrop{8, 8, 10, 10}
	if _, e := validateMediaEdit(q, info, false); e == nil {
		t.Fatal("out-of-bounds crop accepted")
	}
}

func TestFastCopyAndCompatiblePreviewPreserveSource(t *testing.T) {
	s, id := editorAVFixture(t)
	info, e := s.mediaEditorInfo(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	source := filepath.Join(info.Root, info.Item.Path)
	before, _ := fileHash(source)
	q := editorRequest(info)
	q.Cut = "fast"
	q.Ranges = []MediaRange{{1, 2}}
	q.Name = "Fast copy"
	j, e := s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	v := waitEditorJob(t, s, j)
	if v.Status != "complete" {
		t.Fatal(v.Error)
	}
	d, e := probeMedia(context.Background(), s.dir, v.Result["path"].(string))
	if e != nil || d.Codec != "h264" {
		t.Fatal(d, e)
	}
	q = editorRequest(info)
	q.At = 1
	j, e = s.startMediaExport(q, true)
	if e != nil {
		t.Fatal(e)
	}
	v = waitEditorJob(t, s, j)
	if v.Status != "complete" {
		t.Fatal(v.Error)
	}
	key := v.Result["key"].(string)
	d, e = probeMedia(context.Background(), s.dir, filepath.Join(s.dir, "editor-previews", key+".mp4"))
	if e != nil || d.Duration > 3.1 || d.Width > 1280 {
		t.Fatal(d, e)
	}
	after, _ := fileHash(source)
	if after != before {
		t.Fatal("preview/fast copy changed the original")
	}
}
func TestConcurrentMediaCacheCheckpointsRemainValid(t *testing.T) {
	s := fixture(t)
	s.mediaCache["old source"] = MediaDetails{Width: 1920, Height: 1080, Fingerprints: []string{"abcd1234abcd1234:8090a0"}}
	errors := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			for n := 0; n < 10; n++ {
				if e := s.persistMediaCache(); e != nil {
					errors <- e
					return
				}
			}
			errors <- nil
		}()
	}
	for i := 0; i < 8; i++ {
		if e := <-errors; e != nil {
			t.Fatal(e)
		}
	}
	var saved map[string]MediaDetails
	b, e := os.ReadFile(filepath.Join(s.dir, "media-details-cache.json"))
	if e != nil || json.Unmarshal(b, &saved) != nil || !reflect.DeepEqual(saved["old source"].Fingerprints, s.mediaCache["old source"].Fingerprints) {
		t.Fatal("concurrent checkpoints lost existing analysis", e)
	}
}

func TestTransparentImageAndOddVideoFrameExports(t *testing.T) {
	if !mediaToolsAvailable("") {
		t.Skip("ffmpeg unavailable")
	}
	s := fixture(t)
	im := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	im.SetNRGBA(20, 20, color.NRGBA{255, 0, 0, 255})
	p := filepath.Join(s.config.Media, "Transparent.png")
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = png.Encode(f, im); e != nil {
		t.Fatal(e)
	}
	f.Close()
	s.doScan(s.config)
	info, e := s.mediaEditorInfo(context.Background(), "media:Transparent.png")
	if e != nil {
		t.Fatal(e)
	}
	q := editorRequest(info)
	q.Format = "png"
	q.Flip = true
	j, e := s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	v := waitEditorJob(t, s, j)
	if v.Status != "complete" {
		t.Fatal(v.Error)
	}
	f, _ = os.Open(v.Result["path"].(string))
	decoded, e := png.Decode(f)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	_, _, _, alpha := decoded.At(0, 0).RGBA()
	if alpha != 0 {
		t.Fatal("PNG transparency was lost")
	}
	video := filepath.Join(s.config.Media, "Odd.webm")
	b, e := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=duration=1:size=321x181:rate=12", "-c:v", "libvpx-vp9", "-threads", "1", video).CombinedOutput()
	if e != nil {
		t.Fatal(e, string(b))
	}
	s.doScan(s.config)
	info, e = s.mediaEditorInfo(context.Background(), "media:Odd.webm")
	if e != nil {
		t.Fatal(e)
	}
	q = editorRequest(info)
	q.Format = "png"
	q.Name = "Odd frame"
	j, e = s.startMediaExport(q, false)
	if e != nil {
		t.Fatal(e)
	}
	v = waitEditorJob(t, s, j)
	if v.Status != "complete" {
		t.Fatal(v.Error)
	}
	d, e := probeMedia(context.Background(), s.dir, v.Result["path"].(string))
	if e != nil || d.Width != 321 || d.Height != 181 {
		t.Fatal("full-resolution odd frame was rounded", d, e)
	}
}

func TestLargeCacheReaderRetainsEveryLegacyEntry(t *testing.T) {
	dir := t.TempDir()
	cache := map[string]MediaDetails{}
	for n := 0; n < 10000; n++ {
		cache[fmt.Sprintf("legacy/path/%05d.mp4", n)] = MediaDetails{Size: int64(n), Modified: 1790000000000000000 + int64(n), Width: 1920, Height: 1080, Duration: 40, Codec: "h264", Fingerprints: []string{"abcd1234abcd1234:8090a0"}, Error: strings.Repeat("x", 400)}
	}
	path := filepath.Join(dir, "media-details-cache.json")
	if e := atomicJSON(path, cache); e != nil {
		t.Fatal(e)
	}
	before, _ := fileHash(path)
	s, e := newStudio(dir)
	if e != nil {
		t.Fatal(e)
	}
	if len(s.mediaCache) != len(cache) {
		t.Fatal("legacy entries lost", len(s.mediaCache))
	}
	for key, want := range cache {
		if !reflect.DeepEqual(s.mediaCache[key], want) {
			t.Fatal("legacy fields changed", key)
		}
	}
	after, _ := fileHash(path)
	if before != after {
		t.Fatal("reader rewrote saved work")
	}
}
