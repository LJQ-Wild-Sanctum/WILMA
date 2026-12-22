package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Previewing never changes files. Reuse the existing job bar so callers get
// immediate feedback and can cancel without blocking status or image requests.
func (s *Studio) startMovePreview(ids []string, folder string, resolutions ...map[string]string) (Job, error) {
	return s.startMovePreviewNamed(ids, folder, "", resolutions...)
}

func (s *Studio) startMovePreviewNamed(ids []string, folder, versionName string, resolutions ...map[string]string) (Job, error) {
	if len(ids) == 0 || len(ids) > 500 {
		return Job{}, errors.New("Select 1 to 500 items")
	}
	choices := map[string]string{}
	if len(resolutions) > 0 {
		for id, choice := range resolutions[0] {
			choices[id] = choice
		}
	}
	if e := validateMoveChoices(ids, choices); e != nil {
		return Job{}, e
	}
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
	if len(s.jobs) > 10 {
		s.jobs = map[string]*Job{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	j := &Job{ID: uid(), Kind: "movepreview", Status: "running", Message: "Checking selected files and destination names", cancel: cancel}
	s.jobs[j.ID] = j
	initial := *j
	s.jobMu.Unlock()
	ids = append([]string(nil), ids...)
	go func() {
		defer cancel()
		progress := func(done, total int, message string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			s.jobMu.Lock()
			j.Done, j.Total, j.Message = done, total, message
			s.jobMu.Unlock()
			return nil
		}
		p, e := s.planNamesOptionsContext(ctx, "move", ids, "", folder, "", nil, &MoveOptions{Choices: choices}, progress)
		if e == nil && versionName != "" && p.Status == "planned" {
			e = s.attachSceneVersionGroup(&p, versionName)
		}
		if e == nil {
			e = ctx.Err()
		}
		s.jobMu.Lock()
		// A cancellation can arrive after the final read or plan publication.
		// It must never leave a successful result available for review.
		if e == nil {
			e = ctx.Err()
		}
		if e != nil {
			j.Status, j.Error = "failed", e.Error()
			if errors.Is(e, context.Canceled) {
				j.Status, j.Error = "cancelled", "Preview cancelled. No files were moved."
			} else if errors.Is(e, context.DeadlineExceeded) {
				j.Error = "The move preview took too long. Try a smaller selection or check whether the drive is available. No files were moved."
			}
			s.jobMu.Unlock()
			if p.ID != "" {
				s.mu.Lock()
				delete(s.plans, p.ID)
				s.mu.Unlock()
			}
			return
		}
		target := folder
		if target == "" {
			target = "Media root"
		}
		title := fmt.Sprintf("Move %d items to %s", len(p.Items), target)
		if len(p.Items) == 1 {
			title = strings.Replace(title, "1 items", "1 item", 1)
		}
		j.Status, j.Done, j.Message = "complete", j.Total, "Ready to review. No files have moved yet."
		j.Result = map[string]any{"plan": p, "title": title, "ids": ids, "folder": folder, "choices": choices, "versionName": versionName}
		s.jobMu.Unlock()
	}()
	return initial, nil
}
