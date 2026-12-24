package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed web/*
var web embed.FS

type Request struct {
	Hidden         *bool                `json:"hidden"`
	Generation     string               `json:"generation"`
	PackagePrefs   PackagePreferences   `json:"packagePrefs"`
	Checkup        PCCheckupOptions     `json:"checkup"`
	Tutorial       *bool                `json:"tutorial"`
	Rename         RenameProfile        `json:"rename"`
	Import         MediaImportRequest   `json:"import"`
	Moment         MediaMoment          `json:"moment"`
	Edit           MediaEditRequest     `json:"edit"`
	Values         []string             `json:"values"`
	MediaOptions   MediaAnalysisOptions `json:"mediaOptions"`
	Organizer      OrganizerProfile     `json:"organizer"`
	MediaLibrary   MediaLibrary         `json:"mediaLibrary"`
	Sounds         *SoundSettings       `json:"sounds"`
	Kind           string               `json:"kind"`
	Path           string               `json:"path"`
	ID             string               `json:"id"`
	IDs            []string             `json:"ids"`
	Action         string               `json:"action"`
	Name           string               `json:"name"`
	Folder         string               `json:"folder"`
	Prefix         string               `json:"prefix"`
	Meta           Meta                 `json:"meta"`
	Assets         bool                 `json:"assets"`
	Names          map[string]string    `json:"names"`
	Start          int                  `json:"start"`
	Data           string               `json:"data"`
	Choices        map[string]string    `json:"choices"`
	Paths          []string             `json:"paths"`
	InstallChoices []InstallChoice      `json:"installChoices"`
	Shortcuts      Shortcuts            `json:"shortcuts"`
	Index          int                  `json:"index"`
}

func reply(w http.ResponseWriter, v any, e error) {
	w.Header().Set("Content-Type", "application/json")
	if e != nil {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"error": e.Error()})
		return
	}
	json.NewEncoder(w).Encode(v)
}
func (s *Studio) serve() (string, *http.Server, error) {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return "", nil, e
	}
	origin := "http://" + ln.Addr().String()
	token := uid()
	mux := http.NewServeMux()
	s.variantRoutes(mux)
	s.workshopRoutes(mux)
	s.installRoutes(mux)
	s.packageRoutes(mux)
	s.inboxRoutes(mux)
	s.shortcutIconRoutes(mux)
	s.mediaEditorRoutes(mux)
	s.learningRoutes(mux)
	if s.sanctum != nil {
		s.sanctum.routes(mux)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; media-src 'self'; connect-src 'self'; frame-ancestors 'none'; object-src 'none'")
		if r.Host != ln.Addr().String() {
			http.Error(w, "Invalid host", 403)
			return
		}
		if r.URL.Path == "/" && r.URL.Query().Get("token") == token {
			http.SetCookie(w, &http.Cookie{Name: "wl-session", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			target := "/"
			if r.URL.Query().Get("view") == "quick" {
				target = "/quick-install.html"
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
		c, e := r.Cookie("wl-session")
		if e != nil || c.Value != token {
			http.Error(w, "Open this window from WILMA", 403)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("Origin") != origin {
			http.Error(w, "Invalid origin", 403)
			return
		}
		if r.URL.Path != "/api/update" && r.URL.Path != "/api/workshop" && r.Method != "GET" && r.Method != "HEAD" {
			if !s.updates.gate.TryRLock() {
				reply(w, nil, errors.New("An optimisation is running. Please let it finish"))
				return
			}
			defer s.updates.gate.RUnlock()
			if s.updates.pending.Load() {
				http.Error(w, "WILMA is restarting", 503)
				return
			}
		}
		mux.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" {
			p = "/index.html"
		}
		switch p {
		case "/guests.js", "/grim-1.webp", "/grim-2.webp", "/grim-3.webp", "/grim-4.webp", "/grim-5.webp", "/sally_coffee.webp", "/sally_cool.webp", "/sally_cozy_hoodie.webp", "/sally_hammer.webp", "/sally_peek_lurk.webp", "/sally_popcorn.webp", "/twilight.css", "/folders3.js", "/folders3.css", "/media3.js", "/media3.css", "/viewprefs.js", "/home3.css", "/library-emblem.webp", "/wlmm.webp", "/inspect.js", "/inspect.css", "/intake.js", "/intake.css", "/health.js", "/health.css", "/studio.css", "/studio.js", "/data2.js", "/activity.js", "/activity.css", "/optimise.css", "/workshop.js", "/companion.js", "/companion.css", "/wilma-hello.webp", "/wilma-good-job2.webp", "/sort.svg", "/crystal.svg", "/icons.svg", "/dm-sans-400.woff2", "/dm-sans-600.woff2", "/lora-600.woff2", "/tidy.js", "/tidy.css", "/sanctum.js", "/quick-install.html", "/quick-install.js", "/quick-install.css", "/qol.js", "/modding-thumbnail.png", "/learn-sandbox-menu.jpg", "/learn-select-mode.jpg", "/learning.js", "/pc-checkup.js", "/wilma-face.png", "/wilma-thinking-question.png", "/wilma-success-celebrate.png", "/wilma-pointing-left.png", "/wilma-pointing-playful.png", "/wilma-pointing-calm.png", "/lesson-characters.jpg", "/lesson-props.jpg", "/start.js", "/backups.js", "/scene-versions.js", "/section-backup.svg", "/tutorial.js", "/mascot.js", "/wilma-welcome.png", "/wilma-pointing.png", "/wilma-thinking.png", "/wilma-success.png", "/workspace.js", "/startup-recovery.js", "/file-delete.js", "/renamer.js", "/media-review.js", "/inbox.js", "/media-editor.js", "/labels.js", "/organizer.js", "/index.html", "/favicon.svg", "/sounds.js", "/wilma-avatar-v1.png", "/bell-notice.wav", "/bell-success.wav", "/bell-error.wav", "/app.js", "/management.js", "/installer.js", "/packages.js", "/shortcuts.js", "/section-packages.svg", "/style.css", "/licenses.txt",
			"/sanctum-logo.png", "/sanctum-sigil.png", "/wildlife-logo.png",
			"/section-dashboard.png", "/section-overview.png", "/section-collections.png", "/section-scenes.png",
			"/section-poses.png", "/section-assets.png", "/section-media.png", "/section-recovery.png":
		default:
			http.NotFound(w, r)
			return
		}
		b, e := web.ReadFile("web" + p)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		if p == "/index.html" {
			b = []byte(strings.ReplaceAll(string(b), "{{WILMA_VERSION}}", wilmaVersion))
		}
		switch filepath.Ext(p) {
		case ".html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case ".js":
			w.Header().Set("Content-Type", "text/javascript")
		case ".txt":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		case ".jpg":
			w.Header().Set("Content-Type", "image/jpeg")
		case ".png":
			w.Header().Set("Content-Type", "image/png")
		case ".woff2":
			w.Header().Set("Content-Type", "font/woff2")
		case ".webp":
			w.Header().Set("Content-Type", "image/webp")
		case ".wav":
			w.Header().Set("Content-Type", "audio/wav")
		case ".css":
			w.Header().Set("Content-Type", "text/css")
		}
		w.Write(b)
	})
	mux.HandleFunc("/api/status", s.status)
	mux.HandleFunc("/api/library-page", s.libraryPage)
	mux.HandleFunc("/api/creation", s.creationInfo)
	mux.HandleFunc("POST /api/public-release", s.portableRelease)
	mux.HandleFunc("/api/view-prefs", s.viewPrefs)
	mux.HandleFunc("/api/detect-library", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		reply(w, detectGameFolder(), nil)
	})
	mux.HandleFunc("/api/progress", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		reply(w, map[string]any{"running": s.scan.Running, "cancelled": s.scan.Cancelled, "progress": s.scan.Progress, "at": s.scan.At, "phase": s.scan.Phase, "elapsedMs": s.scan.ElapsedMS, "cachedImages": s.scan.CachedImages, "readImages": s.scan.ReadImages}, nil)
	})
	mux.HandleFunc("/api/contactsheet", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		var q Request
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 33<<20)).Decode(&q); e != nil {
			reply(w, nil, e)
			return
		}
		if er := s.mutationAllowed("contactsheet"); er != nil {
			reply(w, nil, er)
			return
		}
		p, e := s.saveContactSheet(q.Name, q.Data)
		reply(w, map[string]string{"path": p}, e)
	})
	mux.HandleFunc("/api/thumbnail", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		var q Request
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 15<<20)).Decode(&q); e != nil {
			reply(w, nil, e)
			return
		}
		if er := s.mutationAllowed("thumbnail"); er != nil {
			reply(w, nil, er)
			return
		}
		name, e := s.saveThumbnail(q.ID, q.Kind, q.Folder, q.Data)
		reply(w, map[string]string{"name": name}, e)
	})
	mux.HandleFunc("/api/file", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if expected := r.URL.Query().Get("at"); (expected != "" && expected != s.scan.At) || (!s.scan.Cancelled && (s.scanLibrary != s.config.Library || s.scanMedia != s.config.Media)) {
			s.mu.Unlock()
			http.Error(w, "That preview belongs to a previous library view", 409)
			return
		}
		id := r.URL.Query().Get("id")
		it, e := s.get(id)
		root := s.root(it.Kind)
		if r.URL.Query().Get("cover") == "1" {
			kind := r.URL.Query().Get("kind")
			folder := r.URL.Query().Get("folder")
			name := s.config.Covers[s.coverKey(kind, folder)]
			if !validThumb(name) {
				e = errors.New("Folder thumbnail unavailable")
			} else {
				it = Item{Path: "thumbnails/" + name}
				root = s.dir
				e = nil
			}
		} else if r.URL.Query().Get("preview") == "1" && !validThumb(it.Thumbnail) && validThumb(it.GeneratedPreview) {
			it.Preview = "media-previews/" + it.GeneratedPreview
			root = s.dir
		} else if r.URL.Query().Get("preview") == "1" && validThumb(it.Thumbnail) {
			it.Preview = "thumbnails/" + it.Thumbnail
			root = s.dir
		}
		s.mu.Unlock()
		if e != nil {
			http.Error(w, e.Error(), 404)
			return
		}
		rel := it.Path
		if r.URL.Query().Get("preview") == "1" {
			rel = it.Preview
		}
		if rel == "" {
			http.NotFound(w, r)
			return
		}
		p, e := safe(root, rel)
		if e != nil {
			http.Error(w, e.Error(), 403)
			return
		}
		if !imageExt(strings.ToLower(filepath.Ext(p))) && !videoExt(strings.ToLower(filepath.Ext(p))) {
			http.Error(w, "Preview format unavailable", 400)
			return
		}
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("/api/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		var q Request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
		if e := dec.Decode(&q); e != nil {
			reply(w, nil, e)
			return
		}
		var v any
		var err error
		if err = s.mutationAllowed(q.Action); err != nil {
			reply(w, nil, err)
			return
		}
		if q.Action == "foldermovepreview" || q.Action == "folderdeletepreview" || q.Action == "folderrenamepreview" || q.Action == "movepreview" || q.Action == "duplicatecleanup" || q.Action == "sceneversionmove" || q.Action == "deletepreview" {
			if q.Generation == "" {
				reply(w, nil, errors.New("Refresh and select files in the current library"))
				return
			}
		}
		if q.Generation != "" {
			s.mu.Lock()
			stale := q.Generation != s.scan.At
			s.mu.Unlock()
			if stale {
				reply(w, nil, errors.New("Library changed. Select the files again"))
				return
			}
		}
		if q.Action == "commit" || q.Action == "undo" || q.Action == "zipundo" || q.Action == "purgecommit" {
			defer func() {
				if err != nil {
					s.refreshStartupRecovery()
				}
			}()
		}
		switch q.Action {
		case "pcCheckup":
			v = checkPC(readPCHardware(), q.Checkup)
		case "openResource":
			err = openLearningResource(q.ID)
			v = map[string]bool{"ok": err == nil}
		case "backups":
			v, err = s.backups()
		case "zipundoreview":
			v, err = s.reviewZIPUndo(q.ID)
		case "backupverify":
			v, err = s.startVerifyBackup(q.ID)
		case "backuprestore":
			var backup string
			backup, err = s.backupPath(q.ID)
			if err == nil {
				v, err = s.importPlan(backup)
			}
		case "sceneversions":
			err = s.setSceneVersions(q.IDs, q.Name, q.Kind)
			v = map[string]bool{"ok": err == nil}
		case "sceneversionmove":
			if gameRunning() {
				err = errors.New("Close Wild Life before moving scenes")
			} else {
				v, err = s.startSceneVersionMove(q.IDs, q.Folder, q.Name, q.Choices)
			}
		case "openSupport":
			if q.Kind == "game" {
				err = openExternalURL("https://www.patreon.com/adeptussteve")
			} else if q.Kind == "sanctum" {
				err = openExternalURL("https://www.patreon.com/cw/ljqujd")
			} else {
				err = errors.New("Choose Wild Life RPG or LJQUJD")
			}
			v = map[string]bool{"ok": err == nil}
		case "startuprecovery":
			v, err = s.startStartupRecovery(q.ID)
		case "startupbrowse":
			err = s.startScan()
			v = map[string]bool{"ok": err == nil}
		case "renamesave":
			err = s.saveRenameProfile(q.Rename, q.Kind == "delete")
			v = map[string]bool{"ok": err == nil}
		case "renamepreview":
			v, err = s.startRenamePreview(q.Rename, q.IDs)
		case "renamecommit":
			v, err = s.startOrganizerCommit(q.ID)
		case "inboxfolder":
			err = s.setInboxFolder(q.Path, q.Assets)
			v = map[string]bool{"ok": err == nil}
		case "inboxdefault":
			var path string
			path, err = defaultDownloadsFolder()
			if err == nil {
				err = s.setInboxFolder(path, q.Assets)
			}
			v = map[string]string{"path": path}
		case "inboxpaths":
			v, err = s.startIncomingPaths(q.Paths)
		case "inboxqueue":
			v, err = s.queueIncomingFiles(q.Paths)
		case "inboxcollect":
			v, err = s.startInboxCollect(q.IDs)
		case "inboxforget":
			err = s.forgetIncoming(q.IDs, q.Assets)
			v = map[string]bool{"ok": err == nil}
		case "inboxreveal":
			var f IncomingFile
			f, err = s.resolveIncoming(q.ID)
			if err == nil {
				err = reveal(f.Path)
			}
			v = map[string]bool{"ok": err == nil}
		case "mediaimportpreview":
			v, err = s.startMediaImportPreview(q.Import)
		case "mediaimportcommit":
			v, err = s.startMediaImportCommit(q.ID)
		case "mediaimportundo":
			v, err = s.startMediaImportUndo(q.ID)
		case "mediamoment":
			v, err = s.setMediaMoment(q.ID, q.Moment, q.Kind == "delete")
		case "mediaeditinfo":
			v, err = s.mediaEditorInfo(r.Context(), q.ID)
		case "mediaexport":
			v, err = s.startMediaExport(q.Edit, false)
		case "mediapreview":
			v, err = s.startMediaExport(q.Edit, true)
		case "mediasavedreport":
			v, err = s.savedMediaVersions()
		case "labelcatalog":
			err = s.saveLabelCatalog(q.Kind, q.Values)
			v = map[string]bool{"ok": err == nil}
		case "medialibrary":
			err = s.setMediaLibrary(q.MediaLibrary, q.Kind)
			v = map[string]bool{"ok": err == nil}
		case "organizersave":
			err = s.saveOrganizer(q.Organizer, q.Kind == "delete")
			v = map[string]bool{"ok": err == nil}
		case "organizercommit":
			v, err = s.startOrganizerCommit(q.ID)
		case "organizerpreview":
			v, err = s.startOrganizer(q.Organizer, q.IDs)
		case "mediatools":
			v, err = s.startMediaTools()

		case "sounds":
			err = s.setSounds(q.Sounds)
			v = q.Sounds
		case "cardcolours":
			v, err = s.setCardColours(q.Hidden)
		case "guests":
			v, err = s.setGuestVisibility(q.Hidden)
		case "privacy":
			v, err = s.setPrivacy(q.Hidden)
		case "tutorial":
			v, err = s.setTutorial(q.Tutorial)
		case "packageinstall":
			v, err = s.startInstallPrepare(nil, "", q.IDs...)
		case "packagepreferences":
			err = s.setPackagePreferences(q.IDs, q.PackagePrefs)
			v = map[string]bool{"ok": err == nil}
		case "packagefolder":
			err = s.setPackageFolder(q.Path)
			v = map[string]bool{"ok": err == nil}
		case "packagereveal":
			err = s.revealStoredPackage(q.ID)
			v = map[string]bool{"ok": err == nil}
		case "packagemove":
			v, err = s.startPackageMove(q.IDs)
		case "packageremove":
			v, err = s.startPackageRemove(q.IDs, q.Assets)
		case "shortcuticon":
			v, err = s.fetchShortcutIcon(r.Context(), q.Kind, q.Index)
		case "installprepare":
			v, err = s.startInstallPrepare(q.Paths, q.ID)
		case "installpreview":
			v, err = s.startInstallPlan(q.ID, q.InstallChoices)
		case "installcommit":
			v, err = s.startInstallCommit(q.ID)
		case "installundoreview":
			v, err = s.installUndoTask(q.ID, true, "")
		case "installundo":
			if q.Name == "" {
				err = errors.New("Review installation Undo first")
			} else {
				v, err = s.installUndoTask(q.ID, false, q.Name)
			}
		case "installdiscard":
			err = s.discardInstall(q.ID)
			v = map[string]bool{"ok": err == nil}
		case "installhistory":
			v = s.installationHistory()
		case "installactive":
			v = s.activeInstall()
		case "saveshortcuts":
			err = s.setShortcuts(q.Shortcuts)
			v = map[string]bool{"ok": err == nil}
		case "openShortcut":
			err = s.openShortcut(q.Kind, q.Index)
			v = map[string]bool{"ok": err == nil}
		case "pickcompanion":
			var p string
			p, err = pickCompanion()
			v = map[string]string{"path": p}
		case "movepreview":
			if gameRunning() {
				err = errors.New("Close Wild Life before changing content")
			} else {
				v, err = s.startMovePreview(q.IDs, q.Folder, q.Choices)
			}
		case "foldermovepreview", "folderdeletepreview":
			if gameRunning() {
				err = errors.New("Close Wild Life before changing content")
			} else {
				action := "foldermove"
				if q.Action == "folderdeletepreview" {
					action = "foldertrash"
				}
				v, err = s.startFolderChange(q.Kind, q.Folder, q.Path, action)
			}
		case "folderrenamepreview":
			if gameRunning() {
				err = errors.New("Close Wild Life before changing content")
			} else {
				v, err = s.startFolderRename(q.Kind, q.Folder, q.Name)
			}
		case "startjob":
			v, err = s.startTaskOptions(q.Kind, q.Name, q.IDs, q.MediaOptions)
		case "job", "canceljob":
			v, err = s.getJob(q.ID, q.Action == "canceljob")
		case "usedby":
			v, err = s.usedBy(q.ID)
		case "compare":
			v, err = s.compare(q.IDs)
		case "sequence":
			err = s.sequence(q.IDs, q.Meta.Project, q.Meta.Chapter, q.Start)
			v = map[string]bool{"ok": err == nil}
		case "package":
			v, err = s.inspectPackage(q.ID)
		case "pickpackage":
			var p string
			p, err = pickPackage()
			v = map[string]string{"path": p}
		case "importpreview":
			v, err = s.importPlan(q.Path)
		case "audit":
			v, err = s.audit()
		case "pick":
			var p string
			p, err = pickFolder()
			v = map[string]string{"path": p}
		case "connect":
			err = s.connect(q.Kind, q.Path)
			if err == nil {
				err = s.startScan()
			}
			v = map[string]bool{"ok": err == nil}
		case "scan":
			if q.Kind == "media" {
				s.mu.Lock()
				if s.scan.Running || s.installBusy || s.config.Media == "" {
					err = errors.New("Connect Media and let the current work finish before refreshing")
				} else {
					s.beginScanLocked(s.config, true)
				}
				s.mu.Unlock()
			} else {
				err = s.startScan()
			}
			v = map[string]bool{"ok": err == nil}
		case "cancelscan":
			v = map[string]bool{"ok": true, "cancelled": s.cancelScan()}
		case "bulkmetadata":
			s.mu.Lock()
			oldCatalog := s.config.LabelCatalog
			if len(q.IDs) == 0 || len(q.IDs) > 10000 {
				err = errors.New("Label 1 to 10,000 items at a time")
			} else if s.scan.Running {
				err = errors.New("Scan in progress")
			} else {
				old := map[string]Meta{}
				for k, v := range s.config.Metadata {
					old[k] = v
				}
				for _, id := range q.IDs {
					it, e := s.get(id)
					if e != nil {
						err = e
						break
					}
					key := s.metaKey(it.Kind, id)
					m := s.config.Metadata[key]
					tags := []string{}
					seen := map[string]bool{}
					for _, tag := range strings.Split(m.Tags+","+q.Meta.Tags, ",") {
						tag = strings.TrimSpace(tag)
						if tag != "" && !seen[strings.ToLower(tag)] {
							tags = append(tags, tag)
							seen[strings.ToLower(tag)] = true
						}
					}
					m.Tags = strings.Join(tags, ", ")
					mergeClassification(&m, q.Meta, true)
					if q.Meta.Project != "" {
						m.Project = q.Meta.Project
					}
					s.config.Metadata[key] = m
				}
				if err == nil {
					s.rememberLabels(q.Meta)
					err = s.save()
				}
				if err != nil {
					s.config.Metadata = old
					s.config.LabelCatalog = oldCatalog
				} else {
					for i := range s.scan.Items {
						it := &s.scan.Items[i]
						it.Meta = s.config.Metadata[s.metaKey(it.Kind, it.ID)]
					}
				}
			}
			s.mu.Unlock()
			v = map[string]bool{"ok": err == nil}
		case "metadata":
			s.mu.Lock()
			oldCatalog := s.config.LabelCatalog
			it, e := s.get(q.ID)
			if q.Generation != "" && (q.Generation != s.scan.At || s.scan.Running || s.scan.Cancelled || s.scanLibrary != s.config.Library) {
				e = errCreationChanged
			}
			if e != nil {
				err = e
			} else {
				key := s.metaKey(it.Kind, q.ID)
				old := s.config.Metadata[key]
				q.Meta.Thumbnail = old.Thumbnail
				q.Meta.Moments = old.Moments
				q.Meta.Origin = old.Origin
				q.Meta.VersionGroup = old.VersionGroup
				q.Meta.VersionName = old.VersionName
				q.Meta.VersionSeparate = old.VersionSeparate
				s.config.Metadata[key] = q.Meta
				s.rememberLabels(q.Meta)
				err = s.save()
				if err != nil {
					s.config.Metadata[key] = old
					s.config.LabelCatalog = oldCatalog
				} else {
					for i := range s.scan.Items {
						if s.scan.Items[i].ID == q.ID {
							s.scan.Items[i].Meta = q.Meta
						}
					}
				}
			}
			s.mu.Unlock()
			v = map[string]bool{"ok": err == nil}
		case "inspect":
			v, err = s.inspect(q.ID)
		case "rename", "batchrename", "move", "duplicate", "trash":
			if gameRunning() {
				err = errors.New("Close Wild Life before changing content")
			} else {
				if q.Action == "batchrename" {
					v, err = s.planNames("rename", q.IDs, "", "", "", q.Names)
				} else {
					v, err = s.plan(q.Action, q.IDs, q.Name, q.Folder, q.Prefix)
				}
			}
		case "commit":
			if gameRunning() {
				err = errors.New("Close Wild Life before changing content")
			} else {
				var p Plan
				p, err = s.commitReviewed(q.ID)
				v = p
				if err == nil && p.Action != "move" && p.FolderMove == nil && p.Deletion == nil {
					err = s.startScan()
				}
			}
		case "history":
			// History reads immutable, atomically replaced records. Never hold the scanner mutex over disk I/O.
			v = s.history()
		case "undo", "zipundo":
			if gameRunning() {
				err = errors.New("Close Wild Life before restoring content")
			} else {
				s.mu.Lock()
				before := s.scan.At
				s.mu.Unlock()
				if q.Action == "zipundo" {
					if q.Name == "" {
						err = errors.New("Review ZIP Undo first")
					} else {
						err = s.undoWithZIPReview(q.ID, q.Name)
					}
				} else {
					err = s.undo(q.ID)
				}
				if err == nil {
					s.mu.Lock()
					changed := s.scan.At != before || s.scan.Running
					s.mu.Unlock()
					if !changed {
						err = s.startScan()
					}
				}
			}
			v = map[string]bool{"ok": err == nil}
		case "mkdir", "mkdirs":
			names := []string{q.Name}
			if q.Action == "mkdirs" {
				names = q.IDs
			}
			v, err = s.createFolders(q.Kind, q.Folder, names)
		case "duplicatecleanup":
			if gameRunning() {
				err = errors.New("Close Wild Life before removing duplicates")
			} else {
				v, err = s.duplicateCleanup(q.IDs, q.Names, q.Choices)
			}
		case "deletepermanent":
			if gameRunning() {
				err = errors.New("Close Wild Life before deleting content")
			} else {
				v, err = s.permanentPlan(q.IDs)
			}
		case "deletepreview":
			v, err = s.startDeletePreview(q.IDs)
		case "deleteapply":
			v, err = s.startDeleteCommit(q.ID)
		case "deleterestore":
			v, err = s.startDeletionRestore(q.ID)
		case "purgepreview":
			v, err = s.purgePreview(q.IDs)
		case "purgecommit":
			v, err = s.purgeCommit(q.ID)
		case "clearthumbnail":
			err = s.clearThumbnail(q.ID, q.Kind, q.Folder)
			v = map[string]bool{"ok": err == nil}
		case "duplicates":
			v, err = s.duplicates()
		case "export":
			var p string
			p, err = s.export(q.IDs, q.Assets)
			v = map[string]string{"path": p}
		case "assetfolder":
			s.mu.Lock()
			it, e := s.get(q.ID)
			var path string
			if e != nil || it.Kind != "assets" {
				err = errors.New("Choose an indexed asset")
			} else {
				parts := strings.Split(it.Path, "/")
				rel := "CustomAssets"
				if len(parts) > 2 {
					rel += "/" + parts[1]
				}
				path, err = folderLocation(s.config.Library, rel)
			}
			s.mu.Unlock()
			if err == nil {
				err = reveal(path)
			}
			v = map[string]bool{"ok": err == nil}
		case "reveal":
			s.mu.Lock()
			var p string
			if strings.HasPrefix(q.ID, "folder-recovery:") {
				rid := strings.TrimPrefix(q.ID, "folder-recovery:")
				err = errors.New("Folder recovery is unavailable")
				for _, row := range s.history() {
					if row.ID == rid && row.Action == "foldertrash" && row.FolderMove != nil && row.FolderMove.To == ".wlstudio-recovery/folders/"+row.ID {
						p, err = folderLocation(row.FolderMove.Root, row.FolderMove.To)
						break
					}
				}
			} else if q.ID == "upgrade-backups" {
				p = filepath.Join(s.dir, "UpgradeBackups")
				err = os.MkdirAll(p, 0700)
			} else if q.ID == "exports" {
				p = filepath.Join(s.dir, "exports")
				os.MkdirAll(p, 0700)
			} else if q.ID == "updates" {
				p = filepath.Join(s.dir, "Updates")
			} else if q.ID == "reports" {
				p = s.dir
			} else if q.ID == "recovery" {
				p = filepath.Join(s.dir, "recovery")
				os.MkdirAll(p, 0700)
			} else {
				it, e := s.get(q.ID)
				if e != nil {
					err = e
				} else {
					p, err = safe(s.root(it.Kind), it.Path)
				}
			}
			s.mu.Unlock()
			if err == nil {
				err = reveal(p)
			}
			v = map[string]bool{"ok": err == nil}
		case "report":
			s.mu.Lock()
			p := filepath.Join(s.dir, "library-report-"+time.Now().Format("20060102-150405")+".json")
			err = atomicJSON(p, s.scan)
			s.mu.Unlock()
			v = map[string]string{"path": p}
		default:
			err = errors.New("Unknown action")
		}
		reply(w, v, err)
	})
	go func() {
		if e := srv.Serve(ln); e != nil && e != http.ErrServerClosed {
			log.Print(e)
		}
	}()
	return origin + "/?token=" + token, srv, nil
}
func (s *Studio) metaKey(kind, id string) string { return strings.ToLower(s.root(kind)) + "|" + id }
func main() {
	raw := ""
	unregister := len(os.Args) == 2 && os.Args[1] == "--unregister-website"
	if len(os.Args) > 1 && !unregister {
		if len(os.Args) != 3 || os.Args[1] != "--website" || os.Args[2] == "" {
			fatal(errors.New("Launch WILMA directly or use a Wild Sanctum link"))
			return
		}
		raw = os.Args[2]
		if _, e := parseSanctumURI(raw); e != nil {
			fatal(e)
			return
		}
	}
	data, e := os.UserConfigDir()
	if e != nil {
		fatal(e)
		return
	}
	dir := filepath.Join(data, "WILMA-2")
	if runtime.GOOS != "windows" && os.Getenv("WL_STUDIO_HEADLESS") == "1" && os.Getenv("WL_STUDIO_DATA") != "" {
		dir = os.Getenv("WL_STUDIO_DATA")
	}
	release, e := acquireInstance(dir)
	if e != nil {
		if unregister {
			fatal(errors.New("Close WILMA before disabling website links"))
			return
		}
		if err := forwardSanctum(dir, raw); err != nil {
			fatal(err)
		}
		return
	}
	defer release()
	if runtime.GOOS == "windows" {
		releaseStable, err := acquireInstance(filepath.Join(data, "WildLifeContentStudio"))
		if err != nil {
			fatal(err)
			return
		}
		defer releaseStable()
	}
	if err := os.Setenv("WL_STUDIO_DATA", dir); err != nil {
		fatal(err)
		return
	}
	if unregister {
		var err error
		var preferences SanctumPreferences
		path := filepath.Join(dir, "sanctum-preferences.json")
		if data, readErr := os.ReadFile(path); readErr == nil {
			if err = json.Unmarshal(data, &preferences); err != nil {
				fatal(err)
				return
			}
		} else if !os.IsNotExist(readErr) {
			fatal(readErr)
			return
		}
		preferences.Enabled = false
		if err = atomicJSON(path, preferences); err == nil {
			err = unregisterSanctumProtocol()
		}
		if err != nil {
			fatal(err)
		}
		return
	}

	if e = os.MkdirAll(dir, 0700); e != nil {
		fatal(e)
		return
	}
	logfile, e := os.OpenFile(filepath.Join(dir, "app.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e == nil {
		defer logfile.Close()
		log.SetOutput(logfile)
	}
	log.Printf("Starting WILMA %s; loading saved profile", wilmaVersion)
	s, e := newStudio(dir, true)
	if e != nil {
		log.Print("Startup failed: ", e)
		fatal(e)
		return
	}
	website, websiteErr := newSanctum(s)
	if websiteErr != nil {
		log.Print("Website connection unavailable: ", websiteErr)
	} else {
		s.sanctum = website
		defer website.close()
	}
	if raw != "" {
		if website == nil {
			fatal(errors.New("Could not start the website connection. Open WILMA normally and try again"))
			return
		}
		request, _ := parseSanctumURI(raw)
		if e = website.offer(request); e != nil {
			fatal(e)
			return
		}
		sanctumQuickRequested.Store(true)
	}
	log.Printf("Profile loaded; %d interrupted operations awaiting review", len(s.startupRecovery))
	url, srv, e := s.serve()
	if e != nil {
		fatal(e)
		return
	}
	defer srv.Close()
	if raw != "" {
		url += "&view=quick"
	}
	if raw == "" && len(s.startupRecovery) == 0 && (s.config.Library != "" || s.config.Media != "") {
		s.startScan()
	}

	if os.Getenv("WL_STUDIO_HEADLESS") == "1" {
		fmt.Println(url)
		select {}
	}
	runWindow(url, dir)
}
