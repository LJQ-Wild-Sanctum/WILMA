package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Preserve the 0.7.x files byte-for-byte. The upgrade backup never copies or
// rewrites collection media, previews, fingerprints or optional video tools.
func backupMediaUpgrade(dir string) error {
	marker := filepath.Join(dir, "upgrade-0.8.0.json")
	if _, e := os.Stat(marker); e == nil {
		return nil
	}
	if _, e := os.Stat(filepath.Join(dir, "settings.json")); os.IsNotExist(e) {
		return nil
	}
	base := filepath.Join(dir, "UpgradeBackups")
	if e := os.MkdirAll(base, 0700); e != nil {
		return e
	}
	dst, e := os.MkdirTemp(base, "before-0.8.0-")
	if e != nil {
		return e
	}
	copied := []string{}
	for _, name := range []string{"settings.json", "media-details-cache.json", "image-index-cache.json"} {
		p := filepath.Join(dir, name)
		st, e := os.Lstat(p)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if !st.Mode().IsRegular() {
			return errors.New("The saved profile contains an unsupported metadata file")
		}
		if e = copyFile(p, filepath.Join(dst, name)); e != nil {
			return e
		}
		copied = append(copied, name)
	}
	return atomicJSON(marker, map[string]any{"version": "0.8.0", "at": time.Now().Format(time.RFC3339Nano), "backup": dst, "files": copied})
}
func mediaRootKey(root string) string {
	h := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(root))))
	return hex.EncodeToString(h[:16])
}

type MediaReportStamp struct {
	Size     int64 `json:"size"`
	Modified int64 `json:"modified"`
}
type savedMediaReport struct {
	At      string                      `json:"at"`
	Root    string                      `json:"root"`
	Sources map[string]MediaReportStamp `json:"sources"`
	Result  map[string]any              `json:"result"`
}
type savedMediaPair struct {
	Score      int     `json:"score"`
	Method     string  `json:"method"`
	Reason     string  `json:"reason"`
	A          string  `json:"a"`
	B          string  `json:"b"`
	Matching   int     `json:"matchingFrames"`
	Sampled    int     `json:"sampledFrames"`
	Difference float64 `json:"durationDifference"`
}

func (s *Studio) saveMediaVersionReport(snap snapshot, result map[string]any) error {
	s.mediaReportsMu.Lock()
	defer s.mediaReportsMu.Unlock()
	report := savedMediaReport{At: time.Now().Format(time.RFC3339Nano), Root: snap.media, Sources: map[string]MediaReportStamp{}, Result: result}
	var pairs []savedMediaPair
	b, e := json.Marshal(result["pairs"])
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &pairs); e != nil {
		return e
	}
	needed := map[string]bool{}
	for _, p := range pairs {
		needed[p.A], needed[p.B] = true, true
	}
	for _, it := range snap.items {
		if needed[it.ID] {
			report.Sources[it.ID] = MediaReportStamp{it.Size, it.Modified}
		}
	}
	dir := filepath.Join(s.dir, "media-reports")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	result["savedAt"] = report.At
	return atomicJSON(filepath.Join(dir, mediaRootKey(snap.media)+".json"), report)
}
func (s *Studio) savedMediaVersions() (map[string]any, error) {
	snap := s.snapshot()
	s.mediaReportsMu.Lock()
	defer s.mediaReportsMu.Unlock()
	if snap.media == "" {
		return nil, errors.New("Connect a Media library first")
	}
	b, e := os.ReadFile(filepath.Join(s.dir, "media-reports", mediaRootKey(snap.media)+".json"))
	if os.IsNotExist(e) {
		return nil, errors.New("No report saved yet. Use Rebuild from saved analysis to recover 0.7.x comparisons without decoding videos")
	}
	if e != nil {
		return nil, e
	}
	if len(b) > 32<<20 {
		return nil, errors.New("Saved comparison report is too large")
	}
	var report savedMediaReport
	if e = json.Unmarshal(b, &report); e != nil {
		return nil, e
	}
	if report.Root != snap.media {
		return nil, errors.New("Saved report belongs to another library")
	}
	var pairs []savedMediaPair
	p, _ := json.Marshal(report.Result["pairs"])
	if e = json.Unmarshal(p, &pairs); e != nil {
		return nil, e
	}
	current := map[string]Item{}
	for _, it := range snap.items {
		current[it.ID] = it
	}
	out := []map[string]any{}
	missing := 0
	for _, p := range pairs {
		a, aok := current[p.A]
		b, bok := current[p.B]
		x, y := report.Sources[p.A], report.Sources[p.B]
		if !aok || !bok || a.Size != x.Size || b.Size != y.Size || a.Modified != x.Modified || b.Modified != y.Modified {
			missing++
			continue
		}
		out = append(out, map[string]any{"a": p.A, "b": p.B, "matchingFrames": p.Matching, "sampledFrames": p.Sampled, "durationDifference": p.Difference, "score": p.Score, "method": p.Method, "reason": p.Reason})
	}
	report.Result["pairs"], report.Result["savedAt"], report.Result["omittedChanged"] = out, report.At, missing
	return report.Result, nil
}

