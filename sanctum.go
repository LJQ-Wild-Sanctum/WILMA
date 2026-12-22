package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type SanctumPreferences struct {
	Enabled bool   `json:"enabled"`
	Quick   bool   `json:"quick"`
	MediaID string `json:"mediaID"`
}
type SanctumDestination struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}
type SanctumJob struct {
	BatchID         string               `json:"batchID,omitempty"`
	BatchIndex      int                  `json:"batchIndex,omitempty"`
	ID              string               `json:"id"`
	Release         string               `json:"release"`
	Action          string               `json:"action"`
	Title           string               `json:"title"`
	Creator         string               `json:"creator"`
	Version         string               `json:"version"`
	Page            string               `json:"page"`
	Kind            string               `json:"kind"`
	Phase           string               `json:"phase"`
	Message         string               `json:"message"`
	Error           string               `json:"error,omitempty"`
	At              string               `json:"at"`
	UpdatedAt       string               `json:"updatedAt"`
	Downloaded      int64                `json:"downloaded"`
	Total           int64                `json:"total"`
	Warnings        []string             `json:"warnings"`
	Paths           []string             `json:"paths"`
	Record          string               `json:"record,omitempty"`
	Added           int                  `json:"added"`
	Reused          int                  `json:"reused"`
	Changed         int                  `json:"changed"`
	Already         bool                 `json:"already"`
	Library         string               `json:"library"`
	ItemKind        string               `json:"itemKind,omitempty"`
	ItemID          string               `json:"itemID,omitempty"`
	ManifestKey     string               `json:"manifestKey,omitempty"`
	Destinations    []SanctumDestination `json:"destinations,omitempty"`
	CanUndo         bool                 `json:"canUndo"`
	request         SanctumRequest
	manifest        SanctumManifest
	worker          string
	session         string
	plan            string
	mediaPreview    string
	storedIDs       []string
	mediaIDs        []string
	mediaPaths      map[string]string
	confirmedUpdate bool
	cancelWanted    bool
	resumeScan      bool
}
type sanctumEndpoint struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}
type Sanctum struct {
	s           *Studio
	mu          sync.Mutex
	writeMu     sync.Mutex
	prefs       SanctumPreferences
	current     *SanctumJob
	queue       []SanctumRequest
	history     []SanctumJob
	batch       *SanctumCollection
	origin      string
	client      *http.Client
	ipc         *http.Server
	endpoint    sanctumEndpoint
	done        chan struct{}
	closeOnce   sync.Once
	scanPending bool
	wg          sync.WaitGroup
}

