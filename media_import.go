package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type MediaImportRequest struct {
	webPaths  map[string]string
	IDs       []string `json:"ids"`
	LibraryID string   `json:"libraryId"`
	Folder    string   `json:"folder"`
	PresetID  string   `json:"presetId"`
	Mode      string   `json:"mode"`
	Policy    string   `json:"policy"`
	Labels    Meta     `json:"labels"`
}
type MediaImportRow struct {
	sourceInfo  os.FileInfo
	File        IncomingFile `json:"file"`
	Destination string       `json:"destination"`
	Relative    string       `json:"relative"`
	Collision   bool         `json:"collision"`
	Skip        string       `json:"skip,omitempty"`
	Meta        Meta         `json:"meta"`
	Details     MediaDetails `json:"-"`
}
type MediaImportPreview struct {
	generation string
	ID         string             `json:"id"`
	Request    MediaImportRequest `json:"request"`
	Library    MediaLibrary       `json:"library"`
	Rows       []MediaImportRow   `json:"rows"`
	Bytes      int64              `json:"bytes"`
	Ready      int                `json:"ready"`
	Skipped    int                `json:"skipped"`
	Created    time.Time          `json:"created"`
}
type MediaImportChange struct {
	Mode string `json:"mode"`
	Root string `json:"root"`
}

