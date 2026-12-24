package main

import (
	"context"
	"time"
)

type scanRun struct {
	ctx     context.Context
	cancel  context.CancelFunc
	started time.Time
}

// Caller holds s.mu. Each run owns its cancellation token, including rescans
// after folder changes and Media-library switches.
func (s *Studio) newScanLocked() *scanRun {
	if s.scanRun != nil {
		s.scanRun.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	// Even a cancelled refresh invalidates approvals. The old index can be
	// browsed again but no prepared transaction may cross that boundary.
	s.plans = map[string]Plan{}
	s.purgePlans = nil
	run := &scanRun{ctx: ctx, cancel: cancel, started: time.Now()}
	s.scanRun = run
	s.scan.Running = true
	s.scan.Cancelled = false
	s.scan.Progress = 0
	s.scan.Phase = "Checking library folders"
	s.scan.ElapsedMS = 0
	s.scan.CachedImages = 0
	s.scan.ReadImages = 0
	return run
}

func (s *Studio) beginScanLocked(cfg Config, mediaOnly bool) {
	run := s.newScanLocked()
	go s.scanFiles(cfg, mediaOnly, run)
}

func (s *Studio) cancelScan() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.scan.Running || s.scanRun == nil {
		return false
	}
	run := s.scanRun
	run.cancel()
	s.scanRun = nil
	s.scan.Running = false
	s.scan.Cancelled = true
	s.scan.Phase = "Scan stopped"
	s.scan.ElapsedMS = time.Since(run.started).Milliseconds()
	// Retain completed results only for roots they were actually read from.
	// In particular, cancelling a Media switch must not make old relative paths
	// look as if they belong to the newly selected Media library.
	gameChanged := s.scanLibrary != s.config.Library
	mediaChanged := s.scanMedia != s.config.Media
	if gameChanged || mediaChanged {
		items := make([]Item, 0, len(s.scan.Items))
		for _, it := range s.scan.Items {
			if (it.Kind == "media" && !mediaChanged) || (it.Kind != "media" && !gameChanged) {
				items = append(items, it)
			}
		}
		s.scan.Items = items
		for _, kind := range []string{"collections", "scenes", "poses", "assets", "media"} {
			if (kind == "media" && mediaChanged) || (kind != "media" && gameChanged) {
				delete(s.scan.Counts, kind)
				delete(s.scan.Bytes, kind)
				delete(s.scan.Folders, kind)
			}
		}
		s.scan.At = nextScanStamp(s.scan.At, time.Now())
		s.itemIndex = make(map[string]int, len(items))
		for i, it := range items {
			s.itemIndex[it.ID] = i
		}
	}
	return true
}