// A native rename keeps the bytes and timestamps. Follow the new IDs in a
// saved report, so renaming or undoing does not discard a completed comparison.
func (s *Studio) remapMediaVersionReport(p Plan) error {
	mapping := map[string]string{}
	root := ""
	for _, id := range p.Items {
		if !strings.HasPrefix(id, "media:") {
			continue
		}
		rel := strings.TrimPrefix(id, "media:")
		for _, st := range p.Steps {
			if st.Source == filepath.Join(st.SourceRoot, filepath.FromSlash(rel)) {
				next, e := filepath.Rel(st.DestRoot, st.Dest)
				if e != nil {
					return e
				}
				mapping[id] = itemID("media", filepath.ToSlash(next))
				root = st.SourceRoot
				break
			}
		}
	}
	if len(mapping) == 0 {
		return nil
	}
	s.mediaReportsMu.Lock()
	defer s.mediaReportsMu.Unlock()
	path := filepath.Join(s.dir, "media-reports", mediaRootKey(root)+".json")
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if len(b) > 32<<20 {
		return errors.New("Saved report exceeds the supported size")
	}
	var r savedMediaReport
	if e = json.Unmarshal(b, &r); e != nil {
		return e
	}
	if r.Root != root {
		return nil
	}
	b, e = json.Marshal(r.Result["pairs"])
	if e != nil {
		return e
	}
	pairs := []map[string]any{}
	if e = json.Unmarshal(b, &pairs); e != nil {
		return e
	}
	for _, pair := range pairs {
		for _, key := range []string{"a", "b"} {
			if id, ok := pair[key].(string); ok {
				if next, ok := mapping[id]; ok {
					pair[key] = next
				}
			}
		}
	}
	for old, next := range mapping {
		if stamp, ok := r.Sources[old]; ok {
			r.Sources[next] = stamp
			delete(r.Sources, old)
		}
	}
	r.Result["pairs"] = pairs
	return atomicJSON(path, r)
}
func (s *Studio) cachedMediaVersions(ctx context.Context, snap snapshot, ids []string, progress func(int, int, string) error) (map[string]any, error) {
	return s.cachedMediaVersionsOptions(ctx, snap, ids, MediaAnalysisOptions{}, progress)
}
func (s *Studio) cachedMediaVersionsOptions(ctx context.Context, snap snapshot, ids []string, options MediaAnalysisOptions, progress func(int, int, string) error) (map[string]any, error) {
	matching, e := matchOptions(options)
	if e != nil {
		return nil, e
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	entries := []mediaVersionCandidate{}
	skipped := 0
	s.mu.Lock()
	for _, it := range snap.items {
		if it.Kind != "media" || len(ids) > 0 && !wanted[it.ID] {
			continue
		}
		d, ok := s.mediaCache[filepath.Join(snap.media, filepath.FromSlash(it.Path))]
		if matching.Mode == "metadata" {
			d = MediaDetails{Width: it.Width, Height: it.Height, Duration: it.Duration, Animation: it.Animation, Frames: it.Frames}
			entries = append(entries, mediaVersionCandidate{it, d})
		} else if ok && d.Size == it.Size && d.Modified/1000000 == it.Modified && len(d.Fingerprints) > 0 {
			entries = append(entries, mediaVersionCandidate{it, d})
		} else {
			skipped++
		}
	}
	s.mu.Unlock()
	pairs, truncated, e := findMediaVersionsWithOptions(ctx, entries, matching, func(n int, name string) error {
		phase := "Rebuilding from saved fingerprints"
		if matching.Mode == "metadata" {
			phase = "Checking names and known durations"
		}
		return progress(n, len(entries), phase+" · "+name)
	})
	if e != nil {
		return nil, e
	}
	result := map[string]any{"root": snap.media, "checked": len(entries), "reused": len(entries), "pairs": pairs, "truncated": truncated, "skippedUnanalysed": skipped, "warnings": []string{}, "cachedOnly": true, "matchMode": matching.Mode, "maxPairs": matching.Limit, "allSourcesCompared": true}
	if e = s.saveMediaVersionReport(snap, result); e != nil {
		return nil, e
	}
	return result, nil
}
