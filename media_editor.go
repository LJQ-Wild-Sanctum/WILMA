package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type MediaCrop struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}
type MediaEditRequest struct {
	ID         string       `json:"id"`
	Root       string       `json:"root"`
	Size       int64        `json:"size"`
	Modified   int64        `json:"modified,string"`
	Name       string       `json:"name"`
	Folder     string       `json:"folder"`
	Format     string       `json:"format"`
	Mode       string       `json:"mode"`
	Cut        string       `json:"cut"`
	Ranges     []MediaRange `json:"ranges"`
	At         float64      `json:"at"`
	Mute       bool         `json:"mute"`
	MaxEdge    int          `json:"maxEdge"`
	FPS        int          `json:"fps"`
	Quality    string       `json:"quality"`
	Crop       MediaCrop    `json:"crop"`
	Rotate     int          `json:"rotate"`
	Flip       bool         `json:"flip"`
	Brightness float64      `json:"brightness"`
	Contrast   float64      `json:"contrast"`
}
type MediaEditorInfo struct {
	Item       Item          `json:"item"`
	Root       string        `json:"root"`
	Size       int64         `json:"size"`
	Modified   int64         `json:"modified,string"`
	Video      bool          `json:"video"`
	HasAudio   bool          `json:"hasAudio"`
	AudioCodec string        `json:"audioCodec"`
	FPS        float64       `json:"fps"`
	Moments    []MediaMoment `json:"moments"`
}

