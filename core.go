package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf16"
)

type Meta struct {
	VersionGroup    string `json:"versionGroup,omitempty"`
	VersionName     string `json:"versionName,omitempty"`
	VersionSeparate bool   `json:"versionSeparate,omitempty"`
	Moments         string `json:"moments,omitempty"`
	Origin          string `json:"origin,omitempty"`
	Creator         string `json:"creator,omitempty"`
	Category        string `json:"category,omitempty"`
	Subcategory     string `json:"subcategory,omitempty"`
	Theme           string `json:"theme,omitempty"`
	Status          string `json:"status,omitempty"`
	Tags            string `json:"tags"`
	Notes           string `json:"notes"`
	Project         string `json:"project"`
	Chapter         string `json:"chapter"`
	Checkpoint      string `json:"checkpoint"`
	Order           int    `json:"order"`
	Favorite        bool   `json:"favorite"`
	Thumbnail       string `json:"thumbnail,omitempty"`
}
type Config struct {
	Renamers       []RenameProfile     `json:"renamers,omitempty"`
	LabelCatalog   map[string][]string `json:"labelCatalog,omitempty"`
	MediaLibraries []MediaLibrary      `json:"mediaLibraries,omitempty"`
	Organizers     []OrganizerProfile  `json:"organizers,omitempty"`
	Sounds         *SoundSettings      `json:"sounds,omitempty"`
	Library        string              `json:"library"`
	Media          string              `json:"media"`
	Metadata       map[string]Meta     `json:"metadata"`
	Covers         map[string]string   `json:"covers,omitempty"`
	Shortcuts      Shortcuts           `json:"shortcuts"`
}
type Item struct {
	Animation        string  `json:"animation,omitempty"`
	Frames           int     `json:"frames,omitempty"`
	VisualReady      bool    `json:"visualReady,omitempty"`
	Duration         float64 `json:"duration,omitempty"`
	GeneratedPreview string  `json:"generatedPreview,omitempty"`
	Orientation      string  `json:"orientation,omitempty"`
	Resolution       string  `json:"resolution,omitempty"`
	Codec            string  `json:"codec,omitempty"`
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	Path             string  `json:"path"`
	Name             string  `json:"name"`
	Folder           string  `json:"folder"`
	Size             int64   `json:"size"`
	Modified         int64   `json:"modified"`
	Preview          string  `json:"preview"`
	Ext              string  `json:"ext"`
	Width            int     `json:"width"`
	Height           int     `json:"height"`
	Thumbnail        string  `json:"thumbnail,omitempty"`
	Meta             Meta    `json:"meta"`
}
type ScanDelta struct {
	Added     int  `json:"added"`
	Updated   int  `json:"updated"`
	Removed   int  `json:"removed"`
	MediaOnly bool `json:"mediaOnly"`
}
type Scan struct {
	Delta        *ScanDelta          `json:"delta,omitempty"`
	Phase        string              `json:"phase"`
	ElapsedMS    int64               `json:"elapsedMs"`
	CachedImages int                 `json:"cachedImages"`
	ReadImages   int                 `json:"readImages"`
	Items        []Item              `json:"items"`
	Bytes        map[string]int64    `json:"bytes"`
	Counts       map[string]int      `json:"counts"`
	Folders      map[string][]string `json:"folders"`
	Warnings     []string            `json:"warnings"`
	Running      bool                `json:"running"`
	Cancelled    bool                `json:"cancelled"`
	Progress     int                 `json:"progress"`
	At           string              `json:"at"`
}
type Step struct {
	DeleteCheck    bool   `json:"deleteCheck,omitempty"`
	QuickHash      bool   `json:"quickHash,omitempty"`
	ImportStage    string `json:"importStage,omitempty"`
	ImportPrepared bool   `json:"importPrepared,omitempty"`
	Modified       int64  `json:"modified,omitempty"`
	Source         string `json:"source"`
	Dest           string `json:"dest"`
	Hash           string `json:"hash"`
	Size           int64  `json:"size"`
	SourceRoot     string `json:"sourceRoot"`
	DestRoot       string `json:"destRoot"`
}
type Plan struct {
	ZIPSurvivors     []string           `json:"zipSurvivors,omitempty"`
	ZIPKept          []Step             `json:"zipKept,omitempty"`
	Keepers          map[string]string  `json:"keepers,omitempty"`
	Versioned        bool               `json:"versioned,omitempty"`
	PurgeInterrupted bool               `json:"purgeInterrupted,omitempty"`
	RestoredDeletion *RestoredDeletion  `json:"restoredDeletion,omitempty"`
	Deletion         *FileDeletion      `json:"deletion,omitempty"`
	Renamed          bool               `json:"renamed,omitempty"`
	MediaImport      *MediaImportChange `json:"mediaImport,omitempty"`
	MediaEdit        bool               `json:"mediaEdit,omitempty"`
	Organized        bool               `json:"organized,omitempty"`
	ID               string             `json:"id"`
	Action           string             `json:"action"`
	Steps            []Step             `json:"steps"`
	Items            []string           `json:"items"`
	Status           string             `json:"status"`
	At               string             `json:"at"`
	Error            string             `json:"error,omitempty"`
	MetaBefore       map[string]Meta    `json:"metaBefore"`
	MetaAfter        map[string]Meta    `json:"metaAfter"`
	Permanent        bool               `json:"permanent,omitempty"`
	Skipped          int                `json:"skipped,omitempty"`
	Conflicts        []MoveConflict     `json:"conflicts,omitempty"`
	FolderMove       *FolderChange      `json:"folderMove,omitempty"`
	CoversBefore     map[string]string  `json:"coversBefore,omitempty"`
	CoversAfter      map[string]string  `json:"coversAfter,omitempty"`
	Install          *InstallChange     `json:"install,omitempty"`
}
type Studio struct {
	displayAt         string
	displayOrigin     string
	displayEdits      atomic.Uint64
	updates           updateGuard
	sanctum           *Sanctum
	uiSettings        UISettings
	startupRecovery   []StartupRecovery
	profileFaults     []StartupRecovery
	mediaReportsMu    sync.Mutex
	inboxMu           sync.Mutex
	inboxBook         InboxBook
	inboxFiles        map[string]IncomingFile
	mediaImports      map[string]MediaImportPreview
	mediaCacheWriteMu sync.Mutex
	mu                sync.Mutex
	mediaCache        map[string]MediaDetails
	imageCache        map[string]ImageDimensions
	dir               string
	config            Config
	scan              Scan
	scanRun           *scanRun
	scanLibrary       string
	scanMedia         string
	plans             map[string]Plan
	jobMu             sync.Mutex
	jobs              map[string]*Job
	auditCache        map[string]any
	auditRoot         string
	auditAt           string
	itemIndex         map[string]int
	purgePlans        map[string]PurgePreview
	installs          map[string]*InstallSession
	uploads           map[string]InstallUpload
	installBusy       bool
	packageMu         sync.Mutex
	packageOp         sync.Mutex
	packageBook       PackageBook
}

func uid() string { b := make([]byte, 16); rand.Read(b); return hex.EncodeToString(b) }