func validateImportLabels(m Meta) error {
	if m.Moments != "" || m.Origin != "" || m.Thumbnail != "" || m.Order != 0 || m.Favorite || len(m.Notes) > 4000 {
		return errors.New("Choose labels for this import; private editor fields cannot be imported")
	}
	for _, v := range []string{m.Creator, m.Category, m.Subcategory, m.Theme, m.Status, m.Project, m.Chapter, m.Checkpoint} {
		if len(v) > 240 || strings.ContainsAny(v, "\x00\r\n") {
			return errors.New("Keep each label on one line and under 240 bytes")
		}
	}
	if len(m.Tags) > 2000 {
		return errors.New("Keep other labels under 2,000 characters")
	}
	return nil
}
func importMissingLabel(it Item, p OrganizerProfile, m Meta) string {
	values := map[string]string{"creator": m.Creator, "category": m.Category, "subcategory": m.Subcategory, "theme": m.Theme, "status": m.Status, "project": m.Project}
	for _, layer := range p.Layers {
		if value, ok := values[layer]; ok && strings.TrimSpace(value) == "" {
			return "Needs a " + layer + " label for this template"
		}
		if (layer == "resolution" || layer == "orientation") && (it.Width <= 0 || it.Height <= 0) {
			return "Dimensions could not be read. Enable video tools or choose another template"
		}
	}
	return ""
}
func importKey(root, rel string) string { return strings.ToLower(root) + "|" + itemID("media", rel) }
func (s *Studio) importLibrary(id string) (MediaLibrary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.config.MediaLibraries {
		if l.ID == id {
			return l, nil
		}
	}
	return MediaLibrary{}, errors.New("Connect and choose a Media library first")
}
func (s *Studio) startMediaImportPreview(q MediaImportRequest) (Job, error) {
	if len(q.IDs) == 0 {
		return Job{}, errors.New("Choose at least one incoming media file")
	}
	if q.Mode != "copy" && q.Mode != "move" {
		return Job{}, errors.New("Choose Move or Copy")
	}
	if q.Policy != "keepboth" && q.Policy != "skip" {
		return Job{}, errors.New("Choose Keep both or Skip matching names")
	}
	if e := validateImportLabels(q.Labels); e != nil {
		return Job{}, e
	}
	check := OrganizerProfile{Name: "Incoming media", Kind: "media", Destination: q.Folder, Layers: []string{"type"}}
	if e := validateOrganizer(check); e != nil {
		return Job{}, e
	}
	library, e := s.importLibrary(q.LibraryID)
	if e != nil {
		return Job{}, e
	}
	var preset OrganizerProfile
	if q.PresetID != "" {
		s.mu.Lock()
		for _, p := range s.config.Organizers {
			if p.ID == q.PresetID && p.Kind == "media" {
				preset = p
				break
			}
		}
		s.mu.Unlock()
		if preset.ID == "" {
			return Job{}, errors.New("This sorting template is no longer available")
		}
		preset.Source = ""
		preset.Destination = q.Folder
		if e = validateOrganizer(preset); e != nil {
			return Job{}, e
		}
	}
	return s.backgroundTask("mediaimportpreview", "Checking incoming files and destinations", 0, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		preview := MediaImportPreview{ID: uid(), Request: q, Library: library, Rows: []MediaImportRow{}, Created: time.Now()}
		s.mu.Lock()
		preview.generation = s.scan.At
		s.mu.Unlock()
		if p, e := canonicalFolder(library.Path); e != nil || !strings.EqualFold(p, library.Path) {
			return nil, errors.New("The destination library is unavailable or changed. Reconnect it first")
		}
		seen, occupied := map[string]bool{}, map[string]bool{}
		for i, id := range q.IDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			if e := progress(i, len(q.IDs), "Checking "+fmt.Sprint(i+1)+" / "+fmt.Sprint(len(q.IDs))+" · no video sampling or file hashing"); e != nil {
				return nil, e
			}
			f, e := s.resolveIncoming(id)
			if e != nil {
				return nil, e
			}
			if f.Kind == "package" {
				return nil, errors.New("Choose images and videos for Add to Media")
			}
			info, statErr := incomingSnapshot(f.Path)
			if statErr != nil || !info.Mode().IsRegular() || info.Size() != f.Size || info.ModTime().UnixNano() != f.Stamp {
				return nil, errors.New("An incoming file was replaced. Review again")
			}
			row := MediaImportRow{File: f, Meta: q.Labels, sourceInfo: info}
			it := Item{Name: strings.TrimSuffix(f.Name, filepath.Ext(f.Name)), Path: f.Name, Folder: filepath.Base(filepath.Dir(f.Path)), Ext: strings.ToLower(filepath.Ext(f.Name)), Meta: q.Labels}
			if imageExt(it.Ext) {
				if st, e := os.Stat(f.Path); e == nil {
					d := readImageDimensions(f.Path, st)
					it.Width, it.Height = d.Width, d.Height
					row.Details = MediaDetails{Size: f.Size, Modified: f.Stamp, Width: d.Width, Height: d.Height}
				}
			} else {
				needDimensions := false
				for _, layer := range preset.Layers {
					if layer == "resolution" || layer == "orientation" {
						needDimensions = true
					}
				}
				if needDimensions {
					_ = progress(i, len(q.IDs), "Reading dimensions for "+f.Name+" · no preview or similarity analysis")
					if d, e := probeMedia(ctx, s.dir, f.Path); e == nil {
						row.Details = d
						it.Width, it.Height = d.Width, d.Height
					}
				}
			}
			dir, name := q.Folder, f.Name
			if rel := q.webPaths[id]; rel != "" {
				if _, e := installEntryPath(rel); e != nil {
					return nil, e
				}
				dir, name = filepath.Dir(filepath.FromSlash(rel)), filepath.Base(filepath.FromSlash(rel))
				row.Meta.Order = i + 1
			}
			if preset.ID != "" {
				row.Meta = organizerMeta(it, preset)
				row.Skip = importMissingLabel(it, preset, row.Meta)
				dir = organizerDestination(it, preset, row.Meta)
				if preset.Rename == "creator-original" && row.Meta.Creator != "" {
					name = folderPart(row.Meta.Creator, "") + " - " + name
				}
			}
			if validName(name) != nil {
				row.Skip = "Rename this file to a valid Windows filename before importing"
			}
			for n := 1; n <= 10000 && row.Skip == ""; n++ {
				candidate := name
				if n > 1 {
					candidate = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, filepath.Ext(name)), n, filepath.Ext(name))
				}
				if validName(candidate) != nil || len(candidate) > 240 {
					row.Skip = "Rename this file to a shorter Windows filename before importing"
					break
				}
				rel := filepath.ToSlash(filepath.Join(dir, candidate))
				dest, exists, e := installExisting(library.Path, rel)
				if e != nil {
					return nil, e
				}
				s.mu.Lock()
				_, metadataExists := s.config.Metadata[importKey(library.Path, rel)]
				s.mu.Unlock()
				if exists || occupied[strings.ToLower(dest)] || metadataExists {
					row.Collision = true
					if q.Policy == "skip" {
						row.Skip = "A file or saved record already uses this name"
						break
					}
					if n == 10000 {
						return nil, errors.New("Choose another destination or rename these files")
					}
					continue
				}
				row.Relative, row.Destination = rel, dest
				occupied[strings.ToLower(dest)] = true
				break
			}
			if row.Skip != "" {
				preview.Skipped++
			} else {
				preview.Ready++
				preview.Bytes += f.Size
			}
			preview.Rows = append(preview.Rows, row)
		}
		s.inboxMu.Lock()
		if len(s.mediaImports) > 10 {
			s.mediaImports = map[string]MediaImportPreview{}
		}
		s.mediaImports[preview.ID] = preview
		s.inboxMu.Unlock()
		return map[string]any{"preview": preview}, nil
	})
}
func (s *Studio) startMediaImportCommit(id string) (Job, error) {
	s.inboxMu.Lock()
	preview, ok := s.mediaImports[id]
	s.inboxMu.Unlock()
	if !ok || time.Since(preview.Created) > time.Hour {
		return Job{}, errors.New("Prepare the media import review again")
	}
	if preview.Ready == 0 {
		return Job{}, errors.New("No files are ready to import. Add missing labels or change the template")
	}
	return s.backgroundTask("mediaimport", "Adding the reviewed media files", 0, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		s.mu.Lock()
		if s.scan.Running || s.installBusy || s.scan.At != preview.generation || len(s.startupRecovery) > 0 {
			s.mu.Unlock()
			return nil, errors.New("Finish the library check or active file operation first. Your incoming files are still queued")
		}
		s.installBusy = true
		s.mu.Unlock()
		defer func() { s.mu.Lock(); s.installBusy = false; s.mu.Unlock() }()
		library, e := s.importLibrary(preview.Library.ID)
		if e != nil || library.Path != preview.Library.Path {
			return nil, errors.New("The destination library changed. Review this import again")
		}
		root, e := canonicalFolder(library.Path)
		if e != nil || !strings.EqualFold(root, library.Path) {
			return nil, errors.New("The destination library is unavailable or changed")
		}
		rows := []MediaImportRow{}
		for _, row := range preview.Rows {
			if row.Skip != "" {
				continue
			}
			f, e := s.resolveIncoming(row.File.ID)
			if e != nil || f.Path != row.File.Path || f.Size != row.File.Size || f.Stamp != row.File.Stamp {
				return nil, errors.New("An incoming file changed after review. Refresh and review again")
			}
			if row.sourceInfo == nil || !sameVersion(f.Path, row.sourceInfo) {
				return nil, errors.New("An incoming file was replaced after review. Refresh and review again")
			}
			if _, e = safe(root, row.Relative); e != nil {
				return nil, e
			}
			if existsFold(row.Destination) {
				return nil, errors.New("A destination appeared after review. Review again to keep both safely")
			}
			s.mu.Lock()
			_, occupied := s.config.Metadata[importKey(root, row.Relative)]
			s.mu.Unlock()
			if occupied {
				return nil, errors.New("Destination labels changed after review. Review again")
			}
			rows = append(rows, row)
		}
		s.inboxMu.Lock()
		delete(s.mediaImports, id)
		s.inboxMu.Unlock()
		p := Plan{ID: uid(), Action: "mediaimport", Status: "applying", At: time.Now().UTC().Format(time.RFC3339Nano), Items: []string{}, Steps: []Step{}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}, MediaImport: &MediaImportChange{Mode: preview.Request.Mode, Root: root}}
		// Build the whole verified intent first. Recovery can now reason about
		// any prefix of staged files, even if a move is the only surviving copy.
		for i, row := range rows {
			if er := progress(i, len(rows), "Verifying "+row.File.Name); er != nil {
				return nil, er
			}
			st := Step{Source: row.File.Path, SourceRoot: filepath.Dir(row.File.Path), Dest: row.Destination, DestRoot: root, Size: row.File.Size, Modified: row.File.Stamp}
			if er := checkStep(st); er != nil {
				return nil, er
			}
			st.ImportStage = filepath.Join(filepath.Dir(st.Dest), ".wlstudio-incoming-"+p.ID+fmt.Sprintf("-%d.part", i))
			if _, er := os.Lstat(st.ImportStage); !os.IsNotExist(er) {
				return nil, errors.New("An incoming staging path is already occupied")
			}
			st.Hash, e = hashContextProgress(ctx, st.Source, func(n int64) error {
				return progress(i, len(rows), fmt.Sprintf("Verifying %s · %.1f / %.1f MB", row.File.Name, float64(n)/(1<<20), float64(st.Size)/(1<<20)))
			})
			if e != nil {
				return nil, e
			}
			if e = unchangedIncoming(row.File); e != nil {
				return nil, e
			}
			p.Steps = append(p.Steps, st)
			p.Items = append(p.Items, itemID("media", row.Relative))
			p.MetaAfter[importKey(root, row.Relative)] = row.Meta
		}
		if e = s.journal(p); e != nil {
			return nil, e
		}
		movedByRename := make([]bool, len(rows))
		fail := func(cause error) (map[string]any, error) {
			if er := rollbackMediaImport(p); er != nil {
				p.Status = "recovery required"
				p.Error = er.Error()
				cause = fmt.Errorf("Import stopped; recovery needs review: %s", er.Error())
			} else {
				p.Status = "rolled back"
				p.Error = cause.Error()
				s.mu.Lock()
				for k, v := range p.MetaAfter {
					if s.config.Metadata[k] == v {
						delete(s.config.Metadata, k)
					}
				}
				_ = s.save()
				s.mu.Unlock()
			}
			_ = s.journal(p)
			return nil, cause
		}
		for i, row := range rows {
			if e = progress(i, len(rows), "Preparing "+row.File.Name); e != nil {
				return fail(e)
			}
			st := p.Steps[i]
			if !sameVersion(st.Source, row.sourceInfo) {
				return fail(errors.New("Source identity changed while staging. Both versions retained"))
			}
			if e = unchangedIncoming(row.File); e != nil {
				return fail(e)
			}
			if e = checkStep(st); e != nil {
				return fail(e)
			}
			if e = os.MkdirAll(filepath.Dir(st.Dest), 0700); e != nil {
				return fail(e)
			}
			byteProgress := func(n int64) error {
				return progress(i, len(rows), fmt.Sprintf("%s · %.1f / %.1f MB", row.File.Name, float64(n)/(1<<20), float64(st.Size)/(1<<20)))
			}
			moved := false
			if e = ctx.Err(); e != nil {
				return fail(e)
			}
			if preview.Request.Mode == "move" {
				moved = renameDirectoryNoReplace(st.Source, st.ImportStage) == nil
			}
			if !moved {
				stagePath := st.ImportStage
				f, e := os.Open(st.Source)
				if e != nil {
					return fail(e)
				}
				hash, n, e := writeInstallStream(ctx, f, stagePath, st.Size+1, byteProgress)
				f.Close()
				if e != nil || n != st.Size {
					if e == nil {
						e = errors.New("The source changed while copying")
					}
					return fail(e)
				}
				if e = unchangedIncoming(row.File); e != nil {
					return fail(e)
				}
				if st.Hash != "" && hash != st.Hash {
					return fail(errors.New("The source changed while copying"))
				}
				st.Hash = hash
				stamp := time.Unix(0, st.Modified)
				if e = os.Chtimes(stagePath, stamp, stamp); e != nil {
					return fail(e)
				}
			}
			if _, er := verifyVersion(st.ImportStage, st.Hash); er != nil {
				return fail(er)
			}
			movedByRename[i] = moved
		}
		// One durable publication barrier. Until this succeeds no final
		// destination has been created and no cross-volume source removed.
		for i := range p.Steps {
			p.Steps[i].ImportPrepared = true
		}
		if e = s.journal(p); e != nil {
			for i := range p.Steps {
				p.Steps[i].ImportPrepared = false
			}
			return fail(e)
		}
		for i, row := range rows {
			st := p.Steps[i]
			moved := movedByRename[i]
			if e = progress(i, len(rows), "Adding "+row.File.Name); e != nil {
				return fail(e)
			}
			if e = ctx.Err(); e != nil {
				return fail(e)
			}
			if e = checkStep(st); e != nil {
				return fail(e)
			}
			if _, er := verifyVersion(st.ImportStage, st.Hash); er != nil {
				return fail(er)
			}
			if existsFold(st.Dest) {
				return fail(errors.New("Destination appeared while staging. Both versions kept"))
			}
			if e = renameDirectoryNoReplace(st.ImportStage, st.Dest); e != nil {
				return fail(e)
			}
			if _, er := verifyVersion(st.Dest, st.Hash); er != nil {
				return fail(er)
			}
			if preview.Request.Mode == "move" && !moved {
				if !sameVersion(st.Source, row.sourceInfo) {
					return fail(errors.New("Incoming source changed. Check both versions"))
				}
				if e = unchangedIncoming(row.File); e != nil {
					return fail(e)
				}
				if e = removeWithSurvivor(st.Source, st.Dest, st.Hash); e != nil {
					return fail(e)
				}
			}
		}
		if e = ctx.Err(); e != nil {
			return fail(e)
		}
		s.mu.Lock()
		newLabels := map[Meta]bool{}
		if e = s.connectedPlan(p); e != nil {
			s.mu.Unlock()
			return fail(e)
		}
		for k, m := range p.MetaAfter {
			s.config.Metadata[k] = m
			newLabels[m] = true
		}
		for m := range newLabels {
			s.rememberLabels(m)
		}
		e = s.save()
		s.mu.Unlock()
		if e != nil {
			return fail(e)
		}
		p.Status = "complete"
		if e = s.journal(p); e != nil {
			return fail(e)
		}
		warnings := []string{}
		s.mu.Lock()
		for _, row := range rows {
			info, er := os.Stat(row.Destination)
			if er != nil {
				warnings = append(warnings, er.Error())
				continue
			}
			d := row.Details
			d.Size, d.Modified = info.Size(), info.ModTime().UnixNano()
			if d.Width > 0 {
				s.mediaCache[row.Destination] = d
			}
			if s.config.Media == root {
				it := Item{ID: itemID("media", row.Relative), Kind: "media", Path: row.Relative, Folder: filepath.ToSlash(filepath.Dir(row.Relative)), Name: strings.TrimSuffix(filepath.Base(row.Relative), filepath.Ext(row.Relative)), Ext: strings.ToLower(filepath.Ext(row.Relative)), Size: info.Size(), Modified: info.ModTime().UnixMilli(), Meta: row.Meta}
				if it.Folder == "." {
					it.Folder = ""
				}
				if imageExt(it.Ext) {
					it.Preview = it.Path
				}
				applyMediaDetails(&it, d)
				s.appendEditedItem(it)
			}
		}
		s.mu.Unlock()
		if e = s.persistMediaCache(); e != nil {
			warnings = append(warnings, "Imported files are safe, but the new dimension cache could not be saved: "+e.Error())
		}
		if e = s.recordMediaImport(rows, p, preview.Request); e != nil {
			warnings = append(warnings, "Imported files are safe. Inbox status could not be saved: "+e.Error())
		}
		return map[string]any{"committed": true, "count": len(rows), "skipped": preview.Skipped, "root": root, "libraryId": library.ID, "undo": p.ID, "warnings": warnings}, nil
	})
}

