package main

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

type MediaAnalysisOptions struct {
	MatchMode  string `json:"matchMode"`
	MaxPairs   int    `json:"maxPairs"`
	Workers    int    `json:"workers"`
	CachedOnly bool   `json:"cachedOnly"`
	Mode       string `json:"mode"`
	Retry      bool   `json:"retry"`
}
type mediaAnalysisEntry struct {
	item      Item
	path      string
	details   MediaDetails
	info      os.FileInfo
	available bool
}
type mediaAnalysisResult struct {
	entry    *mediaAnalysisEntry
	changed  bool
	warnings []string
}

func (s *Studio) runMediaAnalysis(ctx context.Context, snap snapshot, ids []string, deep bool, progress func(int, int, string) error) (map[string]any, error) {
	return s.runMediaAnalysisWithOptions(ctx, snap, ids, deep, MediaAnalysisOptions{}, progress)
}
func (s *Studio) runMediaAnalysisWithOptions(ctx context.Context, snap snapshot, ids []string, deep bool, options MediaAnalysisOptions, progress func(int, int, string) error) (result map[string]any, err error) {
	matching, e := matchOptions(options)
	if e != nil {
		return nil, e
	}
	workers := options.Workers
	if workers == 0 {
		workers = 2
	}
	if workers < 1 || workers > 4 {
		return nil, errors.New("Choose one to four media workers")
	}
	if snap.media == "" {
		return nil, errors.New("Connect a Media library first")
	}
	if !mediaToolsAvailable(s.dir) {
		return nil, errors.New("Enable video tools from Media first")
	}
	if options.Mode != "" && options.Mode != "details" && options.Mode != "previews" {
		return nil, errors.New("Choose Details only or Details and previews")
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	entries := []*mediaAnalysisEntry{}
	for _, it := range snap.items {
		if it.Kind == "media" && (videoExt(it.Ext) || imageExt(it.Ext)) && (len(ids) == 0 || wanted[it.ID]) {
			entries = append(entries, &mediaAnalysisEntry{item: it})
		}
	}
	// Stages give the entire collection useful dimensions before extracting any
	// covers. There is no collection-size ceiling or whole-library deadline.
	stages := []string{"details"}
	if deep {
		stages = append(stages, "samples")
	} else if options.Mode != "details" {
		stages = append(stages, "previews")
	}
	warnings := []string{}
	warningCount := 0
	addWarning := func(v string) {
		warningCount++
		if len(warnings) < 200 {
			warnings = append(warnings, v)
		}
	}
	reused := 0
	dirty := false
	changes := 0
	lastSave := time.Now()
	flush := func() error {
		if !dirty {
			return nil
		}
		if e := s.persistMediaCache(); e != nil {
			return e
		}
		dirty = false
		changes = 0
		lastSave = time.Now()
		return nil
	}
	defer func() {
		if e := flush(); err == nil && e != nil {
			err = e
		}
	}()
	for _, entry := range entries {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		p, e := safe(snap.media, entry.item.Path)
		if e != nil {
			addWarning(entry.item.Path + ": " + e.Error())
			continue
		}
		st, e := os.Stat(p)
		if e != nil {
			addWarning(entry.item.Path + ": unavailable")
			continue
		}
		entry.path, entry.info, entry.available = p, st, true
		s.mu.Lock()
		d := s.mediaCache[p]
		s.mu.Unlock()
		if d.Size == st.Size() && d.Modified == st.ModTime().UnixNano() {
			entry.details = d
		}
		d = entry.details
		ready := d.Width > 0 && d.Height > 0
		if deep {
			ready = ready && (d.SamplesRead || len(d.Fingerprints) > 0) && (!options.Retry || d.SampleError == "")
		} else if options.Mode != "details" && videoExt(entry.item.Ext) {
			ready = ready && (d.Poster != "" || d.PreviewRead) && (!options.Retry || d.PreviewError == "")
		}
		if ready {
			reused++
		}
	}
	done, total := 0, len(entries)*len(stages)
	if deep {
		total += len(entries)
	}
	if e := progress(0, total, "Reading dimensions and duration first; completed work is saved"); e != nil {
		return nil, e
	}
	for _, stage := range stages {
		phase := map[string]string{"details": "Dimensions & duration", "previews": "Missing previews", "samples": "Visual samples"}[stage]
		if e := progress(done, total, phase); e != nil {
			return nil, e
		}
		stageCtx, cancel := context.WithCancel(ctx)
		jobs := make(chan *mediaAnalysisEntry)
		results := make(chan mediaAnalysisResult, workers)
		var wg sync.WaitGroup
		for n := 0; n < workers; n++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for entry := range jobs {
					if stageCtx.Err() != nil {
						return
					}
					results <- s.readMediaStage(stageCtx, entry, stage, options.Retry)
				}
			}()
		}
		go func() {
			defer close(jobs)
			for _, entry := range entries {
				select {
				case jobs <- entry:
				case <-stageCtx.Done():
					return
				}
			}
		}()
		go func() { wg.Wait(); close(results) }()
		var stageError error
		for r := range results {
			for _, w := range r.warnings {
				addWarning(w)
			}
			if r.changed && r.entry.available {
				entry := r.entry
				s.mu.Lock()
				s.mediaCache[entry.path] = entry.details
				if s.config.Media == snap.media {
					if i, ok := s.itemIndex[entry.item.ID]; ok && s.scan.Items[i].Size == entry.item.Size {
						s.displayEdits.Add(1)
						applyMediaDetails(&s.scan.Items[i], entry.details)
					}
				}
				s.mu.Unlock()
				dirty = true
				changes++
			}
			done++
			if stageError == nil {
				stageError = progress(done, total, phase+" · "+r.entry.item.Name)
			}
			if stageError == nil && dirty && (changes >= 500 || time.Since(lastSave) > 5*time.Second) {
				stageError = flush()
			}
			if stageError != nil {
				cancel()
			}
		}
		cancel()
		if stageError != nil {
			return nil, stageError
		}
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if e := flush(); e != nil {
			return nil, e
		}
	}
	result = map[string]any{"checked": len(entries), "reused": reused, "warnings": warnings, "warningCount": warningCount, "root": snap.media, "mode": options.Mode}
	if deep {
		candidates := []mediaVersionCandidate{}
		for _, entry := range entries {
			if entry.available && entry.details.Width > 0 {
				candidates = append(candidates, mediaVersionCandidate{entry.item, entry.details})
			}
		}
		pairs, truncated, e := findMediaVersionsWithOptions(ctx, candidates, matching, func(n int, name string) error { return progress(done+n, total, "Comparing visual samples · "+name) })
		if e != nil {
			return nil, e
		}
		result["pairs"], result["truncated"] = pairs, truncated
		result["matchMode"], result["maxPairs"], result["allSourcesCompared"] = matching.Mode, matching.Limit, true
		if e = s.saveMediaVersionReport(snap, result); e != nil {
			return nil, e
		}
		result["note"] = "Possible visual versions, not verified identical files. Crops, trims, overlays and different audio need manual review. No files were removed."
	}
	return result, nil
}