// The desktop launch defers interrupted deletions until a window is available.
// Tests and internal callers may still request synchronous legacy recovery.
func newStudio(dir string, deferDeletionRecovery ...bool) (*Studio, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := backupMediaUpgrade(dir); err != nil {
		return nil, fmt.Errorf("Could not back up existing WILMA metadata: %w", err)
	}
	s := &Studio{dir: dir, config: Config{Metadata: map[string]Meta{}}, plans: map[string]Plan{}, scan: Scan{Items: []Item{}, Counts: map[string]int{}, Bytes: map[string]int64{}, Folders: map[string][]string{}, Warnings: []string{}}}
	s.loadUISettings()
	b, e := os.ReadFile(filepath.Join(dir, "settings.json"))
	if e == nil {
		if e = json.Unmarshal(b, &s.config); e != nil {
			s.config = Config{Metadata: map[string]Meta{}, Covers: map[string]string{}}
			s.profileProblem("settings.json", e)
			return s, nil
		}
	} else if !os.IsNotExist(e) {
		s.profileProblem("settings.json", e)
		return s, nil
	}
	if s.config.Metadata == nil {
		s.config.Metadata = map[string]Meta{}
	}
	s.migrateLabelCatalog()
	if s.config.Covers == nil {
		s.config.Covers = map[string]string{}
	}
	if e = s.loadPackageBook(); e != nil {
		s.profileProblem("package catalogue", e)
		return s, nil
	}
	if e = s.loadInbox(); e != nil {
		s.profileProblem("inbox.json", e)
		return s, nil
	}
	if e = s.recoverInterrupted(deferDeletionRecovery...); e != nil {
		return nil, e
	}
	s.refreshStartupRecovery()
	s.loadImageCache()
	s.loadMediaCache()
	if len(s.startupRecovery) == 0 {
		s.migrateMediaLibraries()
		s.cleanupEditorStages()
		s.expirePreviews()
	}
	return s, nil
}
func atomicJSON(path string, v any) error {
	return atomicRecord(path, v, true)
}
func atomicRecord(path string, v any, pretty bool) error {
	var b []byte
	var e error
	if pretty {
		b, e = json.MarshalIndent(v, "", "  ")
	} else {
		b, e = json.Marshal(v)
	}
	if e != nil {
		return e
	}
	if _, er := os.Lstat(path + ".tmp"); !os.IsNotExist(er) {
		return fmt.Errorf("Previous temporary record exists. Preserve it for inspection · %s.tmp", path)
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".wilma-journal-*.tmp")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp, path)
}
func (s *Studio) save() error {
	s.displayEdits.Add(1)
	return atomicJSON(filepath.Join(s.dir, "settings.json"), s.config)
}
func fileHash(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), e
}
func safe(root, rel string) (string, error) {
	if root == "" {
		return "", errors.New("Connect a folder first")
	}
	if strings.Contains(rel, "\x00") || filepath.IsAbs(rel) || strings.Contains(rel, ":") {
		return "", errors.New("Invalid path")
	}
	rel = strings.ReplaceAll(rel, "\\", "/")
	for _, segment := range strings.Split(rel, "/") {
		if segment == ".." {
			return "", errors.New("Parent path segments are not permitted")
		}
	}
	p := filepath.Join(root, filepath.FromSlash(rel))
	r, e := filepath.Rel(root, p)
	if e != nil || r == ".." || strings.HasPrefix(r, ".."+string(os.PathSeparator)) {
		return "", errors.New("Path outside connected folder")
	}
	base, e := filepath.EvalSymlinks(root)
	if e != nil {
		return "", e
	}
	cur := p
	for {
		q, er := filepath.EvalSymlinks(cur)
		if er == nil {
			rr, er := filepath.Rel(base, q)
			if er != nil || rr == ".." || strings.HasPrefix(rr, ".."+string(os.PathSeparator)) {
				return "", errors.New("Links outside library are blocked")
			}
			break
		}
		if !os.IsNotExist(er) {
			return "", er
		}
		parent := filepath.Dir(cur)
		if cur == parent {
			return "", er
		}
		cur = parent
	}
	return p, nil
}
func (s *Studio) root(kind string) string {
	if kind == "media" {
		return s.config.Media
	}
	return s.config.Library
}
func itemID(kind, path string) string { return kind + ":" + path }
func (s *Studio) get(id string) (Item, error) {
	if i, ok := s.itemIndex[id]; ok && i < len(s.scan.Items) && s.scan.Items[i].ID == id {
		return s.scan.Items[i], nil
	}
	for _, it := range s.scan.Items {
		if it.ID == id {
			return it, nil
		}
	}
	return Item{}, errors.New("Item no longer indexed. Refresh the library")
}
func validName(name string) error {
	if name == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, "<>:\"/\\|?*\x00\r\n") || strings.ContainsFunc(name, unicode.IsControl) || strings.HasSuffix(name, ".") || name == ".." {
		return errors.New("Use a valid Windows filename without an extension")
	}
	u := strings.ToUpper(strings.Split(name, ".")[0])
	for _, n := range []string{"CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9"} {
		if u == n {
			return errors.New("Reserved Windows filename")
		}
	}
	return nil
}
func allowed(kind, rel string) bool {
	p := strings.Split(filepath.ToSlash(rel), "/")
	switch kind {
	case "collections":
		return len(p) >= 2 && p[0] == "Collections"
	case "scenes":
		return len(p) >= 3 && p[0] == "MySaves" && supportedSceneWorld(p[1])
	case "poses":
		return len(p) == 2 && p[0] == "CustomPoses"
	case "media":
		return len(p) >= 1
	}
	return false
}
func imageExt(ext string) bool {
	return ext == ".png" || ext == ".apng" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif" || ext == ".webp" || ext == ".bmp"
}
func videoExt(ext string) bool {
	return ext == ".mp4" || ext == ".webm" || ext == ".mov" || ext == ".m4v" || ext == ".mkv" || ext == ".avi"
}
func pair(root, rel string) string {
	dir := filepath.Dir(rel)
	stem := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	ents, e := os.ReadDir(filepath.Join(root, dir))
	if e != nil {
		return ""
	}
	for _, ent := range ents {
		if !ent.IsDir() && strings.EqualFold(strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name())), stem) && strings.EqualFold(filepath.Ext(ent.Name()), ".png") {
			return filepath.ToSlash(filepath.Join(dir, ent.Name()))
		}
	}
	return ""
}
func (s *Studio) startScan() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.installBusy {
		return errors.New("Finish the installation first")
	}
	if s.scan.Running {
		return errors.New("A scan is already running")
	}
	s.beginScanLocked(s.config, false)
	return nil
}