func newSanctum(s *Studio) (*Sanctum, error) {
	return newSanctumFor(s, sanctumOrigin, newSanctumClient(sanctumOrigin))
}
func newSanctumFor(s *Studio, origin string, c *http.Client) (*Sanctum, error) {
	w := &Sanctum{s: s, origin: origin, client: c, history: []SanctumJob{}, done: make(chan struct{})}
	if b, e := os.ReadFile(filepath.Join(s.dir, "sanctum-preferences.json")); e == nil {
		if e = json.Unmarshal(b, &w.prefs); e != nil {
			w.prefs = SanctumPreferences{}
		}
	}
	if b, e := os.ReadFile(filepath.Join(s.dir, "sanctum-history.json")); e == nil {
		_ = json.Unmarshal(b, &w.history)
	}
	if len(w.history) > 500 {
		w.history = w.history[len(w.history)-500:]
	}
	if err := repairSanctumRegistration(w.prefs.Enabled); err != nil {
		// Registration repair must not disable the local receiver or its Reconnect action.
		log.Printf("Website link repair needs attention: %v", err)
	}
	if e := w.startReceiver(); e != nil {
		return nil, e
	}
	w.wg.Add(1)
	go func() { defer w.wg.Done(); w.pump() }()
	return w, nil
}
func (w *Sanctum) close() {
	w.closeOnce.Do(func() {
		close(w.done)
		w.mu.Lock()
		id := ""
		if w.current != nil {
			id = w.current.worker
		}
		w.mu.Unlock()
		if id != "" {
			w.s.getJob(id, true)
		}
		if w.ipc != nil {
			w.ipc.Close()
		}
		os.Remove(filepath.Join(w.s.dir, "sanctum-endpoint.json"))
	})
	w.wg.Wait()
}
func sanctumActivePhase(p string) bool {
	return p == "download" || p == "prepare" || p == "plan" || p == "install" || p == "undo"
}
func sanctumFinalPhase(p string) bool {
	return p == "complete" || p == "failed" || p == "cancelled" || p == "undone"
}
func (w *Sanctum) active() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.current != nil && sanctumActivePhase(w.current.Phase)
}
func (w *Sanctum) reservesFiles() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.current != nil && w.current.Phase != "setup" && !sanctumFinalPhase(w.current.Phase)
}
func (w *Sanctum) offer(q SanctumRequest) error {
	if w.s != nil {
		w.s.updates.gate.RLock()
		defer w.s.updates.gate.RUnlock()
		if w.s.updates.pending.Load() {
			return errors.New("WILMA is restarting. Try the website link again shortly")
		}
	}
	if !releaseIDPattern.MatchString(q.Release) || (q.Action != "install" && q.Action != "save" && q.Action != "store") {
		return errors.New("Invalid Wild Sanctum request")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.done:
		return errors.New("WILMA is closing")
	default:
	}
	if w.current != nil && !sanctumFinalPhase(w.current.Phase) && w.current.Release == q.Release && w.current.Action == q.Action {
		if w.current.request.Ticket != q.Ticket {
			return errors.New("Another request for this release is already open and may contain different files. Finish or cancel it, then choose the files again")
		}
		return nil
	}
	for _, v := range w.queue {
		if v.Release == q.Release && v.Action == q.Action {
			if v.Ticket != q.Ticket {
				return errors.New("Another request for this release is already queued and may contain different files. Finish or cancel it before adding another request")
			}
			return nil
		}
	}
	if len(w.queue) >= 100 {
		return errors.New("Finish the current download queue before adding more content")
	}
	if isCollectionRequest(q) && w.batch != nil && (w.batch.State == "running" || w.batch.State == "review" || w.batch.State == "loading") {
		return errors.New("Finish or cancel the current collection first")
	}
	w.queue = append(w.queue, q)
	return nil
}
func (w *Sanctum) pump() {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-w.done:
			return
		case <-t.C:
		}
		w.mu.Lock()
		select {
		case <-w.done:
			w.mu.Unlock()
			return
		default:
		}
		if (w.current == nil || sanctumFinalPhase(w.current.Phase)) && len(w.queue) > 0 {
			q := w.queue[0]
			w.queue = w.queue[1:]
			w.current = &SanctumJob{ID: uid(), Release: q.Release, Action: q.Action, Kind: map[string]string{"install": "game", "save": "media", "store": "game"}[q.Action], Phase: "setup", Title: "Your Wild Sanctum content", Message: "Let’s get WILMA ready for this download.", At: time.Now().UTC().Format(time.RFC3339), Warnings: []string{}, Paths: []string{}, request: q, BatchID: q.BatchID, BatchIndex: q.BatchIndex}
		}
		if w.current != nil && w.current.BatchID != "" && w.batch != nil && w.batch.ID == w.current.BatchID && !sanctumFinalPhase(w.current.Phase) {
			item := &w.batch.Items[w.current.BatchIndex]
			item.Status = "running"
			item.JobID = w.current.ID
		}
		j := w.current
		collectionReady := j != nil && j.Phase == "setup" && isCollectionRequest(j.request)
		ready := j != nil && j.Phase == "setup" && w.prefs.Enabled
		id, kind, action := "", "", ""
		if j != nil {
			id, kind, action = j.ID, j.Kind, j.Action
		}
		resume := (j == nil || sanctumFinalPhase(j.Phase)) && len(w.queue) == 0 && w.scanPending
		w.mu.Unlock()
		if collectionReady {
			w.loadCollection(id)
			continue
		}
		if resume && !w.anyTaskRunning() {
			w.mu.Lock()
			w.scanPending = false
			w.mu.Unlock()
			_ = w.s.startScan()
		}
		if !ready {
			continue
		}
		w.s.mu.Lock()
		root := w.s.config.Library
		pending := len(w.s.startupRecovery) > 0
		w.s.mu.Unlock()
		if pending {
			continue
		}
		if kind == "game" && action != "store" {
			if _, e := canonicalFolder(root); root == "" || e != nil {
				continue
			}
		}
		if kind == "media" {
			if _, e := w.mediaLibrary(); e != nil {
				continue
			}
		}
		if w.anyTaskRunning() {
			continue
		}
		if e := w.beginDownload(id); e != nil {
			w.fail(id, e)
		}
	}
}
func (w *Sanctum) anyTaskRunning() bool {
	w.s.jobMu.Lock()
	defer w.s.jobMu.Unlock()
	for _, j := range w.s.jobs {
		if j.Status == "running" {
			return true
		}
	}
	return false
}
func (w *Sanctum) mediaLibrary() (MediaLibrary, error) {
	w.mu.Lock()
	id := w.prefs.MediaID
	w.mu.Unlock()
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	for _, l := range w.s.config.MediaLibraries {
		if l.ID == id || (id == "" && l.Path == w.s.config.Media) {
			if _, e := canonicalFolder(l.Path); e != nil {
				return MediaLibrary{}, e
			}
			return l, nil
		}
	}
	return MediaLibrary{}, errors.New("Choose a Media destination first")
}
func (w *Sanctum) setPreferences(p SanctumPreferences) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if e := atomicJSON(filepath.Join(w.s.dir, "sanctum-preferences.json"), p); e != nil {
		return e
	}
	w.mu.Lock()
	w.prefs = p
	w.mu.Unlock()
	return nil
}
func (w *Sanctum) snapshot() map[string]any {
	w.mu.Lock()
	var current *SanctumJob
	if w.current != nil {
		v := *w.current
		v.Paths = append([]string{}, v.Paths...)
		if len(v.Paths) > 100 {
			v.Paths = v.Paths[:100]
		}
		v.Warnings = append([]string{}, v.Warnings...)
		if len(v.Warnings) > 50 {
			v.Warnings = v.Warnings[:50]
		}
		v.Destinations = nil
		current = &v
	}
	h := append([]SanctumJob{}, w.history...)
	if len(h) > 100 {
		h = h[len(h)-100:]
	}
	for n := range h {
		h[n].Destinations = nil
		h[n].Paths = nil
		h[n].Warnings = nil
	}
	prefs := w.prefs
	queued := len(w.queue)
	batch := w.collectionSnapshotLocked()
	w.mu.Unlock()
	w.s.mu.Lock()
	library := w.s.config.Library
	media := w.s.config.Media
	libs := append([]MediaLibrary{}, w.s.config.MediaLibraries...)
	pending := len(w.s.startupRecovery)
	scan := w.s.scan.Running
	w.s.mu.Unlock()
	destinationError := ""
	if current != nil && current.Phase == "setup" {
		if current.Kind == "game" && current.Action != "store" && library != "" {
			if _, e := canonicalFolder(library); e != nil {
				destinationError = "Your saved game folder is unavailable. Reconnect its drive or choose another folder."
			}
		} else if current.Kind == "media" && (prefs.MediaID != "" || media != "") {
			if _, e := w.mediaLibrary(); e != nil {
				destinationError = "Your saved Media destination is unavailable. Reconnect its drive or choose another folder."
			}
		}
	}
	return map[string]any{"batch": batch, "preferences": prefs, "registered": sanctumProtocolRegistered(), "registeredTarget": sanctumRegisteredCommand(), "runningVersion": wilmaVersion, "current": current, "queued": queued, "history": h, "site": w.origin, "version": wilmaVersion, "library": library, "media": media, "mediaLibraries": libs, "detected": detectGameFolder(), "destinationError": destinationError, "recoveryPending": pending, "scanRunning": scan, "otherTask": w.anyTaskRunning() && (current == nil || !sanctumActivePhase(current.Phase))}
}