// Lstat on Windows can resolve identity lazily, after the path has been
// replaced. Record the ID from the handle while preparing the review.
func incomingSnapshot(path string) (os.FileInfo, error) {
	entry, err := os.Lstat(path)
	if err != nil || !entry.Mode().IsRegular() {
		return nil, errors.New("Incoming file unavailable or not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(entry, info) || !sameVersion(path, info) {
		return nil, errors.New("An incoming file changed during review")
	}
	return info, nil
}

func unchangedIncoming(f IncomingFile) error {
	i, e := os.Lstat(f.Path)
	if e != nil || !i.Mode().IsRegular() || i.Size() != f.Size || i.ModTime().UnixNano() != f.Stamp {
		return errors.New("An incoming file changed during import")
	}
	p, e := filepath.EvalSymlinks(f.Path)
	if e != nil || !strings.EqualFold(p, f.Path) {
		return errors.New("An incoming path changed during import")
	}
	return nil
}
func (s *Studio) recordMediaImport(rows []MediaImportRow, p Plan, defaults MediaImportRequest) error {
	s.inboxMu.Lock()
	defer s.inboxMu.Unlock()
	old := append([]IncomingFile{}, s.inboxBook.Items...)
	defaults.IDs = nil
	defaults.Labels = Meta{}
	s.inboxBook.Defaults = defaults
	positions := make(map[string]int, len(s.inboxBook.Items))
	for i, f := range s.inboxBook.Items {
		positions[strings.ToLower(f.Path)] = i
	}
	for _, row := range rows {
		f := row.File
		f.ImportedRoot = p.MediaImport.Root
		f.ImportedPath = row.Relative
		f.ImportID = p.ID
		f.ImportedAt = p.At
		if i, e := os.Stat(row.Destination); e == nil {
			f.ImportedStamp = i.ModTime().UnixNano()
			f.ImportedSize = i.Size()
		}
		f.ID = "incoming-" + mediaRootKey(strings.ToLower(f.Path))
		key := strings.ToLower(f.Path)
		if i, ok := positions[key]; ok {
			f.ID = s.inboxBook.Items[i].ID
			s.inboxBook.Items[i] = f
		} else {
			positions[key] = len(s.inboxBook.Items)
			s.inboxBook.Items = append(s.inboxBook.Items, f)
		}
		s.inboxFiles[f.ID] = f
	}
	if e := s.saveInboxLocked(); e != nil {
		s.inboxBook.Items = old
		return e
	}
	return nil
}

// A partially published import is recoverable using only the journal. Never
// remove an unrelated or changed destination, even after an interrupted move.
func rollbackMediaImport(p Plan) error {
	if p.MediaImport == nil || (p.MediaImport.Mode != "copy" && p.MediaImport.Mode != "move") {
		return errors.New("Missing media import record")
	}
	for i := len(p.Steps) - 1; i >= 0; i-- {
		st := p.Steps[i]
		if e := checkStep(st); e != nil {
			return e
		}
		if st.DestRoot != p.MediaImport.Root || st.ImportStage == "" || filepath.Dir(st.ImportStage) != filepath.Dir(st.Dest) || !strings.HasPrefix(filepath.Base(st.ImportStage), ".wlstudio-incoming-"+p.ID+"-") {
			return errors.New("Invalid incoming staging record")
		}
		if _, e := safe(st.DestRoot, mustRelative(st.DestRoot, st.ImportStage)); e != nil {
			return e
		}
		current := st.Dest
		if info, e := os.Lstat(st.ImportStage); e == nil {
			if !info.Mode().IsRegular() {
				return errors.New("An incoming stage was replaced by a linked or special file")
			}
			current = st.ImportStage
			// An unprepared stage can already be the only original after a rename.
		} else if !os.IsNotExist(e) {
			return e
		} else if !st.ImportPrepared {
			if _, er := verifyVersion(st.Source, st.Hash); er != nil {
				return er
			}
			continue
		}
		if _, e := os.Lstat(current); os.IsNotExist(e) {
			if _, er := verifyVersion(st.Source, st.Hash); er != nil {
				return er
			}
			continue
		}
		if _, er := verifyVersion(current, st.Hash); er != nil {
			return er
		}
		var h string
		var e error
		if p.MediaImport.Mode == "move" {
			if existsFold(st.Source) {
				h, e = fileHash(st.Source)
				if e != nil || h != st.Hash {
					return fmt.Errorf("Original path occupied · %s. Also kept %s", st.Source, current)
				}
			} else {
				if e = os.MkdirAll(filepath.Dir(st.Source), 0700); e != nil {
					return e
				}
				if e = renameDirectoryNoReplace(current, st.Source); e == nil {
					continue
				}
				if e = copyFile(current, st.Source); e != nil {
					return e
				}
				if h, e = fileHash(st.Source); e != nil || h != st.Hash {
					return errors.New("Could not verify the restored source; both files were preserved")
				}
				stamp := time.Unix(0, st.Modified)
				_ = os.Chtimes(st.Source, stamp, stamp)
			}
		}
		if e = removeWithSurvivor(current, st.Source, st.Hash); e != nil {
			return e
		}
	}
	return nil
}
func mustRelative(root, path string) string {
	rel, e := filepath.Rel(root, path)
	if e != nil {
		return "../invalid"
	}
	return rel
}
func (s *Studio) startMediaImportUndo(id string) (Job, error) {
	return s.backgroundTask("mediaimportundo", "Verifying and restoring the media import", 0, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		if len(id) != 32 || strings.ContainsAny(id, "/\\") {
			return nil, errors.New("Choose a recorded media import")
		}
		b, e := os.ReadFile(filepath.Join(s.dir, "journal", id+".json"))
		if e != nil {
			return nil, e
		}
		var p Plan
		if e = json.Unmarshal(b, &p); e != nil {
			return nil, e
		}
		if p.ID != id || p.MediaImport == nil || p.Status != "complete" {
			return nil, errors.New("This media import cannot be undone")
		}
		s.mu.Lock()
		if s.installBusy || s.scan.Running {
			s.mu.Unlock()
			return nil, errors.New("Finish indexing or the current file operation first")
		}
		for k, m := range p.MetaAfter {
			if s.config.Metadata[k] != m {
				s.mu.Unlock()
				return nil, errors.New("Imported labels changed. Restore them before undoing this import")
			}
		}
		s.installBusy = true
		s.mu.Unlock()
		defer func() { s.mu.Lock(); s.installBusy = false; s.mu.Unlock() }()
		for i, st := range p.Steps {
			if e = checkStep(st); e != nil {
				return nil, e
			}
			if p.MediaImport.Mode == "copy" {
				source, er := verifyVersion(st.Source, st.Hash)
				if er != nil || !source.Mode().IsRegular() {
					return nil, fmt.Errorf("The source copy is missing or changed · %s. Undo was blocked to preserve your remaining Media file · %s", st.Source, st.Dest)
				}
			}
			if p.MediaImport.Mode == "move" && existsFold(st.Source) {
				return nil, errors.New("An original location is occupied. Move that file before undoing")
			}
			h, er := hashContextProgress(ctx, st.Dest, func(n int64) error {
				return progress(i, len(p.Steps), fmt.Sprintf("Verifying %s · %.1f / %.1f MB", filepath.Base(st.Dest), float64(n)/(1<<20), float64(st.Size)/(1<<20)))
			})
			if er != nil {
				return nil, er
			}
			if h != st.Hash {
				return nil, errors.New("An imported file changed. Undo was blocked to preserve it")
			}
		}
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		p.Status = "undoing"
		if e = s.journal(p); e != nil {
			return nil, e
		}
		_ = progress(len(p.Steps), len(p.Steps), "Restoring the original folders. Finishing this recovery safely")
		// After verification, restoration completes even if cancellation arrives.
		if e = rollbackMediaImport(p); e != nil {
			p.Status = "recovery required"
			p.Error = e.Error()
			_ = s.journal(p)
			return nil, e
		}
		s.mu.Lock()
		for k := range p.MetaAfter {
			delete(s.config.Metadata, k)
		}
		e = s.save()
		if s.config.Media == p.MediaImport.Root {
			s.removeEditedItems(p)
		} else {
			for _, st := range p.Steps {
				delete(s.mediaCache, st.Dest)
			}
		}
		s.mu.Unlock()
		if e != nil {
			return nil, e
		}
		p.Status = "undone"
		if e = s.journal(p); e != nil {
			return nil, e
		}
		_ = s.persistMediaCache()
		s.inboxMu.Lock()
		for i, f := range s.inboxBook.Items {
			if f.ImportID == p.ID {
				f.ImportID = ""
				f.ImportedAt = ""
				f.ImportedPath = ""
				f.ImportedRoot = ""
				s.inboxBook.Items[i] = f
			}
		}
		_ = s.saveInboxLocked()
		s.inboxMu.Unlock()
		return map[string]any{"committed": true, "count": len(p.Steps)}, nil
	})
}