// Reviews use the scan timestamp as a generation. Two scans can finish
// in the same Windows clock tick, or the system clock can move back.
func nextScanStamp(last string, now time.Time) string {
	if prev, err := time.Parse(time.RFC3339Nano, last); err == nil && !now.After(prev) {
		now = prev.Add(time.Nanosecond)
	}
	return now.Format(time.RFC3339Nano)
}
func (s *Studio) doScan(cfg Config) { s.doScanMode(cfg, false) }
func (s *Studio) doScanMode(cfg Config, mediaOnly bool) {
	s.mu.Lock()
	run := s.newScanLocked()
	s.mu.Unlock()
	s.scanFiles(cfg, mediaOnly, run)
}
func (s *Studio) scanFiles(cfg Config, mediaOnly bool, run *scanRun) {
	defer run.cancel()
	started := time.Now()
	s.mu.Lock()
	if s.scanRun != run || run.ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	previousImages := s.imageCache
	// Allocate once on a refresh or warm launch. The hint is purely a
	// capacity bound and cannot prevent discovery of new files.
	hint := min(max(len(s.scan.Items), len(previousImages)*2), 200000)
	if s.scanLibrary != cfg.Library || s.scan.At == "" || s.scan.Cancelled {
		mediaOnly = false
	}
	s.mu.Unlock()
	nextImages := make(map[string]ImageDimensions, len(previousImages))
	if mediaOnly {
		for k, v := range previousImages {
			// Drop prior media roots from the display cache.
			if cfg.Library == "" || !strings.HasPrefix(k, filepath.Join(cfg.Library, "CustomAssets")+string(os.PathSeparator)) {
				continue
			}
			nextImages[k] = v
		}
	}
	out := Scan{Items: make([]Item, 0, hint), Counts: map[string]int{}, Bytes: map[string]int64{}, Folders: map[string][]string{}, Warnings: []string{}, At: time.Now().Format(time.RFC3339Nano)}
	roots := []struct{ kind, root, sub string }{{"collections", cfg.Library, "Collections"}, {"scenes", cfg.Library, "MySaves/Showroom"}, {"scenes", cfg.Library, "MySaves/NewWildLifeMap"}, {"scenes", cfg.Library, "MySaves/OldWildLifeMap"}, {"scenes", cfg.Library, "MySaves/FisherVillage"}, {"poses", cfg.Library, "CustomPoses"}, {"assets", cfg.Library, "CustomAssets"}, {"media", cfg.Media, ""}}
	if mediaOnly {
		s.mu.Lock()
		for _, it := range s.scan.Items {
			if it.Kind != "media" {
				out.Items = append(out.Items, it)
			}
		}
		for k, v := range s.scan.Counts {
			if k != "media" {
				out.Counts[k] = v
			}
		}
		for k, v := range s.scan.Bytes {
			if k != "media" {
				out.Bytes[k] = v
			}
		}
		for k, v := range s.scan.Folders {
			if k != "media" {
				out.Folders[k] = append([]string{}, v...)
			}
		}
		s.mu.Unlock()
	}
	n := 0
	previewCache := map[string]map[string]string{}
	for _, r := range roots {
		if run.ctx.Err() != nil {
			return
		}
		if mediaOnly && r.kind != "media" {
			continue
		}
		if r.root == "" {
			continue
		}
		s.mu.Lock()
		if s.scanRun != run || run.ctx.Err() != nil {
			s.mu.Unlock()
			return
		}
		s.scan.Phase = "Checking " + r.sub
		if r.kind == "media" {
			s.scan.Phase = "Checking Media"
		}
		s.mu.Unlock()
		base := filepath.Join(r.root, filepath.FromSlash(r.sub))
		if _, e := os.Stat(base); os.IsNotExist(e) {
			continue
		}
		e := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
			if err := run.ctx.Err(); err != nil {
				return err
			}
			if err != nil {
				if len(out.Warnings) < 100 {
					out.Warnings = append(out.Warnings, err.Error())
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if len(out.Warnings) < 100 {
					out.Warnings = append(out.Warnings, "Skipped link: "+p)
				}
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(r.root, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				// WalkDir does not follow links. Validate each directory, then its ordinary files
				// inherit that checked parent; mutation and file-serving paths still use safe().
				if _, er := safe(r.root, rel); er != nil {
					if len(out.Warnings) < 100 {
						out.Warnings = append(out.Warnings, er.Error())
					}
					return filepath.SkipDir
				}
				if strings.HasPrefix(d.Name(), ".wlstudio") {
					return filepath.SkipDir
				}
				if r.kind == "poses" && p != base {
					return filepath.SkipDir
				}
				if rel == "." {
					rel = ""
				}
				out.Folders[r.kind] = append(out.Folders[r.kind], rel)
				return nil
			}
			if strings.HasPrefix(d.Name(), ".wlstudio-") || strings.Contains(d.Name(), ".wlstudio-restore-") {
				return nil
			}
			info, er := d.Info()
			if er != nil || !info.Mode().IsRegular() {
				if len(out.Warnings) < 100 {
					out.Warnings = append(out.Warnings, "Could not verify a regular file: "+p)
				}
				return nil
			}
			out.Bytes[r.kind] += info.Size()
			ext := strings.ToLower(filepath.Ext(p))
			if r.kind == "assets" {
			} else if r.kind == "media" {
				if !imageExt(ext) && !videoExt(ext) {
					return nil
				}
			} else if ext != ".json" || strings.HasSuffix(strings.ToLower(d.Name()), ".hairfix.json") {
				return nil
			}
			it := Item{ID: itemID(r.kind, rel), Kind: r.kind, Path: rel, Name: strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())), Folder: filepath.ToSlash(filepath.Dir(rel)), Size: info.Size(), Modified: info.ModTime().UnixMilli(), Ext: ext}
			if it.Folder == "." {
				it.Folder = ""
			}
			if r.kind != "assets" && r.kind != "media" {
				dir := filepath.Dir(rel)
				cacheKey := r.root + "|" + dir
				entries, ok := previewCache[cacheKey]
				if !ok {
					entries = map[string]string{}
					files, _ := os.ReadDir(filepath.Join(r.root, dir))
					for _, f := range files {
						if f.Type()&os.ModeSymlink == 0 && !f.IsDir() && strings.EqualFold(filepath.Ext(f.Name()), ".png") {
							stem := strings.ToLower(strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())))
							entries[stem] = filepath.ToSlash(filepath.Join(dir, f.Name()))
						}
					}
					previewCache[cacheKey] = entries
				}
				it.Preview = entries[strings.ToLower(strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel)))]

			} else if imageExt(ext) {
				it.Preview = rel
			}
			if imageExt(ext) {
				key := filepath.Clean(p)
				dim, cached := previousImages[key]
				if cached && dim.Size == info.Size() && dim.Modified == info.ModTime().UnixNano() && (r.kind != "media" || !mayAnimate(ext) || dim.Animation != "") {
					out.CachedImages++
				} else {
					dim = readImageDimensions(p, info)
					out.ReadImages++
				}
				nextImages[key] = dim
				it.Width, it.Height = dim.Width, dim.Height
				it.Animation, it.Frames, it.Duration = dim.Animation, dim.Frames, dim.Duration
			}
			if it.Kind == "media" {
				s.decorateMediaItem(&it, p, info)
			}
			out.Items = append(out.Items, it)
			out.Counts[r.kind]++
			n++
			if n%100 == 0 {
				s.mu.Lock()
				if s.scanRun == run && run.ctx.Err() == nil {
					s.scan.Progress = n
					s.scan.ElapsedMS = time.Since(started).Milliseconds()
					s.scan.CachedImages = out.CachedImages
					s.scan.ReadImages = out.ReadImages
				}
				s.mu.Unlock()
			}
			return nil
		})
		if e != nil {
			out.Warnings = append(out.Warnings, e.Error())
		}
	}
	if run.ctx.Err() != nil {
		return
	}
	// Each run writes to its own staging file. A cancelled run must never replace
	// the saved cache or publish an incomplete/stale index after a newer scan.
	cacheStage := filepath.Join(s.dir, ".image-index-scan-"+uid()+".json")
	defer os.Remove(cacheStage)
	defer os.Remove(cacheStage + ".tmp")
	var cacheErr error
	writeCache := len(previousImages) != len(nextImages) || out.ReadImages != 0
	if !writeCache {
		for k, v := range nextImages {
			if prev, ok := previousImages[k]; !ok || prev != v {
				writeCache = true
				break
			}
		}
	}
	if writeCache {
		cacheErr = atomicRecord(cacheStage, nextImages, false)
	}
	if cacheErr != nil {
		if len(out.Warnings) < 100 {
			out.Warnings = append(out.Warnings, "Image cache could not be saved; the next scan will read image headers again")
		}
	}
	out.Progress = n
	out.ElapsedMS = time.Since(started).Milliseconds()
	out.Phase = "Library ready"
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].Modified > out.Items[j].Modified })
	s.mu.Lock()
	if s.scanRun != run || run.ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	if writeCache && cacheErr == nil {
		if err := os.Rename(cacheStage, filepath.Join(s.dir, "image-index-cache.json")); err != nil && len(out.Warnings) < 100 {
			out.Warnings = append(out.Warnings, "Image cache could not be saved; the next scan will read image headers again")
		}
	}
	for i := range out.Items {
		if out.Items[i].Kind == "media" {
			if d, ok := s.mediaCache[filepath.Join(cfg.Media, filepath.FromSlash(out.Items[i].Path))]; ok && d.Size == out.Items[i].Size && d.Modified/1000000 == out.Items[i].Modified {
				applyMediaDetails(&out.Items[i], d)
			}
		}
		out.Items[i].Meta = s.config.Metadata[s.metaKey(out.Items[i].Kind, out.Items[i].ID)]
		out.Items[i].Thumbnail = out.Items[i].Meta.Thumbnail
	}
	s.imageCache = nextImages
	// The transaction generation always advances. Reuse an existing WebView
	// index only when ALL display fields, folder lists and roots still match.
	out.At = nextScanStamp(s.scan.At, time.Now())
	s.reconcileDisplay(&out, cfg, mediaOnly)
	s.scan = out
	s.scanLibrary, s.scanMedia = cfg.Library, cfg.Media
	s.scanRun = nil
	if s.displayOrigin == out.At || s.itemIndex == nil {
		s.itemIndex = make(map[string]int, len(out.Items))
		for i := range out.Items {
			s.itemIndex[out.Items[i].ID] = i
		}
	}
	s.mu.Unlock()
}
func (s *Studio) reconcileDisplay(out *Scan, cfg Config, mediaOnly bool) {
	prev := s.scan
	oldOrigin := s.displayOrigin
	if s.displayAt != prev.At || oldOrigin == "" {
		oldOrigin = prev.At
	}
	s.displayAt = out.At
	s.displayOrigin = out.At
	if prev.At == "" || s.scanLibrary != cfg.Library || s.scanMedia != cfg.Media || prev.Cancelled || len(out.Warnings) > 0 || len(prev.Warnings) > 0 {
		return
	}
	delta := &ScanDelta{MediaOnly: mediaOnly}
	for i := range out.Items {
		it := &out.Items[i]
		j, ok := s.itemIndex[it.ID]
		if !ok || j >= len(prev.Items) || prev.Items[j].ID != it.ID {
			delta.Added++
			continue
		}
		if prev.Items[j] != *it {
			delta.Updated++
		}
	}
	delta.Removed = max(0, len(prev.Items)+delta.Added-len(out.Items))
	out.Delta = delta
	if delta.Added+delta.Updated+delta.Removed == 0 && reflect.DeepEqual(prev.Folders, out.Folders) {
		out.Items = prev.Items
		s.displayOrigin = oldOrigin
	}
}
func (s *Studio) connect(kind, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan.Running || s.installBusy {
		return errors.New("Wait until the current scan or file operation finishes")
	}
	if strings.TrimSpace(path) == "" {
		return errors.New("Choose a folder first")
	}
	p, e := filepath.Abs(strings.TrimSpace(path))
	if e != nil {
		return e
	}
	i, e := os.Stat(p)
	if e != nil || !i.IsDir() {
		return errors.New("Choose an existing folder")
	}
	canonical, er := canonicalFolder(p)
	if er != nil || !strings.EqualFold(canonical, p) {
		return errors.New("Choose the original folder directly, without a junction or link")
	}
	if er = checkGameOverlap(canonical, kind == "library"); er != nil {
		return er
	}
	if kind == "library" {
		found := false
		for _, sub := range []string{"Collections", "MySaves", "CustomAssets", "CustomPoses"} {
			if i, e := os.Stat(filepath.Join(p, sub)); e == nil && i.IsDir() {
				found = true
			}
		}
		if !found {
			return errors.New("Choose the content root containing Collections, MySaves, CustomAssets or CustomPoses")
		}
	} else if kind != "media" {
		return errors.New("Unknown folder type")
	}
	if pathsOverlap(s.dir, p) || pathsOverlap(p, s.dir) {
		return errors.New("Keep content folders separate from WILMA's profile")
	}
	if e = s.checkInboxTargetLocked(p); e != nil {
		return e
	}
	if kind == "library" {
		for _, l := range s.config.MediaLibraries {
			if pathsOverlap(l.Path, p) || pathsOverlap(p, l.Path) {
				return errors.New("Game content must stay separate from all Media libraries")
			}
		}
	}
	other := s.config.Library
	if kind == "library" {
		other = s.config.Media
	}
	if other != "" {
		a, ae := filepath.Rel(other, p)
		b, be := filepath.Rel(p, other)
		if (ae == nil && a != ".." && !strings.HasPrefix(a, ".."+string(os.PathSeparator))) || (be == nil && b != ".." && !strings.HasPrefix(b, ".."+string(os.PathSeparator))) {
			return errors.New("Artwork folder must be separate from the game content folder")
		}
	}
	old := s.config
	s.plans = map[string]Plan{}
	if kind == "library" {
		s.config.Library = p
	} else {
		s.config.Media = p
		s.rememberMediaLibrary(p, "")
	}
	if e = s.save(); e != nil {
		s.config = old
		return e
	}
	return nil
}
func copyFile(src, dst string) error {
	f, e := os.Open(src)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
		return e
	}
	o, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = io.Copy(o, f)
	if e == nil {
		e = o.Sync()
	}
	ce := o.Close()
	if e != nil {
		os.Remove(dst)
		return e
	}
	if ce != nil {
		os.Remove(dst)
		return ce
	}
	return nil
}
func existsFold(path string) bool {
	ents, e := os.ReadDir(filepath.Dir(path))
	if e != nil {
		return false
	}
	for _, ent := range ents {
		if strings.EqualFold(ent.Name(), filepath.Base(path)) {
			return true
		}
	}
	return false
}
func (s *Studio) plan(action string, ids []string, name, folder, prefix string) (Plan, error) {
	return s.planNames(action, ids, name, folder, prefix, nil)
}
func (s *Studio) planNames(action string, ids []string, name, folder, prefix string, names map[string]string) (Plan, error) {
	return s.planNamesContext(context.Background(), action, ids, name, folder, prefix, names, nil)
}