func (w *Sanctum) beginDownload(id string) error {
	w.mu.Lock()
	if w.current == nil || w.current.ID != id || w.current.Phase != "setup" {
		w.mu.Unlock()
		return nil
	}
	q := w.current.request
	w.current.Phase = "download"
	w.current.Message = "Getting your download information…"
	w.mu.Unlock()
	w.s.mu.Lock()
	running := w.s.scan.Running || w.s.scan.At == ""
	pending := len(w.s.startupRecovery) > 0
	w.s.mu.Unlock()
	if pending {
		return errors.New("Open Recovery to finish the interrupted operation first")
	}
	if running {
		w.s.cancelScan()
	}
	w.mu.Lock()
	w.current.resumeScan = running
	w.mu.Unlock()
	j, e := w.s.backgroundTask("installwebdownload", "Downloading from Wild Sanctum", 0, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		m, e := fetchSanctumManifest(ctx, w.client, w.origin, q)
		if e != nil {
			return nil, e
		}
		root := ""
		if m.Kind == "game" {
			w.s.mu.Lock()
			root = w.s.config.Library
			w.s.mu.Unlock()
		} else {
			l, e := w.mediaLibrary()
			if e != nil {
				return nil, e
			}
			root = l.Path
		}
		key := sanctumManifestKey(m)
		w.mu.Lock()
		w.current.manifest = m
		w.current.Title = m.Title
		w.current.Creator = m.Creator
		w.current.Version = m.Version
		w.current.Page = m.Page
		w.current.Library = root
		w.current.ManifestKey = key
		var total int64
		for _, f := range m.Files {
			total += f.Size
		}
		w.current.Total = total
		w.mu.Unlock()
		if previous := w.findCompleteReceipt(ctx, key, root); q.Action != "store" && previous != nil {
			return map[string]any{"already": previous}, nil
		}
		cache := filepath.Join(w.s.dir, "sanctum-downloads")
		files := []string{}
		var done int64
		for n, f := range m.Files {
			if n > 0 {
				refreshed, err := refreshSanctumFile(ctx, w.client, w.origin, q, m, f)
				if err != nil {
					return nil, err
				}
				f = refreshed
			}
			progressFile := func(bytes int64) {
				w.mu.Lock()
				w.current.Downloaded = done + bytes
				w.current.Message = fmt.Sprintf("Downloading %d / %d · %s", n+1, len(m.Files), f.Name)
				w.mu.Unlock()
				progress(n, len(m.Files), "Downloading "+f.Name)
			}
			download := func() (string, error) { return downloadSanctumFile(ctx, w.client, f, cache, progressFile) }
			p, e := download()
			if errors.Is(e, errSanctumURLExpired) {
				refreshed, err := refreshSanctumFile(ctx, w.client, w.origin, q, m, f)
				if err != nil {
					return nil, err
				}
				f = refreshed
				p, e = download()
			}
			if e != nil {
				return nil, e
			}
			done += f.Size
			files = append(files, p)
		}
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		if m.Kind == "game" {
			ids := []string{}
			for n, p := range files {
				f, e := os.Open(p)
				if e != nil {
					return nil, e
				}
				stored, _, e := w.s.collectPackageStream(ctx, f, m.Files[n].Name, m.Files[n].Size, m)
				f.Close()
				if e != nil {
					return nil, e
				}
				if stored.Error != "" {
					return nil, errors.New(stored.Error)
				}
				ids = append(ids, stored.ID)
				if e = w.markPackage(stored.ID, m); e != nil {
					return nil, e
				}
			}
			return map[string]any{"storedIDs": ids}, nil
		}
		ids, paths, e := w.stageMedia(ctx, id, m, files)
		if e != nil {
			return nil, e
		}
		return map[string]any{"mediaIDs": ids, "mediaPaths": paths}, nil
	})
	if e != nil {
		return e
	}
	w.setWorker(id, j, "download")
	return nil
}
func (w *Sanctum) markPackage(id string, m SanctumManifest) error {
	w.s.packageMu.Lock()
	defer w.s.packageMu.Unlock()
	old := append([]StoredPackage{}, w.s.packageBook.Items...)
	for n := range w.s.packageBook.Items {
		p := &w.s.packageBook.Items[n]
		if p.ID == id {
			if p.SourceRelease != "" && p.SourceRelease != m.Release {
				return errors.New("This saved package belongs to another release")
			}
			p.Source = "Wild Sanctum"
			p.SourceRelease = m.Release
			p.SourceURL = m.Page
			if p.Labels.Creator == "" {
				p.Labels.Creator = m.Creator
			}
			if e := w.s.savePackageBook(); e != nil {
				w.s.packageBook.Items = old
				return e
			}
			return nil
		}
	}
	return errors.New("The collected package could not be found")
}
func (w *Sanctum) setWorker(id string, j Job, kind string) {
	w.mu.Lock()
	if w.current == nil || w.current.ID != id {
		w.mu.Unlock()
		return
	}
	w.current.worker = j.ID
	w.wg.Add(1)
	w.mu.Unlock()
	go func() { defer w.wg.Done(); w.watch(id, j.ID, kind) }()
}
func (w *Sanctum) watch(id, worker, kind string) {
	t := time.NewTicker(80 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-w.done:
			return
		case <-t.C:
		}
		j, e := w.s.getJob(worker, false)
		if e != nil {
			w.fail(id, e)
			return
		}
		if j.Status == "running" {
			continue
		}
		if j.Status != "complete" {
			if j.Status == "cancelled" {
				w.failPhase(id, "cancelled", j.Error)
			} else {
				w.fail(id, errors.New(j.Error))
			}
			return
		}
		w.mu.Lock()
		cancelled := w.current != nil && w.current.ID == id && w.current.cancelWanted
		w.mu.Unlock()
		if cancelled && kind != "commit" && kind != "undo" {
			if session, ok := j.Result["session"].(*InstallSession); ok {
				_ = w.s.discardInstall(session.ID)
			}
			w.failPhase(id, "cancelled", "Installation cancelled. Collected downloads remain available in Install content.")
			return
		}
		if e = w.stageFinished(id, kind, j.Result); e != nil {
			w.fail(id, e)
		}
		return
	}
}
func (w *Sanctum) stageFinished(id, kind string, r map[string]any) error {
	w.mu.Lock()
	if w.current == nil || w.current.ID != id {
		w.mu.Unlock()
		return nil
	}
	c := w.current
	w.mu.Unlock()
	switch kind {
	case "download":
		if prior, ok := r["already"].(*SanctumJob); ok {
			w.mu.Lock()
			c.Paths = append([]string{}, prior.Paths...)
			c.Record = prior.Record
			c.Destinations = append([]SanctumDestination{}, prior.Destinations...)
			c.Already = true
			c.CanUndo = prior.CanUndo
			c.ItemID = prior.ItemID
			c.ItemKind = prior.ItemKind
			c.Reused = len(c.Destinations)
			w.mu.Unlock()
			w.finish(id, "complete", "Already up to date.")
			return nil
		}
		w.mu.Lock()
		c.storedIDs, _ = r["storedIDs"].([]string)
		c.mediaIDs, _ = r["mediaIDs"].([]string)
		c.mediaPaths, _ = r["mediaPaths"].(map[string]string)
		c.Phase = "prepare"
		c.Message = "Checking the files and destinations…"
		w.mu.Unlock()
		if c.Kind == "game" && c.Action == "store" {
			w.mu.Lock()
			c.Added = len(c.storedIDs)
			c.ItemKind = "packages"
			c.Library = ""
			w.mu.Unlock()
			w.clearCompletedDownloads(c.manifest)
			w.finish(id, "complete", "Saved to your Content Pile.")
			return nil
		}
		if c.Kind == "game" {
			j, e := w.s.startInstallPrepare(nil, "", c.storedIDs...)
			if e != nil {
				return e
			}
			w.setWorker(id, j, "game-prepare")
			return nil
		}
		l, e := w.mediaLibrary()
		if e != nil {
			return e
		}
		q := MediaImportRequest{IDs: c.mediaIDs, LibraryID: l.ID, Folder: sanctumFolderName(c.Title), Mode: "move", Policy: "keepboth", Labels: Meta{Creator: c.Creator, Project: c.Title}, webPaths: c.mediaPaths}
		j, e := w.s.startMediaImportPreview(q)
		if e != nil {
			return e
		}
		w.setWorker(id, j, "media-prepare")
		return nil
	case "game-prepare":
		session, ok := r["session"].(*InstallSession)
		if !ok {
			return errors.New("Installation preparation did not return a result")
		}
		warnings := []string{}
		updates := 0
		for _, p := range session.Packages {
			if p.Error != "" {
				return errors.New(p.Error)
			}
			warnings = append(warnings, p.Warnings...)
			updates += p.Updated
		}
		w.mu.Lock()
		c.session = session.ID
		c.Warnings = warnings
		c.Changed = updates
		w.mu.Unlock()
		if updates > 0 {
			w.mu.Lock()
			c.Phase = "update-review"
			c.Message = "Existing files need an update. Your current versions will be backed up."
			w.mu.Unlock()
			return nil
		}
		return w.planGame(id, false, false)
	case "game-plan":
		plan, _ := r["planID"].(string)
		w.s.mu.Lock()
		p, ok := w.s.plans[plan]
		w.s.mu.Unlock()
		if !ok || p.Install == nil {
			return errors.New("Installation review expired")
		}
		paths := []string{}
		for _, f := range append(append([]InstallFile{}, p.Install.Files...), p.Install.ReusedFiles...) {
			paths = append(paths, filepath.Join(p.Install.Root, filepath.FromSlash(f.Rel)))
		}
		w.mu.Lock()
		c.plan = plan
		c.Paths = paths
		c.Added = p.Install.Added
		c.Reused = p.Install.Reused
		c.Changed = p.Install.Updated
		c.Phase = "review"
		c.Message = "Your content is ready to install."
		quick := w.prefs.Quick && len(c.Warnings) == 0 && c.Changed == 0
		if p.Install.Updated > 0 && c.confirmedUpdate {
			quick = true
		}
		w.mu.Unlock()
		if quick {
			return w.commit(id)
		}
		return nil
	case "media-prepare":
		preview, ok := r["preview"].(MediaImportPreview)
		if !ok {
			return errors.New("Media preparation did not return a result")
		}
		paths := []string{}
		warnings := []string{}
		for _, row := range preview.Rows {
			if row.Skip != "" {
				warnings = append(warnings, row.Skip)
			}
			if row.Collision {
				warnings = append(warnings, "A matching filename will be kept with a numbered name.")
			}
			if row.Skip == "" {
				paths = append(paths, row.Destination)
			}
		}
		w.mu.Lock()
		c.mediaPreview = preview.ID
		c.Paths = paths
		c.Added = preview.Ready
		c.Warnings = warnings
		c.Phase = "review"
		c.Message = "Your media is ready to save."
		quick := w.prefs.Quick && len(warnings) == 0
		w.mu.Unlock()
		if quick {
			return w.commit(id)
		}
		return nil
	case "commit":
		record, _ := r["recordID"].(string)
		if record == "" {
			record, _ = r["undo"].(string)
		}
		if record == "" {
			return errors.New("The installer did not return a saved installation record")
		}
		w.mu.Lock()
		c.Record = record
		c.CanUndo = c.Added > 0 || c.Changed > 0
		w.mu.Unlock()
		w.captureReceipt(id, record)
		message := "Ready in Wild Life."
		if c.Kind == "media" {
			message = "Saved to your Media library."
		}
		w.clearCompletedDownloads(c.manifest)
		w.finish(id, "complete", message)
		return nil
	case "undo":
		w.mu.Lock()
		c.CanUndo = false
		for n := range w.history {
			if w.history[n].Record == c.Record {
				w.history[n].CanUndo = false
				w.history[n].Phase = "undone"
				w.history[n].Message = "The installation was undone."
			}
		}
		w.mu.Unlock()
		w.finish(id, "undone", "The installation was undone.")
		return nil
	}
	return nil
}
func (w *Sanctum) planGame(id string, update, confirm bool) error {
	w.mu.Lock()
	c := w.current
	if c == nil || c.ID != id {
		w.mu.Unlock()
		return errors.New("Choose the current installation")
	}
	sid := c.session
	c.Phase = "plan"
	c.Message = "Preparing your installation…"
	if confirm {
		c.confirmedUpdate = true
	}
	w.mu.Unlock()
	w.s.mu.Lock()
	session := w.s.installs[sid]
	w.s.mu.Unlock()
	if session == nil {
		return errors.New("The installation review expired. Retry the download")
	}
	choices := []InstallChoice{}
	policy := "add"
	if update {
		policy = "update"
	}
	for _, p := range session.Packages {
		choices = append(choices, InstallChoice{ID: p.ID, Folder: p.Folder, Policy: policy})
	}
	j, e := w.s.startInstallPlan(sid, choices)
	if e != nil {
		return e
	}
	w.setWorker(id, j, "game-plan")
	return nil
}
func (w *Sanctum) commit(id string) error {
	w.mu.Lock()
	c := w.current
	if c == nil || c.ID != id || (c.Phase != "review" && c.Phase != "game-running") {
		w.mu.Unlock()
		return errors.New("Review the prepared content first")
	}
	if c.cancelWanted {
		w.mu.Unlock()
		return errors.New("Installation cancelled before confirmation")
	}
	kind, plan, preview := c.Kind, c.plan, c.mediaPreview
	w.mu.Unlock()
	if kind == "game" && gameRunning() {
		w.mu.Lock()
		c.Phase = "game-running"
		c.Message = "Close Wild Life, then continue the installation."
		w.mu.Unlock()
		return nil
	}
	var j Job
	var e error
	if kind == "game" {
		j, e = w.s.startInstallCommit(plan)
	} else {
		j, e = w.s.startMediaImportCommit(preview)
	}
	if e != nil {
		return e
	}
	w.mu.Lock()
	c.Phase = "install"
	c.Message = "Installing your content…"
	if kind == "media" {
		c.Message = "Saving your media…"
	}
	w.mu.Unlock()
	w.setWorker(id, j, "commit")
	return nil
}
func (w *Sanctum) captureReceipt(id, record string) {
	b, e := os.ReadFile(filepath.Join(w.s.dir, "journal", filepath.Base(record)+".json"))
	if e != nil {
		return
	}
	var p Plan
	if json.Unmarshal(b, &p) != nil {
		return
	}
	dest := []SanctumDestination{}
	kind, item := "", ""
	if p.Install != nil {
		for _, f := range append(append([]InstallFile{}, p.Install.Files...), p.Install.ReusedFiles...) {
			dest = append(dest, SanctumDestination{filepath.Join(p.Install.Root, filepath.FromSlash(f.Rel)), f.Hash, f.Size})
		}
		if len(p.Install.Packages) > 0 {
			kind = p.Install.Packages[0].Kind
			item = p.Install.Packages[0].ItemID
		}
	}
	if p.MediaImport != nil {
		for _, st := range p.Steps {
			dest = append(dest, SanctumDestination{st.Dest, st.Hash, st.Size})
		}
		kind = "media"
		if len(p.Items) > 0 {
			item = p.Items[0]
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.current != nil && w.current.ID == id {
		w.current.Destinations = dest
		w.current.ItemKind = kind
		w.current.ItemID = item
	}
}
func (w *Sanctum) findCompleteReceipt(ctx context.Context, key, root string) *SanctumJob {
	w.mu.Lock()
	h := append([]SanctumJob{}, w.history...)
	w.mu.Unlock()
	for n := len(h) - 1; n >= 0; n-- {
		v := h[n]
		if v.Phase != "complete" || v.ManifestKey != key || v.Library != root || len(v.Destinations) == 0 {
			continue
		}
		okay := true
		for _, f := range v.Destinations {
			rel, e := filepath.Rel(root, f.Path)
			if e != nil {
				okay = false
				break
			}
			p, e := safe(root, filepath.ToSlash(rel))
			if e != nil {
				okay = false
				break
			}
			st, e := os.Lstat(p)
			if e != nil || !st.Mode().IsRegular() || st.Size() != f.Size {
				okay = false
				break
			}
			hash, e := fileHashContext(ctx, p, nil)
			if e != nil || hash != f.Hash {
				okay = false
				break
			}
		}
		if okay {
			return &v
		}
	}
	return nil
}
func (w *Sanctum) clearCompletedDownloads(m SanctumManifest) {
	for _, f := range m.Files {
		os.Remove(filepath.Join(w.s.dir, "sanctum-downloads", f.SHA256+".download"))
	}
}
func (w *Sanctum) finish(id, phase, message string) {
	w.mu.Lock()
	if w.current == nil || w.current.ID != id {
		w.mu.Unlock()
		return
	}
	c := w.current
	c.Phase = phase
	w.finishCollectionItemLocked(c, phase, message)
	c.Message = message
	c.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	entry := *c
	entry.request = SanctumRequest{}
	entry.manifest = SanctumManifest{}
	entry.worker = ""
	session, preview := c.session, c.mediaPreview
	w.scanPending = w.scanPending || c.resumeScan
	c.resumeScan = false
	for n := 0; n < len(w.history); n++ {
		if w.history[n].ID == id {
			w.history = append(w.history[:n], w.history[n+1:]...)
			break
		}
	}
	w.history = append(w.history, entry)
	if len(w.history) > 500 {
		w.history = w.history[len(w.history)-500:]
	}
	w.mu.Unlock()
	_ = w.saveHistory()
	if session != "" {
		_ = w.s.discardInstall(session)
	}
	if preview != "" {
		w.s.inboxMu.Lock()
		delete(w.s.mediaImports, preview)
		w.s.inboxMu.Unlock()
	}
}
func (w *Sanctum) saveHistory() error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	v := append([]SanctumJob{}, w.history...)
	w.mu.Unlock()
	return atomicJSON(filepath.Join(w.s.dir, "sanctum-history.json"), v)
}
func (w *Sanctum) fail(id string, e error) { w.failPhase(id, "failed", e.Error()) }
func (w *Sanctum) failPhase(id, phase, message string) {
	w.mu.Lock()
	if w.current != nil && w.current.ID == id {
		w.current.Error = message
	}
	w.mu.Unlock()
	w.finish(id, phase, message)
}
func (w *Sanctum) undoCurrent() error {
	w.mu.Lock()
	c := w.current
	if c == nil || !c.CanUndo || c.Record == "" {
		w.mu.Unlock()
		return errors.New("This installation has no new changes to undo")
	}
	id, record, kind := c.ID, c.Record, c.Kind
	w.mu.Unlock()
	w.s.mu.Lock()
	scan := w.s.scan.Running
	w.s.mu.Unlock()
	if scan {
		w.s.cancelScan()
	}
	var j Job
	var e error
	if kind == "game" {
		j, e = w.s.startInstallUndo(record)
	} else {
		j, e = w.s.startMediaImportUndo(record)
	}
	if e != nil {
		return e
	}
	w.mu.Lock()
	c.Phase = "undo"
	c.Message = "Undoing this installation…"
	c.resumeScan = scan
	w.mu.Unlock()
	w.setWorker(id, j, "undo")
	return nil
}
func (w *Sanctum) selectHistory(id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.current != nil && !sanctumFinalPhase(w.current.Phase) {
		return errors.New("Finish the current installation first")
	}
	for _, v := range w.history {
		if v.ID == id {
			copy := v
			w.current = &copy
			return nil
		}
	}
	return errors.New("This installation record is unavailable")
}
func (w *Sanctum) retry() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.current == nil || !sanctumFinalPhase(w.current.Phase) {
		return errors.New("Finish or cancel the current installation first")
	}
	if w.current.request.Release == "" {
		return errors.New("Open the content page and choose its WILMA button again")
	}
	if isCollectionRequest(w.current.request) {
		w.batch = nil
	} else if w.current.BatchID != "" && w.batch != nil && w.batch.ID == w.current.BatchID {
		w.batch.Items[w.current.BatchIndex].Status = "queued"
		w.batch.State = "running"
	}
	w.current.Phase = "setup"
	w.current.cancelWanted = false
	w.current.confirmedUpdate = false
	w.current.Error = ""
	w.current.Message = "Ready to retry the download."
	return nil
}
