package main

import (
	"context"
	"errors"
	"time"
)

func (s *Studio) backgroundTask(kind, message string, timeout time.Duration, work func(context.Context, func(int, int, string) error) (map[string]any, error)) (Job, error) {
	s.jobMu.Lock()
	if s.jobs == nil {
		s.jobs = map[string]*Job{}
	}
	for _, j := range s.jobs {
		if j.Status == "running" {
			s.jobMu.Unlock()
			return Job{}, errors.New("Another task is running. Open its progress or cancel it first")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if timeout > 0 {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
	}
	j := &Job{ID: uid(), Kind: kind, Status: "running", Message: message, cancel: cancel}
	s.jobs[j.ID] = j
	initial := *j
	s.jobMu.Unlock()
	go func() {
		defer cancel()
		progress := func(d, t int, m string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			s.jobMu.Lock()
			j.Done, j.Total, j.Message = d, t, m
			s.jobMu.Unlock()
			return nil
		}
		r, e := work(ctx, progress)
		if e != nil {
			s.refreshStartupRecovery()
		}
		if e == nil && (r == nil || r["committed"] != true) {
			e = ctx.Err()
		}
		if e != nil && r != nil {
			if p, ok := r["plan"].(Plan); ok && p.ID != "" {
				s.mu.Lock()
				delete(s.plans, p.ID)
				s.mu.Unlock()
			}
		}
		s.jobMu.Lock()
		defer s.jobMu.Unlock()
		if e != nil {
			j.Status = "failed"
			j.Error = e.Error()
			if errors.Is(e, context.Canceled) {
				j.Status = "cancelled"
				if kind == "startuprecovery" {
					j.Error = "Recovery paused. Original files and recovery copies are retained. Open Backups & recovery to continue."
				} else if kind == "deletepreview" {
					j.Error = "Deletion preview cancelled. No files were deleted."
				} else if kind == "deleteapply" {
					j.Error = "Deletion cancelled before any files were deleted. Your files were kept."
				} else if kind == "inboxadd" {
					j.Error = "Collection cancelled. Completed packages and queued media stay in Added content. Nothing was installed."
				} else if kind == "mediaimport" {
					j.Error = "Media import cancelled. Completed file changes were rolled back; incoming files are still available."
				} else if kind == "mediaimportpreview" {
					j.Error = "Import preview cancelled. No files were moved or copied to Media."
				} else if kind == "mediaexport" || kind == "mediapreview" {
					j.Error = "Export cancelled. The original file is unchanged."
				} else {
					j.Error = "Task cancelled. No sorting changes were applied."
				}
			}
		} else {
			j.Status = "complete"
			j.Result = r
			j.Done = j.Total
			j.Message = "Ready"
		}
	}()
	return initial, nil
}