func (s *Studio) mediaEditorInfo(ctx context.Context, id string) (MediaEditorInfo, error) {
	s.mu.Lock()
	it, e := s.get(id)
	root := s.config.Media
	s.mu.Unlock()
	if e != nil {
		return MediaEditorInfo{}, e
	}
	if it.Kind != "media" || !imageExt(it.Ext) && !videoExt(it.Ext) {
		return MediaEditorInfo{}, errors.New("Choose an image or video from Media")
	}
	p, e := safe(root, it.Path)
	if e != nil {
		return MediaEditorInfo{}, e
	}
	st, e := os.Stat(p)
	if e != nil {
		return MediaEditorInfo{}, e
	}
	if !st.Mode().IsRegular() {
		return MediaEditorInfo{}, errors.New("Choose a regular media file")
	}
	s.mu.Lock()
	d, ok := s.mediaCache[p]
	s.mu.Unlock()
	if !ok || d.Size != st.Size() || d.Modified != st.ModTime().UnixNano() {
		d = MediaDetails{}
		if it.Size == st.Size() && it.Modified == st.ModTime().UnixMilli() && imageExt(it.Ext) {
			d.Width, d.Height = it.Width, it.Height
		}
	}
	video := videoExt(it.Ext)
	if d.Width == 0 || d.Height == 0 || video && d.Duration <= 0 {
		// Probe only this source; never invalidate valid 0.7.x visual fingerprints.
		probed, er := probeMedia(ctx, s.dir, p)
		if er != nil {
			return MediaEditorInfo{}, er
		}
		s.mu.Lock()
		if latest, ok := s.mediaCache[p]; ok && latest.Size == st.Size() && latest.Modified == st.ModTime().UnixNano() {
			d = latest
		}
		d.Width, d.Height, d.Duration, d.Codec = probed.Width, probed.Height, probed.Duration, probed.Codec
		d.Size, d.Modified = st.Size(), st.ModTime().UnixNano()
		s.mediaCache[p] = d
		s.mu.Unlock()
		if e = s.persistMediaCache(); e != nil {
			return MediaEditorInfo{}, e
		}
	}
	it.Size, it.Modified = st.Size(), st.ModTime().UnixMilli()
	applyMediaDetails(&it, d)
	info := MediaEditorInfo{Item: it, Root: root, Size: st.Size(), Modified: st.ModTime().UnixNano(), Video: video, FPS: 30, Moments: readMoments(it.Meta)}
	if video {
		sub, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		b, er := mediaCommand(sub, s.dir, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-show_entries", "stream=codec_type,codec_name,avg_frame_rate", "-of", "json", p)
		if er != nil {
			return MediaEditorInfo{}, er
		}
		var data struct {
			Streams []struct {
				Type  string `json:"codec_type"`
				Codec string `json:"codec_name"`
				Rate  string `json:"avg_frame_rate"`
			} `json:"streams"`
		}
		if er = json.Unmarshal(b, &data); er != nil {
			return MediaEditorInfo{}, er
		}
		gotVideo := false
		for _, stream := range data.Streams {
			if stream.Type == "audio" && !info.HasAudio {
				info.HasAudio, info.AudioCodec = true, stream.Codec
			}
			if stream.Type == "video" && !gotVideo {
				gotVideo = true
				parts := strings.Split(stream.Rate, "/")
				if len(parts) == 2 {
					a, _ := strconv.ParseFloat(parts[0], 64)
					b, _ := strconv.ParseFloat(parts[1], 64)
					if b > 0 && a/b >= 1 && a/b <= 240 {
						info.FPS = a / b
					}
				}
			}
		}
	}
	after, e := os.Stat(p)
	if e != nil || after.Size() != st.Size() || !after.ModTime().Equal(st.ModTime()) {
		return MediaEditorInfo{}, errors.New("The source changed while opening. Refresh and reopen it")
	}
	s.mu.Lock()
	if s.config.Media == root {
		if i, ok := s.itemIndex[id]; ok {
			s.scan.Items[i].Size = it.Size
			s.scan.Items[i].Modified = it.Modified
			s.displayEdits.Add(1)
			applyMediaDetails(&s.scan.Items[i], d)
		}
	}
	s.mu.Unlock()
	return info, nil
}
func keptMediaRanges(ranges []MediaRange, mode string, duration float64) ([]MediaRange, error) {
	if !finite(duration) || duration <= 0 {
		return nil, errors.New("The video has no readable duration")
	}
	if mode != "keep" && mode != "remove" {
		return nil, errors.New("Choose Keep marked parts or Remove marked parts")
	}
	if len(ranges) > 50 {
		return nil, errors.New("Use up to 50 ranges in one export")
	}
	if len(ranges) == 0 {
		return []MediaRange{{0, duration}}, nil
	}
	r := append([]MediaRange{}, ranges...)
	for i, v := range r {
		if !finite(v.Start) || !finite(v.End) || v.Start < 0 || v.End <= v.Start || v.End > duration+.05 {
			return nil, errors.New("Each range needs an end after its start, inside the video")
		}
		r[i].End = min(v.End, duration)
	}
	sort.Slice(r, func(i, j int) bool { return r[i].Start < r[j].Start })
	merged := []MediaRange{}
	for _, v := range r {
		if len(merged) > 0 && v.Start <= merged[len(merged)-1].End+.00001 {
			merged[len(merged)-1].End = max(v.End, merged[len(merged)-1].End)
		} else {
			merged = append(merged, v)
		}
	}
	if mode == "keep" {
		return merged, nil
	}
	out := []MediaRange{}
	at := 0.0
	for _, v := range merged {
		if v.Start > at+.001 {
			out = append(out, MediaRange{at, v.Start})
		}
		at = max(at, v.End)
	}
	if at < duration-.001 {
		out = append(out, MediaRange{at, duration})
	}
	if len(out) == 0 {
		return nil, errors.New("Those removals leave no video to export")
	}
	return out, nil
}
func mediaRangeDuration(r []MediaRange) float64 {
	n := 0.0
	for _, v := range r {
		n += v.End - v.Start
	}
	return n
}
func validateMediaEdit(q MediaEditRequest, info MediaEditorInfo, proxy bool) ([]MediaRange, error) {
	if q.Root != info.Root || q.Size != info.Size || q.Modified != info.Modified {
		return nil, errors.New("The source or Media library changed. Reopen the editor before exporting")
	}
	if proxy {
		if !info.Video {
			return nil, errors.New("Compatible previews apply to videos")
		}
		if !finite(q.At) || q.At < 0 || q.At >= info.Item.Duration {
			return nil, errors.New("Choose a preview time inside the video")
		}
		return []MediaRange{{q.At, min(q.At+60, info.Item.Duration)}}, nil
	}
	if q.Format != "mp4" && q.Format != "gif" && q.Format != "png" && q.Format != "jpg" {
		return nil, errors.New("Choose MP4, GIF, PNG or JPG")
	}
	if e := validName(q.Name); e != nil {
		return nil, e
	}
	if len([]rune(q.Name)) > 120 {
		return nil, errors.New("Use an export name of up to 120 characters")
	}
	if filepath.IsAbs(q.Folder) || strings.ContainsAny(q.Folder, "\\:") {
		return nil, errors.New("Choose a destination inside this Media library")
	}
	for _, v := range strings.Split(q.Folder, "/") {
		if v == ".." || strings.HasPrefix(strings.ToLower(v), ".wlstudio") {
			return nil, errors.New("Choose an ordinary Media destination folder")
		}
	}
	if q.MaxEdge != 0 && (q.MaxEdge < 64 || q.MaxEdge > 7680) {
		return nil, errors.New("Choose a longest side from 64 to 7,680 pixels, or keep the original")
	}
	if q.Quality != "high" && q.Quality != "standard" && q.Quality != "small" {
		return nil, errors.New("Choose High, Standard or Smaller quality")
	}
	if q.Rotate != 0 && q.Rotate != 90 && q.Rotate != 180 && q.Rotate != 270 {
		return nil, errors.New("Choose a quarter-turn rotation")
	}
	if !finite(q.Brightness) || q.Brightness < -0.5 || q.Brightness > .5 || !finite(q.Contrast) || q.Contrast < .5 || q.Contrast > 1.5 {
		return nil, errors.New("Brightness or contrast is outside the supported range")
	}
	c := q.Crop
	if c.Width != 0 || c.Height != 0 {
		if c.X < 0 || c.Y < 0 || c.Width < 1 || c.Height < 1 || c.X+c.Width > info.Item.Width || c.Y+c.Height > info.Item.Height {
			return nil, errors.New("Crop must stay inside the displayed source image")
		}
	}
	if q.Format == "png" || q.Format == "jpg" {
		if !finite(q.At) || q.At < 0 || info.Video && q.At > info.Item.Duration+.01 {
			return nil, errors.New("Choose a frame inside the video")
		}
		return nil, nil
	}
	if !info.Video {
		return nil, errors.New("Choose PNG or JPG for still images")
	}
	kept, e := keptMediaRanges(q.Ranges, q.Mode, info.Item.Duration)
	if e != nil {
		return nil, e
	}
	if q.Format == "gif" {
		if mediaRangeDuration(kept) > 30.001 {
			return nil, errors.New("Keep GIF exports at 30 seconds or less. Use MP4 for longer clips")
		}
		if q.FPS < 4 || q.FPS > 30 {
			return nil, errors.New("Choose 4 to 30 frames per second for a GIF")
		}
		if q.MaxEdge == 0 || q.MaxEdge > 1280 {
			return nil, errors.New("Choose a GIF longest side of 1,280 pixels or less")
		}
	}
	if q.Cut != "precise" && q.Cut != "fast" {
		return nil, errors.New("Choose Precise or Fast copy cuts")
	}
	if q.Cut == "fast" {
		if q.Format != "mp4" || len(kept) != 1 || q.MaxEdge != 0 || c.Width != 0 || c.Height != 0 || q.Rotate != 0 || q.Flip || q.Brightness != 0 || q.Contrast != 1 {
			return nil, errors.New("Fast copy supports one MP4 range with original dimensions and no image changes. Choose Precise for this edit")
		}
		if info.Item.Codec != "h264" && info.Item.Codec != "hevc" && info.Item.Codec != "av1" && info.Item.Codec != "mpeg4" {
			return nil, errors.New("This video codec needs Precise export to MP4")
		}
		if info.HasAudio && !q.Mute && info.AudioCodec != "aac" && info.AudioCodec != "mp3" && info.AudioCodec != "alac" {
			return nil, errors.New("This audio codec needs Precise export, or choose Mute")
		}
	}
	return kept, nil
}
func (s *Studio) mediaEditorRoutes(mux *http.ServeMux) {
	s.videoPosterRoute(mux)
	mux.HandleFunc("/api/editor-preview", func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("key")
		if len(key) != 32 {
			http.NotFound(w, r)
			return
		}
		if _, e := strconv.ParseUint(key[:16], 16, 64); e != nil {
			http.NotFound(w, r)
			return
		}
		if _, e := strconv.ParseUint(key[16:], 16, 64); e != nil {
			http.NotFound(w, r)
			return
		}
		p, e := safe(s.dir, "editor-previews/"+key+".mp4")
		if e != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, p)
	})
}
func (s *Studio) cleanupEditorStages() {
	for _, lib := range s.config.MediaLibraries {
		base, e := safe(lib.Path, ".wlstudio-editor")
		if e != nil {
			continue
		}
		dirs, _ := os.ReadDir(base)
		for _, entry := range dirs {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "export-") {
				continue
			}
			path := filepath.Join(base, entry.Name())
			marker, _ := os.ReadFile(filepath.Join(path, "WILMA-stage.txt"))
			if string(marker) == "WILMA 0.8 media export staging" {
				_ = os.RemoveAll(path)
			}
		}
	}
}
func (s *Studio) removeEditedItems(p Plan) {
	remove := map[string]bool{}
	for _, st := range p.Steps {
		delete(s.mediaCache, st.Dest)
		rel, _ := filepath.Rel(st.DestRoot, st.Dest)
		remove[itemID("media", filepath.ToSlash(rel))] = true
	}
	items := s.scan.Items[:0]
	for _, it := range s.scan.Items {
		if remove[it.ID] {
			s.scan.Counts["media"]--
			s.scan.Bytes["media"] -= it.Size
		} else {
			items = append(items, it)
		}
	}
	s.scan.Items = items
	s.itemIndex = map[string]int{}
	for i, it := range items {
		s.itemIndex[it.ID] = i
	}
	s.scan.At = nextScanStamp(s.scan.At, time.Now())

}
func (s *Studio) appendEditedItem(it Item) {
	if s.itemIndex == nil {
		s.itemIndex = map[string]int{}
	}
	s.scan.Items = append(s.scan.Items, it)
	s.itemIndex[it.ID] = len(s.scan.Items) - 1
	s.scan.Counts["media"]++
	s.scan.Bytes["media"] += it.Size
	known := map[string]bool{}
	for _, f := range s.scan.Folders["media"] {
		known[f] = true
	}
	for f := it.Folder; ; {
		if !known[f] {
			s.scan.Folders["media"] = append(s.scan.Folders["media"], f)
			known[f] = true
		}
		if f == "" {
			break
		}
		f = filepath.ToSlash(filepath.Dir(f))
		if f == "." {
			f = ""
		}
	}
	s.scan.At = nextScanStamp(s.scan.At, time.Now())
}
func editorTime(n float64) string { return strconv.FormatFloat(n, 'f', 6, 64) }
func editorProgress(base, weight int, done, duration float64) int {
	if duration <= 0 {
		return base
	}
	return min(985, base+int(float64(weight)*min(1, max(0, done/duration))))
}
func editorStatus(stage string, n, total int) string {
	return fmt.Sprintf("%s · part %d of %d", stage, n, total)
}