func (s *Studio) readMediaStage(ctx context.Context, entry *mediaAnalysisEntry, stage string, retry bool) mediaAnalysisResult {
	r := mediaAnalysisResult{entry: entry}
	if !entry.available {
		return r
	}
	before := entry.details
	d := before
	it := entry.item
	warn := func(v string) { r.warnings = append(r.warnings, it.Path+": "+v) }
	var readError error
	switch stage {
	case "details":
		if d.Width > 0 && d.Height > 0 {
			return r
		}
		if d.Error != "" && !retry {
			warn(d.Error + " (saved warning; tick Retry unreadable files to try again)")
			return r
		}
		if imageExt(it.Ext) && it.Width > 0 {
			d.Width, d.Height = it.Width, it.Height
			d.Animation, d.Frames, d.Duration = it.Animation, it.Frames, it.Duration
			d.Error = ""
		} else {
			d, readError = probeMedia(ctx, s.dir, entry.path)
			if readError != nil {
				d.Error = readError.Error()
				warn(d.Error)
			}
		}
	case "previews":
		if !videoExt(it.Ext) || d.Width == 0 {
			return r
		}
		if d.Poster != "" {
			if st, e := os.Stat(filepath.Join(s.dir, "media-previews", d.Poster)); e == nil && st.Mode().IsRegular() {
				return r
			}
		}
		if d.Poster != "" {
			d.Poster = ""
			d.PreviewRead = false
		}
		if d.PreviewRead && !retry {
			if d.PreviewError != "" {
				warn(d.PreviewError)
			}
			return r
		}
		var b []byte
		b, readError = sampleMedia(ctx, s.dir, entry.path, d.Duration*.25)
		if readError == nil {
			d.Poster, readError = s.storeMediaPoster(b)
		}
		if readError != nil {
			d.PreviewError = readError.Error()
			warn(d.PreviewError)
		} else {
			d.PreviewError = ""
		}
		d.PreviewRead = true
	case "samples":
		if d.Width == 0 {
			return r
		}
		if (d.SamplesRead || len(d.Fingerprints) > 0) && (!retry || d.SampleError == "") {
			return r
		}
		fractions := []float64{0}
		if videoExt(it.Ext) {
			fractions = []float64{.08, .24, .40, .56, .72, .88}
		}
		d.Fingerprints = nil
		d.SampleError = ""
		if videoExt(it.Ext) && d.Duration > 0 {
			var poster []byte
			d.Fingerprints, poster, readError = sampleVideoFingerprints(ctx, s.dir, entry.path, d)
			if len(poster) > 0 && d.Poster == "" {
				d.Poster, _ = s.storeMediaPoster(poster)
			}
			if ctx.Err() != nil {
				return r
			}
			d.SamplesRead = true
			if readError != nil {
				d.SampleError = readError.Error()
				warn(d.SampleError)
			}
			break
		}
		if !videoExt(it.Ext) {
			if fingerprint, ok := nativeImageFingerprint(entry.path); ok {
				d.Fingerprints = []string{fingerprint}
				d.SamplesRead = true
				break
			}
		}
		for _, f := range fractions {
			if ctx.Err() != nil {
				return r
			}
			b, e := sampleMedia(ctx, s.dir, entry.path, d.Duration*f)
			if e != nil {
				readError = e
				d.Fingerprints = append(d.Fingerprints, "")
				continue
			}
			im, e := png.Decode(bytes.NewReader(b))
			if e != nil {
				readError = e
				d.Fingerprints = append(d.Fingerprints, "")
				continue
			}
			d.Fingerprints = append(d.Fingerprints, fingerprintImage(im))
			if videoExt(it.Ext) && d.Poster == "" {
				d.Poster, _ = s.storeMediaPoster(b)
			}
		}
		d.SamplesRead = true
		if readError != nil {
			d.SampleError = readError.Error()
			warn(d.SampleError)
		}
	}
	if ctx.Err() != nil {
		return r
	}
	after, e := os.Stat(entry.path)
	if e != nil || after.Size() != entry.info.Size() || !after.ModTime().Equal(entry.info.ModTime()) {
		entry.available = false
		warn("changed while reading; refresh and analyse again")
		return r
	}
	d.Size, d.Modified = after.Size(), after.ModTime().UnixNano()
	entry.details = d
	r.changed = true
	return r
}