// Snapshot only the selection. File reads and directory checks must never hold
// the UI mutex, even for clients using the synchronous preview endpoint.
func (s *Studio) planNamesContext(ctx context.Context, action string, ids []string, name, folder, prefix string, names map[string]string, progress func(int, int, string) error) (Plan, error) {
	return s.planNamesOptionsContext(ctx, action, ids, name, folder, prefix, names, nil, progress)
}
func (s *Studio) planNamesOptionsContext(ctx context.Context, action string, ids []string, name, folder, prefix string, names map[string]string, moveOptions *MoveOptions, progress func(int, int, string) error) (Plan, error) {
	if e := ctx.Err(); e != nil {
		return Plan{}, e
	}
	if len(ids) == 0 || len(ids) > 500 {
		return Plan{}, errors.New("Select 1 to 500 items")
	}
	if action != "rename" && action != "move" && action != "duplicate" && action != "trash" {
		return Plan{}, errors.New("Unknown operation")
	}
	if action == "rename" && len(ids) != 1 && len(names) != len(ids) {
		return Plan{}, errors.New("Provide a new name for every selected item")
	}
	if name != "" {
		if e := validName(name); e != nil {
			return Plan{}, e
		}
	}
	if prefix != "" {
		if e := validName(prefix + "x"); e != nil {
			return Plan{}, e
		}
	}
	var library, media, scanAt string
	items := make([]Item, 0, len(ids))
	metadata := map[string]Meta{}
	if e := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.scan.Running {
			return errors.New("Finish scanning before changing files")
		}
		library, media, scanAt = s.config.Library, s.config.Media, s.scan.At
		for _, id := range ids {
			it, e := s.get(id)
			if e != nil {
				return e
			}
			items = append(items, it)
			key := s.metaKey(it.Kind, id)
			metadata[key] = s.config.Metadata[key]
		}
		return nil
	}(); e != nil {
		return Plan{}, e
	}
	p := Plan{ID: uid(), Action: action, Items: []string{}, Status: "planned", At: time.Now().Format(time.RFC3339Nano), MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}}
	seen := map[string]bool{}
	destSeen := map[string]bool{}
	directoryNames := map[string]map[string]bool{}
	occupied := func(path string) (bool, error) {
		dir := filepath.Dir(path)
		names, ok := directoryNames[dir]
		if !ok {
			entries, e := os.ReadDir(dir)
			if e != nil && !os.IsNotExist(e) {
				return false, e
			}
			names = map[string]bool{}
			for _, ent := range entries {
				names[strings.ToLower(ent.Name())] = true
			}
			directoryNames[dir] = names
		}
		return names[strings.ToLower(filepath.Base(path))], nil
	}
	kind := ""
	for _, it := range items {
		folder := folder
		if moveOptions != nil && moveOptions.Destinations != nil {
			folder = moveOptions.Destinations[it.ID]
		}
		if e := ctx.Err(); e != nil {
			return Plan{}, e
		}
		if progress != nil {
			if e := progress(0, 0, "Checking paths and destination names: "+it.Name); e != nil {
				return Plan{}, e
			}
		}
		id := it.ID
		if seen[id] {
			return Plan{}, errors.New("Duplicate selection")
		}
		seen[id] = true
		if it.Kind == "assets" {
			return Plan{}, errors.New("CustomAssets are read-only")
		}
		if kind == "" {
			kind = it.Kind
		} else if kind != it.Kind {
			return Plan{}, errors.New("Select items from one module per operation")
		}
		root := library
		if it.Kind == "media" {
			root = media
		}
		destRel := it.Path
		switch action {
		case "rename":
			nm := name
			if names != nil {
				nm = names[id]
			}
			if e := validName(nm); e != nil {
				return Plan{}, e
			}
			if nm == "" {
				return Plan{}, errors.New("Enter a new name")
			}
			destRel = filepath.ToSlash(filepath.Join(it.Folder, nm+it.Ext))
			if moveOptions != nil && strings.EqualFold(destRel, it.Path) {
				p.Skipped++
				continue
			}
		case "move":
			if it.Kind == "poses" {
				return Plan{}, errors.New("Poses must stay directly in CustomPoses")
			}
			if !allowed(it.Kind, filepath.ToSlash(filepath.Join(folder, filepath.Base(it.Path)))) {
				return Plan{}, errors.New("Destination is outside this module")
			}
			if it.Kind == "scenes" {
				a := strings.Split(it.Path, "/")
				b := strings.Split(filepath.ToSlash(folder), "/")
				if len(b) < 2 || a[1] != b[1] {
					return Plan{}, errors.New("Scenes must stay in their original world")
				}
			}
			destName := filepath.Base(it.Path)
			if moveOptions != nil && moveOptions.Names[it.ID] != "" {
				if e := validName(moveOptions.Names[it.ID]); e != nil {
					return Plan{}, e
				}
				destName = moveOptions.Names[it.ID] + it.Ext
			}
			destRel = filepath.ToSlash(filepath.Join(folder, destName))
			if strings.EqualFold(destRel, it.Path) {
				p.Skipped++
				continue
			}
		case "duplicate":
			nm := name
			if nm == "" {
				nm = prefix + it.Name + " - Copy"
			}
			destRel = filepath.ToSlash(filepath.Join(it.Folder, nm+it.Ext))
		}
		if (action == "move" || action == "rename") && moveOptions != nil {
			choice := moveOptions.Choices[id]
			if choice == "skip" {
				p.Skipped++
				continue
			}
			conflicting, e := moveNameConflicts(root, it, destRel, occupied, destSeen)
			if e != nil {
				return Plan{}, e
			}
			if len(conflicting) > 0 {
				if moveOptions.SkipConflicts {
					p.Skipped++
					continue
				}
				if choice != "keepboth" {
					p.Conflicts = append(p.Conflicts, MoveConflict{ID: id, Name: it.Name + it.Ext, Source: it.Path, Destination: destRel, Files: conflicting})
					continue
				}
				found := false
				for n := 2; n <= 100000; n++ {
					if e := ctx.Err(); e != nil {
						return Plan{}, e
					}
					stem := strings.TrimSuffix(filepath.Base(destRel), it.Ext)
					candidate := filepath.ToSlash(filepath.Join(folder, fmt.Sprintf("%s (%d)%s", stem, n, it.Ext)))
					conflicting, e = moveNameConflicts(root, it, candidate, occupied, destSeen)
					if e != nil {
						return Plan{}, e
					}
					if len(conflicting) == 0 {
						destRel = candidate
						found = true
						break
					}
				}
				if !found {
					return Plan{}, errors.New("No available copy name. Choose another folder")
				}
			}
		}
		destID := itemID(it.Kind, destRel)
		key := strings.ToLower(root) + "|" + id
		p.MetaBefore[key] = metadata[key]
		p.MetaAfter[strings.ToLower(root)+"|"+destID] = metadata[key]
		p.Items = append(p.Items, id)
		rels := []string{it.Path}
		if it.Preview != "" && it.Preview != it.Path {
			rels = append(rels, it.Preview)
		}
		for _, rel := range rels {
			src, e := safe(root, rel)
			if e != nil {
				return Plan{}, e
			}
			dest := filepath.Join(root, filepath.FromSlash(destRel))
			if rel != it.Path {
				dest = strings.TrimSuffix(dest, filepath.Ext(dest)) + filepath.Ext(rel)
			}
			if action == "trash" {
				dest = filepath.Join(s.dir, "recovery", p.ID, it.Kind, filepath.FromSlash(rel))
			}
			if src == dest || strings.EqualFold(src, dest) {
				return Plan{}, errors.New("Choose a different name or destination")
			}
			if action != "trash" {
				rr, _ := filepath.Rel(root, dest)
				if _, e = safe(root, rr); e != nil {
					return Plan{}, e
				}
			}
			exists, e := occupied(dest)
			if e != nil {
				return Plan{}, fmt.Errorf("Cannot check destination folder: %w", e)
			}
			if exists || destSeen[strings.ToLower(dest)] {
				return Plan{}, fmt.Errorf("Destination already exists: %s", filepath.Base(dest))
			}
			destSeen[strings.ToLower(dest)] = true
			info, e := os.Lstat(src)
			if e != nil {
				return Plan{}, e
			}
			if !info.Mode().IsRegular() {
				return Plan{}, fmt.Errorf("Cannot move a link, folder or special file: %s", rel)
			}
			destRoot := root
			if action == "trash" {
				destRoot = s.dir
			}
			p.Steps = append(p.Steps, Step{Source: src, Dest: dest, Size: info.Size(), SourceRoot: root, DestRoot: destRoot, QuickHash: action == "rename" && moveOptions != nil && moveOptions.FastRename})
		}
	}
	if len(p.Conflicts) > 0 {
		p.ID, p.Status, p.Steps, p.Items = "", "conflicts", nil, nil
		return p, nil
	}
	if len(p.Steps) == 0 && moveOptions != nil {
		p.ID, p.Status = "", "noop"
		return p, nil
	}
	if len(p.Steps) == 0 {
		return Plan{}, errors.New("These files are already in that folder")
	}
	// Check every destination before reading any file bytes. A collision should
	// fail promptly, even when an earlier selected save is very large.
	for i := range p.Steps {
		st := &p.Steps[i]
		label := "Verifying " + filepath.Base(st.Source)
		if progress != nil {
			if e := progress(i, len(p.Steps), label); e != nil {
				return Plan{}, e
			}
		}
		before, e := os.Stat(st.Source)
		if e != nil {
			return Plan{}, e
		}
		lastProgress := time.Now()
		h, e := recordedStepHash(ctx, *st, st.Source, func(n int64) error {
			if progress != nil && (time.Since(lastProgress) >= 100*time.Millisecond || n >= st.Size) {
				lastProgress = time.Now()
				if st.QuickHash {
					return progress(i, len(p.Steps), "Checking filename and file details: "+filepath.Base(st.Source))
				}
				return progress(i, len(p.Steps), fmt.Sprintf("%s · %.1f / %.1f MB", label, float64(n)/(1<<20), float64(st.Size)/(1<<20)))
			}
			return nil
		})
		if e != nil {
			return Plan{}, fmt.Errorf("Cannot check %s: %w", filepath.Base(st.Source), e)
		}
		after, e := os.Stat(st.Source)
		if e != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || after.Size() != st.Size {
			return Plan{}, errors.New("A selected file changed while preparing the preview. Refresh and try again")
		}
		st.Hash = h
		st.Modified = after.ModTime().UnixNano()
		if progress != nil {
			if e := progress(i+1, len(p.Steps), label); e != nil {
				return Plan{}, e
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return Plan{}, e
	}
	if s.scan.Running || s.scan.At != scanAt || s.config.Library != library || s.config.Media != media {
		return Plan{}, errors.New("The library changed while preparing this preview. Review the move again")
	}
	for key, before := range p.MetaBefore {
		if s.config.Metadata[key] != before {
			return Plan{}, errors.New("Selected file labels changed. Review the move again")
		}
	}
	s.plans[p.ID] = p
	return p, nil
}
func (s *Studio) journal(p Plan) error {
	dir := filepath.Join(s.dir, "journal")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	return atomicRecord(filepath.Join(dir, p.ID+".json"), p, false)
}
func (s *Studio) commit(id string) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.startupRecovery) > 0 {
		return Plan{}, errors.New("Resolve interrupted operations in Recovery first")
	}
	if s.installBusy {
		return Plan{}, errors.New("Finish the installation first")
	}
	p, ok := s.plans[id]
	if !ok {
		return p, errors.New("Preview expired. Prepare again")
	}
	if p.Organized {
		return p, errors.New("Use Apply organisation for this preview")
	}
	if p.Deletion != nil {
		return p, errors.New("Use the reviewed permanent-deletion action")
	}
	if p.Install != nil {
		return p, errors.New("Use the reviewed installation action")
	}
	delete(s.plans, id)
	if s.scan.Running {
		return p, errors.New("Scan in progress")
	}
	if e := verifyKeepers(p); e != nil {
		return p, e
	}
	if e := s.connectedPlan(p); e != nil {
		return p, e
	}
	if p.Action != "import" {
		for k, v := range p.MetaBefore {
			if s.config.Metadata[k] != v {
				return p, errors.New("Labels changed after review. Make a fresh preview to preserve your latest edits")
			}
		}
		for k, v := range p.MetaAfter {
			if before, source := p.MetaBefore[k]; source && before == s.config.Metadata[k] {
				continue
			}
			if existing, ok := s.config.Metadata[k]; ok && existing != (Meta{}) && existing != v {
				return p, errors.New("Destination labels already exist. No files have been changed")
			}
		}
	}
	if p.Action == "import" {
		for k := range p.MetaAfter {
			if s.config.Metadata[k] != p.MetaBefore[k] {
				return p, errors.New("Labels changed after backup review. Prepare the restore again")
			}
		}
	}
	if p.FolderMove != nil {
		return s.commitFolderRename(p)
	}
	for _, st := range p.Steps {
		if e := checkStep(st); e != nil {
			return p, e
		}
		h, e := fileHash(st.Source)
		if e != nil || h != st.Hash {
			return p, errors.New("Source changed after preview. Refresh and try again")
		}
		if existsFold(st.Dest) {
			return p, errors.New("Destination changed after preview")
		}
	}
	p.Status = "applying"
	if e := s.journal(p); e != nil {
		return p, e
	}
	fail := func(e error) (Plan, error) {
		re := rollbackFiles(p)
		p.Status = "rolled back"
		if re != nil {
			p.Status = "recovery required"
			e = fmt.Errorf("%v; recovery: %v", e, re)
		}
		p.Error = e.Error()
		s.journal(p)
		return p, e
	}
	for _, st := range p.Steps {
		if e := copyFile(st.Source, st.Dest); e != nil {
			return fail(e)
		}
		if e := setStepTime(st.Dest, st); e != nil {
			return fail(e)
		}
		h, e := fileHash(st.Dest)
		if e != nil || h != st.Hash {
			return fail(errors.New("Copy verification failed"))
		}
	}
	if p.Action != "duplicate" && p.Action != "import" {
		for _, st := range p.Steps {
			h, e := fileHash(st.Source)
			if e != nil || h != st.Hash {
				return fail(errors.New("Source changed during the operation; originals and recovery copies are retained"))
			}
			if keep, ok := p.Keepers[st.Hash]; ok {
				if _, e := verifyVersion(keep, st.Hash); e != nil {
					return fail(e)
				}
			}
			if e := removeWithSurvivor(st.Source, st.Dest, st.Hash); e != nil {
				return fail(e)
			}
		}
	}
	old := map[string]Meta{}
	for k, v := range s.config.Metadata {
		old[k] = v
	}
	if p.Action != "duplicate" && p.Action != "import" {
		for k := range p.MetaBefore {
			delete(s.config.Metadata, k)
		}
	}
	if p.Action != "trash" {
		for k, v := range p.MetaAfter {
			s.config.Metadata[k] = v
		}
	}
	if e := s.save(); e != nil {
		s.config.Metadata = old
		return fail(e)
	}
	p.Status = "complete"
	if e := s.journal(p); e != nil {
		return p, e
	}
	if p.Action == "import" {
		for _, st := range p.Steps {
			_ = removeWithSurvivor(st.Source, st.Dest, st.Hash)
		}
	}
	if p.Action == "move" {
		s.updateMovedItems(p)
	}
	return p, nil
}

