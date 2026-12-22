package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Long read-only analyses use immutable index snapshots and never hold the UI lock.
type Job struct {
	LiveMedia bool           `json:"liveMedia,omitempty"`
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Status    string         `json:"status"`
	Done      int            `json:"done"`
	Total     int            `json:"total"`
	Message   string         `json:"message"`
	Result    map[string]any `json:"result,omitempty"`
	Error     string         `json:"error,omitempty"`
	cancel    context.CancelFunc
}
type snapshot struct {
	root, media, at, dir string
	items                []Item
}

func (s *Studio) snapshot() snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return snapshot{s.config.Library, s.config.Media, s.scan.At, s.dir, append([]Item(nil), s.scan.Items...)}
}
func (s *Studio) startJob(kind, module string) (Job, error) { return s.startTask(kind, module, nil) }
func (s *Studio) startTask(kind, module string, ids []string) (Job, error) {
	return s.startTaskOptions(kind, module, ids, MediaAnalysisOptions{})
}
func (s *Studio) startTaskOptions(kind, module string, ids []string, options MediaAnalysisOptions) (Job, error) {
	if kind != "audit" && kind != "duplicates" && kind != "inspect" && kind != "compare" && kind != "package" && kind != "insights" && kind != "mediaanalysis" && kind != "mediaversions" && kind != "mediacachedversions" {
		return Job{}, errors.New("Unknown analysis")
	}
	if module == "" {
		module = "assets"
	}
	if module != "assets" && module != "collections" && module != "scenes" && module != "poses" && module != "media" {
		return Job{}, errors.New("Unknown module")
	}
	s.mu.Lock()
	running := s.scan.Running
	s.mu.Unlock()
	if running {
		return Job{}, errors.New("Finish indexing before starting an analysis")
	}
	snap := s.snapshot()
	if snap.root == "" && (kind == "audit" || module != "media") {
		return Job{}, errors.New("Connect the game library first")
	}
	s.jobMu.Lock()
	if s.jobs == nil {
		s.jobs = map[string]*Job{}
	}
	for _, j := range s.jobs {
		if j.Status == "running" {
			s.jobMu.Unlock()
			return Job{}, errors.New("An analysis is already running. Open its progress or cancel it first")
		}
	}
	if len(s.jobs) > 10 {
		s.jobs = map[string]*Job{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if kind == "inspect" || kind == "compare" || kind == "package" {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), 90*time.Second)
	}
	j := &Job{ID: uid(), Kind: kind, Status: "running", Message: "Preparing analysis", cancel: cancel}
	j.LiveMedia = (kind == "mediaanalysis" || kind == "mediaversions") && !options.CachedOnly && options.MatchMode != "metadata"
	s.jobs[j.ID] = j
	initial := *j
	s.jobMu.Unlock()
	go func() {
		progress := func(done, total int, msg string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			s.jobMu.Lock()
			j.Done = done
			j.Total = total
			j.Message = msg
			s.jobMu.Unlock()
			return nil
		}
		var result map[string]any
		var e error
		defer cancel()
		switch kind {
		case "mediacachedversions":
			result, e = s.cachedMediaVersionsOptions(ctx, snap, ids, options, progress)
		case "mediaanalysis", "mediaversions":
			if kind == "mediaversions" && (options.CachedOnly || options.MatchMode == "metadata") {
				result, e = s.cachedMediaVersionsOptions(ctx, snap, ids, options, progress)
			} else {
				result, e = s.runMediaAnalysisWithOptions(ctx, snap, ids, kind == "mediaversions", options, progress)
			}
		case "insights":
			result, e = runInsights(ctx, snap, progress)
		case "audit":
			result, e = runAudit(ctx, snap, progress)
		case "duplicates":
			result, e = runDuplicates(ctx, snap, module, progress)
		case "inspect":
			if len(ids) != 1 {
				e = errors.New("Choose one file")
			} else {
				progress(0, 1, "Reading save contents and looking up indexed assets")
				result, e = s.inspectContext(ctx, ids[0])
				progress(1, 1, "Inspection complete")
			}
		case "compare":
			progress(0, 2, "Reading and comparing saved fields")
			result, e = s.compareContext(ctx, ids)
			progress(2, 2, "Comparison complete")
		case "package":
			if len(ids) != 1 {
				e = errors.New("Choose one import archive")
			} else {
				progress(0, 1, "Reading package directory only")
				result, e = s.packageContext(ctx, ids[0])
				progress(1, 1, "Package directory ready")
			}
		}
		if e == nil {
			e = ctx.Err()
		}
		if e == nil && kind == "audit" {
			s.mu.Lock()
			if s.config.Library == snap.root && s.scan.At == snap.at {
				s.auditCache = result
				s.auditRoot = snap.root
				s.auditAt = snap.at
			}
			s.mu.Unlock()
		}
		s.jobMu.Lock()
		defer s.jobMu.Unlock()
		if e != nil {
			j.Status = "failed"
			j.Error = e.Error()
			if errors.Is(e, context.Canceled) {
				j.Status = "cancelled"
			}
		} else {
			j.Status = "complete"
			j.Result = result
			j.Done = j.Total
			j.Message = "Analysis complete"
		}
		cancel()
	}()
	return initial, nil
}
func (s *Studio) getJob(id string, cancel bool) (Job, error) {
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	j, ok := s.jobs[id]
	if !ok {
		return Job{}, errors.New("Analysis is no longer available")
	}
	if cancel && j.Status == "running" {
		j.cancel()
		if j.Kind == "movepreview" {
			j.Status, j.Error = "cancelled", "Preview cancelled. No files were moved."
		}
	}
	out := *j
	if out.Result != nil {
		out.Result = map[string]any{}
		for k, v := range j.Result {
			if k != "consumers" {
				out.Result[k] = v
			}
		}
	}
	return out, nil
}
func readSave(root, rel string) (any, error) {
	p, e := safe(root, rel)
	if e != nil {
		return nil, e
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if st.Size() > 128<<20 {
		return nil, errors.New("JSON exceeds the 128 MB inspection limit")
	}
	b, e := io.ReadAll(io.LimitReader(f, (128<<20)+1))
	if e != nil {
		return nil, e
	}
	if len(b) > 128<<20 {
		return nil, errors.New("JSON exceeds inspection limit")
	}
	return decodeSave(b)
}
func runAudit(ctx context.Context, snap snapshot, progress func(int, int, string) error) (map[string]any, error) {
	issues := []AuditIssue{}
	consumers := map[string][]string{}
	checked := 0
	total := 0
	for _, it := range snap.items {
		if it.Kind == "collections" || it.Kind == "scenes" || it.Kind == "poses" {
			total++
		}
	}
	// Use the already scanned, case-insensitive asset index rather than statting
	// every dependency. Results explicitly describe the latest scan's scope.
	found := map[string]bool{}
	for _, it := range snap.items {
		if it.Kind == "assets" {
			found[strings.ToLower(it.Path)] = true
		}
	}
	for _, it := range snap.items {
		if it.Kind != "collections" && it.Kind != "scenes" && it.Kind != "poses" {
			continue
		}
		if e := progress(checked, total, it.Path); e != nil {
			return nil, e
		}
		checked++
		issue := AuditIssue{ID: it.ID, Path: it.Path, Missing: []string{}}
		d, e := readSaveContext(ctx, snap.root, it.Path)
		if e != nil {
			issue.Error = e.Error()
			issues = append(issues, issue)
			continue
		}
		refs := references(d)
		issue.References = len(refs)
		for _, r := range refs {
			if strings.Contains(r, ":") || strings.HasPrefix(r, "/") {
				continue
			}
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			rel := "CustomAssets/" + r
			key := strings.ToLower(rel)
			consumers[key] = append(consumers[key], it.ID)
			if !found[key] {
				issue.Missing = append(issue.Missing, r)
			}
		}
		if len(issue.Missing) > 0 {
			issues = append(issues, issue)
		}
	}
	unreferenced := []string{}
	count := 0
	for _, it := range snap.items {
		if it.Kind == "assets" && len(consumers[strings.ToLower(it.Path)]) == 0 {
			count++
			unreferenced = append(unreferenced, it.Path)
		}
	}
	report := map[string]any{"checked": checked, "issues": issues, "consumers": consumers, "unreferencedCount": count, "unreferencedPaths": unreferenced, "scope": "Relative direct JSON references against the latest asset index in Prop Collections, Showroom, NewWildLifeMap and flat CustomPoses. Absolute original-source paths, legacy saves, OBJ/MTL links and other secondary references are excluded. No indexed reference does not prove an asset is unused."}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	p := filepath.Join(snap.dir, "dependency-report-"+time.Now().Format("20060102-150405")+"-"+uid()[:6]+".json")
	if e := atomicJSON(p, report); e != nil {
		return nil, e
	}
	report["reportPath"] = p
	// Full paths stay in the saved report; bound the UI response for large libraries.
	if len(unreferenced) > 1000 {
		report["unreferencedPaths"] = unreferenced[:1000]
	}
	return report, nil
}
func (s *Studio) usedBy(id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, e := s.get(id)
	if e != nil {
		return nil, e
	}
	if it.Kind != "assets" {
		return nil, errors.New("Select a custom asset")
	}
	if s.auditCache == nil || s.auditRoot != s.config.Library || s.auditAt != s.scan.At {
		return nil, errors.New("Run Check dependencies first, after the latest library refresh")
	}
	consumers := s.auditCache["consumers"].(map[string][]string)[strings.ToLower(it.Path)]
	items := []Item{}
	lookup := map[string]bool{}
	for _, id := range consumers {
		lookup[id] = true
	}
	for _, x := range s.scan.Items {
		if lookup[x.ID] {
			items = append(items, x)
		}
	}
	return map[string]any{"item": it, "consumers": items, "scope": s.auditCache["scope"]}, nil
}
func hashContext(ctx context.Context, p string) (string, error) {
	return hashContextProgress(ctx, p, nil)
}

var hashBuffers = sync.Pool{New: func() any { return make([]byte, 1<<20) }}

func hashContextProgress(ctx context.Context, p string, progress func(int64) error) (string, error) {
	if e := ctx.Err(); e != nil {
		return "", e
	}
	f, e := os.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return "", e
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Choose a regular file")
	}
	h := sha256.New()
	buf := hashBuffers.Get().([]byte)
	defer hashBuffers.Put(buf)
	var done int64
	for {
		if e = ctx.Err(); e != nil {
			return "", e
		}
		n, re := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				if e = progress(done); e != nil {
					return "", e
				}
			}
		}
		if re == io.EOF {
			break
		}
		if re != nil {
			return "", re
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func runDuplicates(ctx context.Context, snap snapshot, kind string, progress func(int, int, string) error) (map[string]any, error) {
	sizes := map[int64][]Item{}
	for _, it := range snap.items {
		if it.Kind == kind {
			sizes[it.Size] = append(sizes[it.Size], it)
		}
	}
	total := 0
	for _, g := range sizes {
		if len(g) > 1 {
			total += len(g)
		}
	}
	out := []Dup{}
	done := 0
	var savings int64
	warnings := []string{}
	for _, g := range sizes {
		if len(g) < 2 {
			continue
		}
		hashes := map[string][]string{}
		for _, it := range g {
			if e := progress(done, total, it.Path); e != nil {
				return nil, e
			}
			done++
			root := snap.root
			if kind == "media" {
				root = snap.media
			}
			p, e := safe(root, it.Path)
			if e == nil {
				var h string
				h, e = hashContext(ctx, p)
				if e == nil {
					hashes[h] = append(hashes[h], it.Path)
				}
			}
			if e != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				warnings = append(warnings, it.Path+": "+e.Error())
			}
		}
		for h, paths := range hashes {
			if len(paths) > 1 {
				sv := int64(len(paths)-1) * g[0].Size
				savings += sv
				sort.Strings(paths)
				out = append(out, Dup{h, g[0].Size, paths, sv})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Savings > out[j].Savings })
	report := map[string]any{"groups": out, "potentialBytes": savings, "warnings": warnings, "module": kind, "note": "SHA-256 byte comparison only. Repeated bytes are a storage estimate. Exact asset paths and save previews may still be required; nothing is removed or relinked."}
	p := filepath.Join(snap.dir, "duplicates-"+kind+"-"+uid()[:8]+".json")
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := atomicJSON(p, report); e != nil {
		return nil, e
	}
	report["reportPath"] = p
	return report, nil
}

type Difference struct {
	Path   string   `json:"path"`
	Status string   `json:"status"`
	Before any      `json:"before"`
	After  any      `json:"after"`
	Delta  *float64 `json:"delta,omitempty"`
}

func flattenJSON(v any, path string, out map[string]any) error {
	if len(out) > 250000 {
		return errors.New("Save has too many fields to compare")
	}
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 0 {
			out[path] = x
		}
		for k, a := range x {
			key := strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
			if e := flattenJSON(a, path+"/"+key, out); e != nil {
				return e
			}
		}
	case []any:
		if len(x) == 0 {
			out[path] = x
		}
		for i, a := range x {
			if e := flattenJSON(a, fmt.Sprintf("%s/%d", path, i), out); e != nil {
				return e
			}
		}
	default:
		out[path] = v
	}
	return nil
}
func (s *Studio) compare(ids []string) (map[string]any, error) {
	return s.compareContext(context.Background(), ids)
}
func (s *Studio) compareContext(ctx context.Context, ids []string) (map[string]any, error) {
	if len(ids) != 2 || ids[0] == ids[1] {
		return nil, errors.New("Select two different saves or poses")
	}
	s.mu.Lock()
	a, e := s.get(ids[0])
	b, be := s.get(ids[1])
	root := s.config.Library
	s.mu.Unlock()
	if e != nil {
		return nil, e
	}
	if be != nil {
		return nil, be
	}
	if a.Kind != b.Kind || (a.Kind != "scenes" && a.Kind != "poses" && a.Kind != "collections") {
		return nil, errors.New("Compare two JSON saves from the same module")
	}
	left, e := readSaveContext(ctx, root, a.Path)
	if e != nil {
		return nil, e
	}
	right, e := readSaveContext(ctx, root, b.Path)
	if e != nil {
		return nil, e
	}
	av, bv := map[string]any{}, map[string]any{}
	if e = flattenJSON(left, "", av); e != nil {
		return nil, e
	}
	if e = flattenJSON(right, "", bv); e != nil {
		return nil, e
	}
	keys := map[string]bool{}
	for k := range av {
		keys[k] = true
	}
	for k := range bv {
		keys[k] = true
	}
	ordered := []string{}
	for k := range keys {
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)
	differences := []Difference{}
	total, numeric := 0, 0
	for _, k := range ordered {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		before, beforeOK := av[k]
		after, afterOK := bv[k]
		ab, _ := json.Marshal(before)
		bb, _ := json.Marshal(after)
		if beforeOK && afterOK && bytes.Equal(ab, bb) {
			continue
		}
		total++
		d := Difference{Path: k, Status: "changed", Before: before, After: after}
		if !beforeOK {
			d.Status = "added"
		}
		if !afterOK {
			d.Status = "removed"
		}
		if n, ok := before.(json.Number); ok {
			if m, ok := after.(json.Number); ok {
				nr, ne := new(big.Rat).SetString(string(n))
				mr, me := new(big.Rat).SetString(string(m))
				var delta float64
				if ne && me {
					delta, _ = new(big.Rat).Sub(mr, nr).Float64()
				}
				if ne && me && !math.IsInf(delta, 0) && !math.IsNaN(delta) {
					d.Delta = &delta
					numeric++
				}
			}
		}
		if len(differences) < 1000 {
			differences = append(differences, d)
		}
	}
	report := map[string]any{"before": a, "after": b, "differences": differences, "total": total, "numeric": numeric, "truncated": total > len(differences), "note": "Original JSON is unchanged. Paths are JSON Pointer paths; array entries compare by position. Numeric deltas are after minus before, not a 3D pose rendering."}
	p := filepath.Join(s.dir, "compare-"+uid()[:8]+".json")
	if e = atomicJSON(p, report); e != nil {
		return nil, e
	}
	report["reportPath"] = p
	return report, nil
}
func (s *Studio) sequence(ids []string, project, chapter string, start int) error {
	if len(ids) == 0 || len(ids) > 500 || start < 1 || start > 1000000 || strings.TrimSpace(project) == "" {
		return errors.New("Choose a project and 1 to 500 media items; numbering must start at 1 or above")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running {
		return errors.New("Finish indexing first")
	}
	old := map[string]Meta{}
	for k, v := range s.config.Metadata {
		old[k] = v
	}
	seen := map[string]bool{}
	for _, id := range ids {
		it, e := s.get(id)
		if e != nil {
			return e
		}
		if it.Kind != "media" || seen[id] {
			return errors.New("Choose unique items from Artwork & video only")
		}
		seen[id] = true
	}
	project = strings.TrimSpace(project)
	chapter = strings.TrimSpace(chapter)
	for _, it := range s.scan.Items {
		if it.Kind == "media" && !seen[it.ID] {
			m := s.config.Metadata[s.metaKey("media", it.ID)]
			if m.Project == project && m.Chapter == chapter && m.Order >= start && m.Order < start+len(ids) {
				return fmt.Errorf("Page/episode %d already belongs to an unselected item in this chapter. Select the whole chapter or choose another first number", m.Order)
			}
		}
	}
	for i, id := range ids {
		key := s.metaKey("media", id)
		m := s.config.Metadata[key]
		m.Project = strings.TrimSpace(project)
		m.Chapter = strings.TrimSpace(chapter)
		m.Order = start + i
		s.config.Metadata[key] = m
	}
	if e := s.save(); e != nil {
		s.config.Metadata = old
		return e
	}
	for i := range s.scan.Items {
		it := &s.scan.Items[i]
		it.Meta = s.config.Metadata[s.metaKey(it.Kind, it.ID)]
	}
	return nil
}

type contextReaderAt struct {
	ctx context.Context
	r   io.ReaderAt
}

func (r contextReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.ReadAt(p, off)
}
func (s *Studio) inspectPackage(id string) (map[string]any, error) {
	return s.packageContext(context.Background(), id)
}
func (s *Studio) packageContext(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	it, e := s.get(id)
	root := s.root(it.Kind)
	s.mu.Unlock()
	if e != nil {
		return nil, e
	}
	if it.Kind != "assets" || (it.Ext != ".zip" && it.Ext != ".wlsave") {
		return nil, errors.New("Select a .wlsave or .zip import archive")
	}
	p, e := safe(root, it.Path)
	if e != nil {
		return nil, e
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}
	z, e := zip.NewReader(contextReaderAt{ctx, f}, info.Size())
	if e != nil {
		return nil, errors.New("This file is not a readable ZIP archive: " + e.Error())
	}
	if len(z.File) > 100000 {
		return nil, errors.New("This archive has more than 100,000 files")
	}
	entries := []map[string]any{}
	var compressed, expanded uint64
	unsafeCount := 0
	for _, f := range z.File {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		compressed += f.CompressedSize64
		expanded += f.UncompressedSize64
		rel := strings.ReplaceAll(f.Name, "\\", "/")
		bad := strings.HasPrefix(rel, "/") || strings.Contains(rel, ":") || f.Mode()&os.ModeSymlink != 0
		for _, part := range strings.Split(rel, "/") {
			if part == ".." {
				bad = true
			}
		}
		if bad {
			unsafeCount++
		}
		if len(entries) < 1000 {
			entries = append(entries, map[string]any{"name": f.Name, "compressed": f.CompressedSize64, "size": f.UncompressedSize64, "unsafe": bad})
		}
	}
	return map[string]any{"item": it, "entries": entries, "count": len(z.File), "compressed": compressed, "expanded": expanded, "unsafeCount": unsafeCount, "note": "Directory inspection only. The package is not extracted, executed, rewritten, or checked for CRC corruption."}, nil
}
func (s *Studio) saveContactSheet(name, data string) (string, error) {
	if e := validName(name); e != nil {
		return "", e
	}
	if len(data) > 32<<20 {
		return "", errors.New("Contact sheet exceeds 32 MB")
	}
	b, e := base64.StdEncoding.DecodeString(data)
	if e != nil {
		return "", e
	}
	cfg, e := png.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16000 || cfg.Height > 16000 || int64(cfg.Width)*int64(cfg.Height) > 25000000 {
		return "", errors.New("Invalid or oversized PNG contact sheet")
	}
	if _, e = png.Decode(bytes.NewReader(b)); e != nil {
		return "", e
	}
	dir := filepath.Join(s.dir, "exports")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	p := filepath.Join(dir, name+"-"+uid()[:6]+".png")
	f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		os.Remove(p)
	}
	return p, e
}