type mediaVersionCandidate struct {
	item    Item
	details MediaDetails
}
type mediaFingerprint struct {
	hash  uint64
	rgb   [3]int
	valid bool
}

func parseMediaFingerprint(s string) mediaFingerprint {
	if len(s) != 23 {
		return mediaFingerprint{}
	}
	h, e := strconv.ParseUint(s[:16], 16, 64)
	if e != nil {
		return mediaFingerprint{}
	}
	f := mediaFingerprint{hash: h, valid: true}
	for i := 0; i < 3; i++ {
		v, e := strconv.ParseInt(s[17+2*i:19+2*i], 16, 64)
		if e != nil {
			return mediaFingerprint{}
		}
		f.rgb[i] = int(v)
	}
	return f
}
func parsedFingerprintsMatch(a, b mediaFingerprint) bool {
	if !a.valid || !b.valid || bits.OnesCount64(a.hash^b.hash) > 7 {
		return false
	}
	for n := 0; n < 3; n++ {
		if math.Abs(float64(a.rgb[n]-b.rgb[n])) > 40 {
			return false
		}
	}
	return true
}

// Legacy callers and strict regression tests retain the original acceptance rules.
func findMediaVersions(ctx context.Context, entries []mediaVersionCandidate, progress func(int, string) error) ([]map[string]any, bool, error) {
	return findMediaVersionsWithOptions(ctx, entries, mediaMatchOptions{Mode: "strict", Limit: 5000}, progress)
}
