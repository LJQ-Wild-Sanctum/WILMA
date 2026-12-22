package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Sorting stays inside one physical root. Publish each move without replacing an
// occupied path, journal before moving, and retain the original hashes for undo.
func (s *Studio) startOrganizerCommit(id string) (Job, error) {
	s.mu.Lock()
	p, ok := s.plans[id]
	if !ok || !p.Organized || (p.Action != "move" && !(p.Action == "rename" && p.Renamed)) || p.FolderMove != nil || p.Install != nil {
		s.mu.Unlock()
		return Job{}, errors.New("Prepare the sorting preview again")
	}
	s.mu.Unlock()
	kind, message := "organizerapply", "Applying your reviewed sorting changes"
	if p.Renamed {
		kind, message = "renameapply", "Applying reviewed filenames"
	}
	return s.backgroundTask(kind, message, 60*time.Minute, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		s.mu.Lock()
		if s.installBusy || s.scan.Running {
			s.mu.Unlock()
			return nil, errors.New("Finish the active scan or installation first")
		}
		current, ok := s.plans[id]
		if !ok {
			s.mu.Unlock()
			return nil, errors.New("Preview expired")
		}
		p = current
		if len(p.Items) > 0 && !strings.HasPrefix(p.Items[0], "media:") && gameRunning() {
			s.mu.Unlock()
			return nil, errors.New("Close Wild Life before sorting game saves")
		}
		for k, v := range p.MetaBefore {
			if s.config.Metadata[k] != v {
				s.mu.Unlock()
				return nil, errors.New("Labels changed after preview. Review again")
			}
		}
		for _, st := range p.Steps {
			if st.SourceRoot != st.DestRoot || st.SourceRoot != s.config.Library && st.SourceRoot != s.config.Media {
				s.mu.Unlock()
				return nil, errors.New("The connected library changed")
			}
		}
		s.installBusy = true
		delete(s.plans, id)
		s.mu.Unlock()
		defer func() { s.mu.Lock(); s.installBusy = false; s.mu.Unlock() }()
		for i, st := range p.Steps {
			if e := progress(i, len(p.Steps), "Verifying "+filepath.Base(st.Source)); e != nil {
				return nil, e
			}
			if e := checkStep(st); e != nil {
				return nil, e
			}
			h, e := recordedStepHash(ctx, st, st.Source, func(n int64) error {
				if p.Renamed {
					return progress(i, len(p.Steps), "Checking "+filepath.Base(st.Source))
				}
				return progress(i, len(p.Steps), fmt.Sprintf("Verifying %s · %.1f / %.1f MB", filepath.Base(st.Source), float64(n)/(1<<20), float64(st.Size)/(1<<20)))
			})
			if e != nil {
				return nil, e
			}
			if h != st.Hash {
				return nil, errors.New("A source changed after preview. Nothing was sorted")
			}
			if existsFold(st.Dest) {
				return nil, errors.New("A destination appeared after preview. Review again")
			}
		}
		p.Status = "applying"
		if e := s.journal(p); e != nil {
			return nil, e
		}
		completed := []Step{}
		fail := func(e error) (map[string]any, error) {
			for i := len(completed) - 1; i >= 0; i-- {
				st := completed[i]
				h, er := fileRecordedStepHash(st, st.Dest)
				if er != nil || h != st.Hash || existsFold(st.Source) {
					p.Status = "recovery required"
					p.Error = "A changed file prevents automatic sorting rollback"
					s.journal(p)
					return nil, errors.New(p.Error)
				}
				if er = os.MkdirAll(filepath.Dir(st.Source), 0700); er == nil {
					er = renameDirectoryNoReplace(st.Dest, st.Source)
				}
				if er != nil {
					p.Status = "recovery required"
					p.Error = er.Error()
					s.journal(p)
					return nil, er
				}
			}
			p.Status = "rolled back"
			p.Error = e.Error()
			s.journal(p)
			return nil, e
		}
		for i, st := range p.Steps {
			verb := "Moving "
			if p.Renamed {
				verb = "Renaming "
			}
			if e := progress(i, len(p.Steps), verb+filepath.Base(st.Source)); e != nil {
				return fail(e)
			}
			if e := checkStep(st); e != nil {
				return fail(e)
			}
			if info, e := os.Stat(st.Source); e != nil || info.Size() != st.Size || st.Modified != 0 && info.ModTime().UnixNano() != st.Modified {
				return fail(errors.New("A source changed during sorting. Review again"))
			}
			if e := os.MkdirAll(filepath.Dir(st.Dest), 0700); e != nil {
				return fail(e)
			}
			if e := checkStep(st); e != nil {
				return fail(e)
			}
			if e := renameDirectoryNoReplace(st.Source, st.Dest); e != nil {
				return fail(e)
			}
			completed = append(completed, st)
		}
		if e := ctx.Err(); e != nil {
			return fail(e)
		}
		s.mu.Lock()
		for key, v := range p.MetaBefore {
			if s.config.Metadata[key] != v {
				s.mu.Unlock()
				return fail(errors.New("Labels changed during sorting; files were restored"))
			}
		}
		old := map[string]Meta{}
		for k, v := range s.config.Metadata {
			old[k] = v
		}
		for k := range p.MetaBefore {
			delete(s.config.Metadata, k)
		}
		for k, v := range p.MetaAfter {
			s.config.Metadata[k] = v
		}
		if e := s.save(); e != nil {
			s.config.Metadata = old
			s.mu.Unlock()
			return fail(e)
		}
		for _, st := range p.Steps {
			if d, ok := s.mediaCache[st.Source]; ok {
				s.mediaCache[st.Dest] = d
				delete(s.mediaCache, st.Source)
			}
		}
		s.updateMovedItems(p)
		for i := range s.scan.Items {
			it := &s.scan.Items[i]
			it.Meta = s.config.Metadata[s.metaKey(it.Kind, it.ID)]
			it.Thumbnail = it.Meta.Thumbnail
		}
		for i := range s.scan.Items {
			it := &s.scan.Items[i]
			if it.Kind == "media" {
				if d, ok := s.mediaCache[filepath.Join(s.config.Media, filepath.FromSlash(it.Path))]; ok {
					applyMediaDetails(it, d)
				}
			}
		}
		s.mu.Unlock()
		p.Status = "complete"
		if e := s.journal(p); e != nil {
			return nil, e
		}
		_ = s.persistMediaCache()
		_ = s.remapMediaVersionReport(p)
		return map[string]any{"committed": true, "sorted": len(p.Items), "id": p.ID, "note": "Sorting complete. Undo is available in Backups & recovery."}, nil
	})
}

func rollbackOrganizer(p Plan) error {
	for i := len(p.Steps) - 1; i >= 0; i-- {
		st := p.Steps[i]
		if e := checkStep(st); e != nil {
			return e
		}
		if _, e := os.Lstat(st.Dest); os.IsNotExist(e) {
			if _, e = os.Stat(st.Source); e != nil {
				return errors.New("Both sorting locations are missing")
			}
			continue
		}
		h, e := fileRecordedStepHash(st, st.Dest)
		if e != nil || h != st.Hash {
			return errors.New("A sorted file changed; automatic recovery is blocked")
		}
		if existsFold(st.Source) {
			return errors.New("The original sorting location is occupied")
		}
		if e = os.MkdirAll(filepath.Dir(st.Source), 0700); e != nil {
			return e
		}
		if e = checkStep(st); e != nil {
			return e
		}
		if e = renameDirectoryNoReplace(st.Dest, st.Source); e != nil {
			return e
		}
	}
	return nil
}
