package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func editorFilters(q MediaEditRequest, video bool) string {
	filters := []string{}
	if video {
		filters = append(filters, "scale=w='max(1,round(iw*sar))':h=ih,setsar=1")
	}
	if q.Crop.Width > 0 {
		filters = append(filters, fmt.Sprintf("crop=%d:%d:%d:%d", q.Crop.Width, q.Crop.Height, q.Crop.X, q.Crop.Y))
	}
	switch q.Rotate {
	case 90:
		filters = append(filters, "transpose=1")
	case 180:
		filters = append(filters, "hflip", "vflip")
	case 270:
		filters = append(filters, "transpose=2")
	}
	if q.Flip {
		filters = append(filters, "hflip")
	}
	if q.Brightness != 0 || q.Contrast != 1 {
		filters = append(filters, "eq=brightness="+editorTime(q.Brightness)+":contrast="+editorTime(q.Contrast))
	}
	if q.MaxEdge > 0 {
		filters = append(filters, fmt.Sprintf("scale=w='min(iw,%d)':h='min(ih,%d)':force_original_aspect_ratio=decrease", q.MaxEdge, q.MaxEdge))
	}
	if video && q.Format == "mp4" {
		filters = append(filters, "scale=w='max(2,trunc(iw/2)*2)':h='max(2,trunc(ih/2)*2)',setsar=1")
	}
	return strings.Join(filters, ",")
}
func (s *Studio) editorCommand(ctx context.Context, args []string, base, weight int, duration float64, message string, progress func(int, int, string) error) error {
	tool, e := mediaTool(s.dir, "ffmpeg")
	if e != nil {
		return e
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	common := []string{"-v", "error", "-nostdin", "-y", "-max_alloc", "268435456", "-filter_threads", "1", "-filter_complex_threads", "1", "-progress", "pipe:1", "-nostats"}
	cmd := exec.CommandContext(child, tool, append(common, args...)...)
	quietMediaCommand(cmd)
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	errout := &boundedMediaBuffer{limit: 16 << 10}
	cmd.Stderr = errout
	if e = progress(base, 1000, message); e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	scanner := bufio.NewScanner(out)
	var stopped error
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "out_time_us=") {
			us, _ := strconv.ParseFloat(strings.TrimPrefix(line, "out_time_us="), 64)
			if us >= 0 {
				if stopped = progress(editorProgress(base, weight, us/1e6, duration), 1000, message); stopped != nil {
					cancel()
					break
				}
			}
		}
	}
	scanError := scanner.Err()
	e = cmd.Wait()
	if stopped != nil {
		return stopped
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if scanError != nil {
		return scanError
	}
	if e != nil {
		message := strings.TrimSpace(errout.String())
		if message == "" {
			message = e.Error()
		}
		return fmt.Errorf("Export could not finish: %s", message)
	}
	return nil
}
func editorInput(source string, start, duration float64) []string {
	args := []string{"-threads", "2", "-protocol_whitelist", "file,pipe"}
	if start > 0 {
		args = append(args, "-ss", editorTime(start))
	}
	args = append(args, "-i", source)
	if duration > 0 {
		args = append(args, "-t", editorTime(duration))
	}
	return args
}
func (s *Studio) renderEditorMP4(ctx context.Context, source, out string, q MediaEditRequest, info MediaEditorInfo, ranges []MediaRange, stage string, progress func(int, int, string) error) error {
	total := mediaRangeDuration(ranges)
	partPaths := []string{}
	elapsed := 0.0
	for i, r := range ranges {
		target := out
		if len(ranges) > 1 {
			target = filepath.Join(filepath.Dir(out), fmt.Sprintf("part%03d.mp4", i))
		}
		partPaths = append(partPaths, target)
		args := editorInput(source, r.Start, r.End-r.Start)
		args = append(args, "-map", "0:v:0")
		if !q.Mute && info.HasAudio {
			args = append(args, "-map", "0:a:0")
		}
		if q.Cut == "fast" {
			args = append(args, "-c", "copy", "-avoid_negative_ts", "make_zero")
		} else {
			crf := map[string]string{"high": "18", "standard": "21", "small": "27"}[q.Quality]
			if crf == "" {
				crf = "21"
			}
			args = append(args, "-vf", editorFilters(q, true), "-r", editorTime(info.FPS), "-c:v", "libx264", "-preset", "veryfast", "-crf", crf, "-pix_fmt", "yuv420p", "-threads", "2")
			if !q.Mute && info.HasAudio {
				args = append(args, "-c:a", "aac", "-b:a", "192k", "-ac", "2", "-ar", "48000")
			}
		}
		if q.Mute || !info.HasAudio {
			args = append(args, "-an")
		}
		args = append(args, "-map_metadata", "-1", "-map_chapters", "-1", "-metadata:s:v:0", "rotate=0", "-movflags", "+faststart", target)
		base := int(850 * elapsed / total)
		weight := int(850 * (r.End - r.Start) / total)
		if e := s.editorCommand(ctx, args, base, weight, r.End-r.Start, editorStatus(stage, i+1, len(ranges)), progress); e != nil {
			return e
		}
		elapsed += r.End - r.Start
	}
	if len(ranges) > 1 {
		// The list uses only generated basenames inside this private stage, never
		// untrusted original paths or command text.
		lines := []string{}
		for _, p := range partPaths {
			lines = append(lines, "file '"+filepath.Base(p)+"'")
		}
		list := filepath.Join(filepath.Dir(out), "parts.txt")
		if e := os.WriteFile(list, []byte(strings.Join(lines, "\n")), 0600); e != nil {
			return e
		}
		args := []string{"-protocol_whitelist", "file,pipe", "-f", "concat", "-safe", "1", "-i", list, "-c", "copy", "-map_metadata", "-1", "-movflags", "+faststart", out}
		if e := s.editorCommand(ctx, args, 850, 80, total, "Joining kept sections", progress); e != nil {
			return e
		}
	}
	return nil
}
func (s *Studio) renderMediaEdit(ctx context.Context, source, out, stage string, q MediaEditRequest, info MediaEditorInfo, ranges []MediaRange, progress func(int, int, string) error) error {
	if q.Format == "mp4" {
		return s.renderEditorMP4(ctx, source, out, q, info, ranges, "Exporting video", progress)
	}
	if q.Format == "gif" {
		intermediate := filepath.Join(stage, "selected.mp4")
		copy := q
		copy.Format = "mp4"
		copy.Mute = true
		copy.Cut = "precise"
		if copy.MaxEdge == 0 {
			copy.MaxEdge = 640
		}
		if e := s.renderEditorMP4(ctx, source, intermediate, copy, info, ranges, "Preparing GIF selection", progress); e != nil {
			return e
		}
		// Two palette passes avoid buffering the whole selected sequence in
		// memory, which a split/palettegen graph would otherwise require.
		palette := filepath.Join(stage, "palette.png")
		args := []string{"-threads", "2", "-protocol_whitelist", "file,pipe", "-i", intermediate, "-vf", fmt.Sprintf("fps=%d,palettegen=max_colors=256", q.FPS), "-frames:v", "1", "-update", "1", palette}
		if e := s.editorCommand(ctx, args, 850, 25, mediaRangeDuration(ranges), "Preparing GIF colours", progress); e != nil {
			return e
		}
		vf := fmt.Sprintf("[0:v]fps=%d[v];[v][1:v]paletteuse=dither=sierra2_4a", q.FPS)
		args = []string{"-threads", "2", "-protocol_whitelist", "file,pipe", "-i", intermediate, "-i", palette, "-filter_complex", vf, "-an", "-loop", "0", out}
		return s.editorCommand(ctx, args, 875, 75, mediaRangeDuration(ranges), "Encoding looping GIF", progress)
	}
	at := q.At
	if info.Video {
		at = min(at, max(0, info.Item.Duration-1/info.FPS))
	}
	args := editorInput(source, at, 0)
	args = append(args, "-map", "0:v:0", "-frames:v", "1")
	vf := editorFilters(q, info.Video)
	if vf != "" {
		args = append(args, "-vf", vf)
	}
	if q.Format == "jpg" {
		quality := map[string]string{"high": "2", "standard": "3", "small": "6"}[q.Quality]
		args = append(args, "-q:v", quality)
	}
	args = append(args, "-map_metadata", "-1", "-threads", "2", "-update", "1", out)
	return s.editorCommand(ctx, args, 0, 900, 1, "Saving full-resolution image", progress)
}
func (s *Studio) startMediaExport(q MediaEditRequest, proxy bool) (Job, error) {
	kind := "mediaexport"
	if proxy {
		kind = "mediapreview"
	}
	return s.backgroundTask(kind, "Preparing this media file", 24*time.Hour, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		s.mu.Lock()
		if s.installBusy || s.scan.Running {
			s.mu.Unlock()
			return nil, errors.New("Finish the current folder scan or file operation first")
		}
		s.installBusy = true
		s.mu.Unlock()
		defer func() { s.mu.Lock(); s.installBusy = false; s.mu.Unlock() }()
		info, e := s.mediaEditorInfo(ctx, q.ID)
		if e != nil {
			return nil, e
		}
		ranges, e := validateMediaEdit(q, info, proxy)
		if e != nil {
			return nil, e
		}
		source, e := safe(info.Root, info.Item.Path)
		if e != nil {
			return nil, e
		}
		if proxy {
			return s.makeEditorPreview(ctx, source, q, info, ranges, progress)
		}
		base, e := safe(info.Root, ".wlstudio-editor")
		if e != nil {
			return nil, e
		}
		if e = os.MkdirAll(base, 0700); e != nil {
			return nil, e
		}
		stage, e := os.MkdirTemp(base, "export-")
		if e != nil {
			return nil, e
		}
		defer os.RemoveAll(stage)
		if e = os.WriteFile(filepath.Join(stage, "WILMA-stage.txt"), []byte("WILMA 0.8 media export staging"), 0600); e != nil {
			return nil, e
		}
		out := filepath.Join(stage, "output."+q.Format)
		if e = s.renderMediaEdit(ctx, source, out, stage, q, info, ranges, progress); e != nil {
			return nil, e
		}
		return s.publishMediaEdit(ctx, out, source, q, info, ranges, progress)
	})
}
func (s *Studio) makeEditorPreview(ctx context.Context, source string, q MediaEditRequest, info MediaEditorInfo, ranges []MediaRange, progress func(int, int, string) error) (map[string]any, error) {
	key := mediaRootKey(fmt.Sprintf("%s|%d|%d|%.6f", source, info.Size, info.Modified, q.At))
	dir := filepath.Join(s.dir, "editor-previews")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	target := filepath.Join(dir, key+".mp4")
	if st, e := os.Stat(target); e == nil && st.Mode().IsRegular() && st.Size() > 0 {
		return map[string]any{"committed": true, "key": key, "start": ranges[0].Start, "end": ranges[0].End}, nil
	}
	stage, e := os.MkdirTemp(dir, "preview-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(stage)
	out := filepath.Join(stage, "output.mp4")
	preview := MediaEditRequest{Format: "mp4", Cut: "precise", Quality: "small", MaxEdge: 1280, Contrast: 1}
	previewInfo := info
	previewInfo.FPS = min(30, info.FPS)
	if e = s.renderEditorMP4(ctx, source, out, preview, previewInfo, ranges, "Making a compatible 60-second preview", progress); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = renameDirectoryNoReplace(out, target); e != nil {
		return nil, e
	}
	return map[string]any{"committed": true, "key": key, "start": ranges[0].Start, "end": ranges[0].End}, nil
}
func (s *Studio) publishMediaEdit(ctx context.Context, out, source string, q MediaEditRequest, info MediaEditorInfo, ranges []MediaRange, progress func(int, int, string) error) (map[string]any, error) {
	if e := progress(950, 1000, "Verifying exported copy"); e != nil {
		return nil, e
	}
	hash, e := hashContextProgress(ctx, out, func(int64) error { return ctx.Err() })
	if e != nil {
		return nil, e
	}
	details, e := probeMedia(ctx, s.dir, out)
	if e != nil {
		return nil, e
	}
	if videoExt("." + q.Format) {
		if b, er := sampleMedia(ctx, s.dir, out, min(.25, details.Duration/2)); er == nil {
			details.Poster, _ = s.storeMediaPoster(b)
		}
	}
	st, e := os.Stat(source)
	if e != nil || st.Size() != info.Size || st.ModTime().UnixNano() != info.Modified {
		return nil, errors.New("The original changed during export. No finished copy was added")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	s.mu.Lock()
	cacheDirty := false
	defer func() {
		s.mu.Unlock()
		if cacheDirty {
			_ = s.persistMediaCache()
		}
	}()
	if s.config.Media != info.Root {
		return nil, errors.New("The active library changed during export")
	}
	destFolder, e := safe(info.Root, q.Folder)
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(destFolder, 0700); e != nil {
		return nil, e
	}
	var rel, dest, key string
	for n := 1; n <= 10000; n++ {
		name := q.Name
		if n > 1 {
			name += fmt.Sprintf(" (%d)", n)
		}
		rel = filepath.ToSlash(filepath.Join(q.Folder, name+"."+q.Format))
		dest, e = safe(info.Root, rel)
		if e != nil {
			return nil, e
		}
		key = strings.ToLower(info.Root) + "|" + itemID("media", rel)
		if !existsFold(dest) && s.config.Metadata[key] == (Meta{}) {
			break
		}
		if n == 10000 {
			return nil, errors.New("Choose another export name")
		}
	}
	meta := info.Item.Meta
	meta.Thumbnail = ""
	meta.Moments = ""
	meta.Order = 0
	meta.Favorite = false
	origin := map[string]any{"root": info.Root, "source": info.Item.Path, "sourceSize": info.Size, "sourceModified": info.Modified, "ranges": ranges, "frameAt": q.At, "format": q.Format, "cut": q.Cut, "at": time.Now().Format(time.RFC3339Nano)}
	encoded, _ := json.Marshal(origin)
	meta.Origin = string(encoded)
	fi, e := os.Stat(out)
	if e != nil {
		return nil, e
	}
	plan := Plan{ID: uid(), Action: "duplicate", MediaEdit: true, Status: "applying", At: time.Now().Format(time.RFC3339Nano), Items: []string{itemID("media", rel)}, Steps: []Step{{Source: source, Dest: dest, SourceRoot: info.Root, DestRoot: info.Root, Hash: hash, Size: fi.Size()}}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{key: meta}}
	if e = s.journal(plan); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		plan.Status = "rolled back"
		_ = s.journal(plan)
		return nil, e
	}
	if e = renameDirectoryNoReplace(out, dest); e != nil {
		plan.Status = "rolled back"
		_ = s.journal(plan)
		return nil, e
	}
	fail := func(cause error) (map[string]any, error) {
		delete(s.config.Metadata, key)
		if er := rollbackFiles(plan); er != nil {
			plan.Status = "recovery required"
			plan.Error = er.Error()
		} else {
			plan.Status = "rolled back"
			_ = s.save()
		}
		_ = s.journal(plan)
		return nil, cause
	}
	s.config.Metadata[key] = meta
	if e = s.save(); e != nil {
		return fail(e)
	}
	plan.Status = "complete"
	if e = s.journal(plan); e != nil {
		return fail(e)
	}
	fi, e = os.Stat(dest)
	if e != nil {
		return nil, e
	}
	details.Size, details.Modified = fi.Size(), fi.ModTime().UnixNano()
	s.mediaCache[dest] = details
	it := Item{ID: itemID("media", rel), Kind: "media", Path: rel, Name: strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel)), Folder: filepath.ToSlash(filepath.Dir(rel)), Ext: "." + q.Format, Size: fi.Size(), Modified: fi.ModTime().UnixMilli(), Preview: "", Meta: meta}
	if it.Folder == "." {
		it.Folder = ""
	}
	if imageExt(it.Ext) {
		it.Preview = rel
	}
	applyMediaDetails(&it, details)
	s.appendEditedItem(it)
	cacheDirty = true
	return map[string]any{"committed": true, "id": it.ID, "path": dest, "relative": rel, "bytes": it.Size, "undo": plan.ID, "note": "Exported a new copy. Original unchanged. Undo is in Backups & recovery."}, nil
}