// A move stays within its section, so counts and storage do not change. Update
// just the moved records rather than rereading a potentially huge CustomAssets
// tree after every drag-and-drop. The caller holds s.mu.
func (s *Studio) updateMovedItems(p Plan) {
	steps := map[string]Step{}
	knownFolders := map[string]map[string]bool{}
	for kind, folders := range s.scan.Folders {
		knownFolders[kind] = map[string]bool{}
		for _, f := range folders {
			knownFolders[kind][f] = true
		}
	}
	for _, st := range p.Steps {
		steps[st.Source] = st
	}
	for _, id := range p.Items {
		i, ok := s.itemIndex[id]
		if !ok {
			continue
		}
		it := &s.scan.Items[i]
		root := s.root(it.Kind)
		st, ok := steps[filepath.Join(root, filepath.FromSlash(it.Path))]
		if !ok {
			continue
		}
		rel, _ := filepath.Rel(root, st.Dest)
		it.Path = filepath.ToSlash(rel)
		it.ID = itemID(it.Kind, it.Path)
		it.Name = strings.TrimSuffix(filepath.Base(it.Path), filepath.Ext(it.Path))
		it.Folder = filepath.ToSlash(filepath.Dir(it.Path))
		if it.Folder == "." {
			it.Folder = ""
		}
		if paired, ok := steps[filepath.Join(root, filepath.FromSlash(it.Preview))]; it.Preview != "" && ok {
			rel, _ = filepath.Rel(root, paired.Dest)
			it.Preview = filepath.ToSlash(rel)
		}
		if info, e := os.Stat(st.Dest); e == nil {
			it.Modified = info.ModTime().UnixMilli()
		}
		it.Meta = s.config.Metadata[s.metaKey(it.Kind, it.ID)]
		it.Thumbnail = it.Meta.Thumbnail
		known := knownFolders[it.Kind]
		if known == nil {
			known = map[string]bool{}
			knownFolders[it.Kind] = known
		}
		for f := it.Folder; ; {
			if !known[f] {
				s.scan.Folders[it.Kind] = append(s.scan.Folders[it.Kind], f)
				known[f] = true
			}
			if f == "" || !strings.Contains(f, "/") {
				break
			}
			f = f[:strings.LastIndex(f, "/")]
			if it.Kind == "scenes" && f == "MySaves" {
				break
			}
		}
	}
	sort.Slice(s.scan.Items, func(i, j int) bool { return s.scan.Items[i].Modified > s.scan.Items[j].Modified })
	s.itemIndex = make(map[string]int, len(s.scan.Items))
	for i, it := range s.scan.Items {
		s.itemIndex[it.ID] = i
	}
	s.scan.At = nextScanStamp(s.scan.At, time.Now())
}
func rollbackFiles(p Plan) error {
	if p.Deletion != nil {
		return restoreDeletionFiles(&p, false)
	}
	if p.MediaImport != nil {
		return rollbackMediaImport(p)
	}
	if p.Organized {
		return rollbackOrganizer(p)
	}
	if p.Install != nil {
		return rollbackInstall(p)
	}
	if p.FolderMove != nil {
		return rollbackFolderRename(p)
	}
	return restoreFiles(p)
}
func (s *Studio) recoverInterrupted(deferDeletionRecovery ...bool) error {
	deferred := len(deferDeletionRecovery) > 0 && deferDeletionRecovery[0]
	files, _ := filepath.Glob(filepath.Join(s.dir, "journal", "*.json"))
	for _, f := range files {
		var p Plan
		b, e := os.ReadFile(f)
		if e != nil {
			if deferred {
				s.startupRecovery = append(s.startupRecovery, StartupRecovery{ID: strings.TrimSuffix(filepath.Base(f), ".json"), Error: "Could not read the interrupted-operation record: " + e.Error()})
				continue
			}
			return e
		}
		if e = json.Unmarshal(b, &p); e != nil {
			if deferred {
				s.startupRecovery = append(s.startupRecovery, StartupRecovery{ID: strings.TrimSuffix(filepath.Base(f), ".json"), Error: "An operation record could not be read. Its files were left intact: " + e.Error()})
				continue
			}
			return e
		}
		if deferred && pendingChange(p) {
			s.startupRecovery = append(s.startupRecovery, startupRecoveryRow(p))
			continue
		}
		if p.Deletion != nil && (p.Status == "applying" || p.Status == "deleting" || p.Status == "recovery required") {
			if p.Deletion.Kind != "media" && gameRunning() {
				p.Error = "Close Wild Life and reopen WILMA to restore the remaining files from this interrupted deletion"
				if e = s.journal(p); e != nil {
					return e
				}
				continue
			}
			if e = s.recoverFileDeletion(p); e != nil {
				return e
			}
			continue
		}
		if p.Status == "applying" || p.Status == "undoing" {
			if gameRunning() {
				p.Error = "Close Wild Life and reopen the studio to recover this interrupted operation"
				if e = s.journal(p); e != nil {
					return e
				}
				continue
			}
			if e = rollbackFiles(p); e != nil {
				p.Status = "recovery required"
				p.Error = e.Error()
			} else {
				p.Status = "rolled back"
				for k := range p.MetaAfter {
					delete(s.config.Metadata, k)
				}
				for k, v := range p.MetaBefore {
					s.config.Metadata[k] = v
				}
				restoreFolderCovers(&s.config, p)
				if e = s.save(); e != nil {
					return e
				}
			}
			if e = s.journal(p); e != nil {
				return e
			}
		}
	}
	return nil
}
func (s *Studio) history() []Plan {
	out := []Plan{}
	files, _ := filepath.Glob(filepath.Join(s.dir, "journal", "*.json"))
	for _, f := range files {
		var p Plan
		b, e := os.ReadFile(f)
		if e == nil && json.Unmarshal(b, &p) == nil {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}
func (s *Studio) undo(id string) error {
	return s.undoWithZIPReview(id, "")
}
func (s *Studio) undoWithZIPReview(id, digest string) error {
	s.mu.Lock()
	cacheDirty := false
	var reportMove *Plan
	defer func() {
		s.mu.Unlock()
		if cacheDirty {
			_ = s.persistMediaCache()
		}
		if reportMove != nil {
			_ = s.remapMediaVersionReport(*reportMove)
		}
	}()
	if len(s.startupRecovery) > 0 {
		return errors.New("Review interrupted operations first")
	}
	if s.installBusy {
		return errors.New("Finish the installation first")
	}
	if s.scan.Running {
		return errors.New("Scan in progress")
	}
	b, e := os.ReadFile(filepath.Join(s.dir, "journal", filepath.Base(id)+".json"))
	if e != nil {
		return e
	}
	var p Plan
	if e = json.Unmarshal(b, &p); e != nil {
		return e
	}
	if !validBackupID(id) || p.ID != id || p.Status != "complete" {
		return errors.New("This operation cannot be undone")
	}
	if digest != "" {
		review, err := s.selectZIPUndo(p)
		if err != nil {
			return err
		}
		if review.Digest != digest {
			return errors.New("Restore record changed. Review the files again")
		}
		p = review.Plan
		p.ZIPSurvivors = review.Survivors
	}
	if p.Install != nil {
		return errors.New("Use Undo installation to preserve shared assets")
	}
	if p.MediaImport != nil {
		return errors.New("Use Undo media import to restore this import with progress")
	}
	if p.FolderMove != nil {
		return s.undoFolderRename(p)
	}
	if e = s.connectedPlan(p); e != nil {
		return e
	}
	if p.Action == "duplicate" && !p.MediaEdit {
		if e = preflightRollback(p); e != nil {
			return e
		}
	}
	if p.Action == "import" {
		for _, st := range p.Steps {
			if strings.HasPrefix(strings.ToLower(filepath.ToSlash(mustRelative(st.DestRoot, st.Dest))), "customassets/") {
				return errors.New("ZIP Undo paused. Restored assets may be shared by other saves. All restored files were kept")
			}
		}
	}
	if p.Action != "duplicate" && p.Action != "import" {
		for key, prior := range p.MetaBefore {
			if current, present := s.config.Metadata[key]; present && current != prior {
				if after, shared := p.MetaAfter[key]; !shared || after != current {
					return errors.New("The original location now has different notes or labels. Both versions were kept")
				}
			}
		}
	}
	if p.Action != "trash" {
		for k, v := range p.MetaAfter {
			if s.config.Metadata[k] != v {
				return errors.New("Labels changed since this operation. Restore them before undoing this change")
			}
		}
	}
	for _, st := range p.Steps {
		if e := checkStep(st); e != nil {
			return e
		}
		h, e := fileRecordedStepHash(st, st.Dest)
		if e != nil || h != st.Hash {
			return errors.New("A file changed since the operation. Recovery has been blocked to preserve it")
		}
		if p.Action != "duplicate" && p.Action != "import" && existsFold(st.Source) {
			return errors.New("Original location is occupied; move the conflicting file first")
		}
	}
	p.Status = "undoing"
	if e = s.journal(p); e != nil {
		return e
	}
	if e = rollbackFiles(p); e != nil {
		p.Status = "recovery required"
		p.Error = e.Error()
		s.journal(p)
		return e
	}
	for k := range p.MetaAfter {
		delete(s.config.Metadata, k)
	}
	if p.Action != "duplicate" {
		for k, v := range p.MetaBefore {
			s.config.Metadata[k] = v
		}
	}
	if e = s.save(); e != nil {
		return e
	}
	if p.Organized || p.Versioned {
		reverse := Plan{Action: "move", Steps: []Step{}, Items: []string{}}
		for _, id := range p.Items {
			for _, st := range p.Steps {
				kind := strings.SplitN(id, ":", 2)[0]
				sourceRel := strings.SplitN(id, ":", 2)[1]
				if st.Source == filepath.Join(st.SourceRoot, filepath.FromSlash(sourceRel)) {
					rel, _ := filepath.Rel(st.DestRoot, st.Dest)
					reverse.Items = append(reverse.Items, itemID(kind, filepath.ToSlash(rel)))
				}
			}
		}
		for _, st := range p.Steps {
			reverse.Steps = append(reverse.Steps, Step{Source: st.Dest, Dest: st.Source, SourceRoot: st.DestRoot, DestRoot: st.SourceRoot, Hash: st.Hash, Size: st.Size})
			if d, ok := s.mediaCache[st.Dest]; ok {
				s.mediaCache[st.Source] = d
				delete(s.mediaCache, st.Dest)
			}
		}
		s.updateMovedItems(reverse)
		reportMove = &reverse
		for i := range s.scan.Items {
			it := &s.scan.Items[i]
			it.Meta = s.config.Metadata[s.metaKey(it.Kind, it.ID)]
			it.Thumbnail = it.Meta.Thumbnail
		}
	}
	cacheDirty = p.Organized || p.MediaEdit
	if p.MediaEdit {
		s.removeEditedItems(p)
	}
	p.Status = "undone"
	return s.journal(p)
}
func decodeSave(b []byte) (any, error) {
	if len(b) >= 2 && (bytes.Equal(b[:2], []byte{255, 254}) || bytes.Equal(b[:2], []byte{254, 255})) {
		if (len(b)-2)%2 != 0 {
			return nil, errors.New("Truncated UTF-16")
		}
		u := make([]uint16, (len(b)-2)/2)
		for i := range u {
			if b[0] == 255 {
				u[i] = binary.LittleEndian.Uint16(b[2+i*2:])
			} else {
				u[i] = binary.BigEndian.Uint16(b[2+i*2:])
			}
		}
		b = []byte(string(utf16.Decode(u)))
	}
	b = bytes.TrimPrefix(b, []byte{239, 187, 191})
	var d any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	e := dec.Decode(&d)
	if e == nil {
		var extra any
		if dec.Decode(&extra) != io.EOF {
			e = errors.New("Unexpected data after JSON")
		}
	}
	return d, e
}
func references(d any) []string {
	set := map[string]bool{}
	var walk func(any)
	walk = func(x any) {
		switch v := x.(type) {
		case map[string]any:
			for _, a := range v {
				walk(a)
			}
		case []any:
			for _, a := range v {
				walk(a)
			}
		case string:
			p := strings.ReplaceAll(v, "\\", "/")
			ext := strings.ToLower(filepath.Ext(p))
			if supportedDependencyExt(ext) {
				if !strings.Contains(p, ":") && !strings.HasPrefix(p, "/") {
					if strings.HasPrefix(strings.ToLower(p), "customassets/") {
						p = p[len("CustomAssets/"):]
					}
					if strings.Contains(p, "/") {
						set[p] = true
					}
				} else {
					set[p] = true
				}
			}
		}
	}
	walk(d)
	out := []string{}
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
func (s *Studio) inspect(id string) (map[string]any, error) {
	return s.inspectContext(context.Background(), id)
}

type Dup struct {
	Hash    string   `json:"hash"`
	Size    int64    `json:"size"`
	Paths   []string `json:"paths"`
	Savings int64    `json:"savings"`
}

func (s *Studio) duplicates() (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sizes := map[int64][]Item{}
	for _, it := range s.scan.Items {
		if it.Kind == "assets" {
			sizes[it.Size] = append(sizes[it.Size], it)
		}
	}
	out := []Dup{}
	var savings int64
	for _, group := range sizes {
		if len(group) < 2 {
			continue
		}
		hashes := map[string][]string{}
		for _, it := range group {
			p, e := safe(s.config.Library, it.Path)
			if e != nil {
				return nil, e
			}
			h, e := fileHash(p)
			if e != nil {
				return nil, e
			}
			hashes[h] = append(hashes[h], it.Path)
		}
		for h, paths := range hashes {
			if len(paths) > 1 {
				sv := int64(len(paths)-1) * group[0].Size
				savings += sv
				out = append(out, Dup{h, group[0].Size, paths, sv})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Savings > out[j].Savings })
	return map[string]any{"groups": out, "potentialBytes": savings, "note": "Byte-identical files. Potential storage only; referenced paths cannot safely be deleted."}, nil
}
func (s *Studio) export(ids []string, assets bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ids) == 0 {
		return "", errors.New("Select items first")
	}
	dstDir := filepath.Join(s.dir, "exports")
	if e := os.MkdirAll(dstDir, 0700); e != nil {
		return "", e
	}
	dst := filepath.Join(dstDir, "WILMA-backup-"+time.Now().Format("20060102-150405")+"-"+uid()[:6]+".zip")
	f, e := os.CreateTemp(dstDir, ".wilma-*.partial")
	if e != nil {
		return "", e
	}
	defer func() { f.Close(); os.Remove(f.Name()) }()
	z := zip.NewWriter(f)
	files := map[string]string{}
	missing := []string{}
	metas := map[string]Meta{}
	for _, id := range ids {
		it, e := s.get(id)
		if e != nil {
			z.Close()
			f.Close()
			return "", e
		}
		root := s.root(it.Kind)
		key := it.Path
		if it.Kind == "media" {
			key = "Media/" + it.Path
		}
		files[key] = filepath.Join(root, filepath.FromSlash(it.Path))
		if it.Preview != "" && it.Preview != it.Path {
			files[it.Preview] = filepath.Join(root, filepath.FromSlash(it.Preview))
		}
		metas[id] = s.config.Metadata[s.metaKey(it.Kind, id)]
		if name := metas[id].Thumbnail; validThumb(name) {
			path, e := safe(s.dir, "thumbnails/"+name)
			if e != nil {
				return "", e
			}
			files["WLStudio-thumbnails/"+name] = path
		}
		if assets && it.Ext == ".json" {
			b, e := os.ReadFile(files[key])
			if e != nil {
				return "", e
			}
			d, e := decodeSave(b)
			if e != nil {
				return "", e
			}
			for _, r := range references(d) {
				p, e := safe(s.config.Library, "CustomAssets/"+r)
				if e != nil {
					missing = append(missing, r)
					continue
				}
				if i, e := os.Stat(p); e == nil && !i.IsDir() {
					files["CustomAssets/"+r] = p
				} else {
					missing = append(missing, r)
				}
			}
		}
	}
	err := func() error {
		for rel, path := range files {
			root := s.config.Library
			if strings.HasPrefix(rel, "Media/") {
				root = s.config.Media
			}
			if strings.HasPrefix(rel, "WLStudio-thumbnails/") {
				root = s.dir
			}
			r, e := filepath.Rel(root, path)
			if e != nil {
				return e
			}
			if _, e = safe(root, r); e != nil {
				return e
			}
			w, e := z.Create(rel)
			if e != nil {
				return e
			}
			src, e := os.Open(path)
			if e != nil {
				return e
			}
			_, e = io.Copy(w, src)
			src.Close()
			if e != nil {
				return e
			}
		}
		w, e := z.Create("WLStudio-manifest.json")
		if e != nil {
			return e
		}
		return json.NewEncoder(w).Encode(map[string]any{"format": "WLContentStudio-1", "metadata": metas, "missingDependencies": missing, "dependencyNote": "JSON references only; OBJ/MTL and other secondary dependencies may need additional files. This package is a backup, not a guaranteed self-contained import."})
	}()
	ce := z.Close()
	if err != nil {
		return "", err
	}
	if ce != nil {
		return "", ce
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	archive, e := zip.OpenReader(f.Name())
	if e != nil {
		return "", e
	}
	e = checkArchive(archive.File, true)
	ce = archive.Close()
	if e != nil {
		return "", e
	}
	if ce != nil {
		return "", ce
	}
	if e = renameDirectoryNoReplace(f.Name(), dst); e != nil {
		return "", e
	}
	return dst, nil
}

func checkStep(st Step) error {
	for _, v := range []struct{ root, path string }{{st.SourceRoot, st.Source}, {st.DestRoot, st.Dest}} {
		if v.root == "" {
			return errors.New("Recovery record has no boundary information")
		}
		rel, e := filepath.Rel(v.root, v.path)
		if e != nil {
			return e
		}
		if _, e = safe(v.root, rel); e != nil {
			return e
		}
	}
	return nil
}
