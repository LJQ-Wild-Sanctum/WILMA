package main

import (
	"context"
	"errors"
	"strings"
	"time"
)

const collectionItemLimit = 2000 // up to 1,000 entries with game and media destinations

type SanctumCollectionItem struct {
	Release string `json:"release"`
	Action  string `json:"action"`
	Ticket  string `json:"ticket,omitempty"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Bytes   int64  `json:"bytes"`
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
	JobID   string `json:"jobID,omitempty"`
}
type SanctumCollectionNote struct {
	Title  string `json:"title"`
	Page   string `json:"page"`
	Reason string `json:"reason"`
}
type SanctumCollection struct {
	ID          string                  `json:"id"`
	Title       string                  `json:"title"`
	Page        string                  `json:"page"`
	Action      string                  `json:"action"`
	State       string                  `json:"state"`
	Items       []SanctumCollectionItem `json:"items"`
	Notes       []SanctumCollectionNote `json:"notes"`
	Unavailable int                     `json:"unavailable"`
	Completed   int                     `json:"completed"`
	Failed      int                     `json:"failed"`
	Cancelled   int                     `json:"cancelled"`
}

func isCollectionRequest(q SanctumRequest) bool { return strings.HasPrefix(q.Release, "collection-") }

func validateSanctumCollection(origin string, q SanctumRequest, m SanctumManifest) (SanctumManifest, error) {
	bad := func() (SanctumManifest, error) {
		return m, errors.New("Wild Sanctum supplied an unsupported collection. Review it on the website again")
	}
	if !isCollectionRequest(q) || m.Release != q.Release || m.Kind != "collection" || m.Action != q.Action ||
		(q.Action != "install" && q.Action != "store") || strings.TrimSpace(m.Title) == "" || len(m.Title) > 500 ||
		len(m.Items) == 0 || len(m.Items) > collectionItemLimit || len(m.Notes) > 1000 || m.Unavailable < 0 || len(m.Files) != 0 {
		return bad()
	}
	page, err := allowedSanctumURL(origin, m.Page, false)
	if err != nil {
		return bad()
	}
	m.Page = page.String()
	seen := map[string]bool{}
	for i := range m.Items {
		item := &m.Items[i]
		key := item.Release + ":" + item.Action
		if !releaseIDPattern.MatchString(item.Release) || strings.HasPrefix(item.Release, "collection-") || seen[key] ||
			len(item.Ticket) == 0 || len(item.Ticket) > 3072 || strings.ContainsAny(item.Ticket, "\r\n\x00") ||
			strings.TrimSpace(item.Title) == "" || len(item.Title) > 500 || item.Bytes <= 0 || item.Bytes > 1<<50 ||
			!((item.Kind == "game" && item.Action == q.Action) || (item.Kind == "media" && item.Action == "save")) {
			return bad()
		}
		seen[key] = true
		item.Status = "queued"
		item.Message = ""
		item.JobID = ""
	}
	for _, note := range m.Notes {
		if len(note.Title) > 500 || len(note.Reason) > 2000 {
			return bad()
		}
		if _, err = allowedSanctumURL(origin, note.Page, false); err != nil {
			return bad()
		}
	}
	return m, nil
}

// Collection loading needs no game folder and never starts a download or install.
func (w *Sanctum) loadCollection(id string) {
	w.mu.Lock()
	if w.current == nil || w.current.ID != id || w.current.Phase != "setup" {
		w.mu.Unlock()
		return
	}
	q := w.current.request
	w.current.Phase = "collection-loading"
	w.current.Kind = "collection"
	w.current.Message = "Reading the collection. Nothing will download before you confirm."
	w.batch = &SanctumCollection{ID: q.Release, State: "loading"}
	w.wg.Add(1)
	w.mu.Unlock()
	go func() {
		defer w.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		m, err := fetchSanctumManifest(ctx, w.client, w.origin, q)
		if err != nil {
			w.mu.Lock()
			active := w.current != nil && w.current.ID == id && w.current.Phase == "collection-loading"
			if active && w.batch != nil && w.batch.ID == q.Release {
				w.batch.State = "failed"
			}
			w.mu.Unlock()
			if active {
				w.fail(id, err)
			}
			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.current == nil || w.current.ID != id || w.current.Phase != "collection-loading" {
			return
		}
		w.batch = &SanctumCollection{ID: q.Release, Title: m.Title, Page: m.Page, Action: m.Action, State: "review", Items: m.Items, Notes: m.Notes, Unavailable: m.Unavailable}
		w.current.Title = m.Title
		w.current.Page = m.Page
		w.current.Phase = "collection-review"
		w.current.Message = "Review the collection and confirm its queue."
	}()
}

// Called only by the explicit confirmation button in WILMA, never by the protocol handler.
func (w *Sanctum) confirmCollection() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.batch == nil || w.batch.State != "review" || w.current == nil || w.current.Phase != "collection-review" {
		return errors.New("Open a collection from Wild Sanctum and review it first")
	}
	if len(w.queue)+len(w.batch.Items) > collectionItemLimit {
		return errors.New("Finish queued downloads before adding this collection")
	}
	for i, item := range w.batch.Items {
		w.queue = append(w.queue, SanctumRequest{Release: item.Release, Action: item.Action, Ticket: item.Ticket, BatchID: w.batch.ID, BatchIndex: i})
		// Tickets live only in the in-memory queue, not UI state or history.
		w.batch.Items[i].Ticket = ""
	}
	w.batch.State = "running"
	w.current = nil
	return nil
}

func (w *Sanctum) collectionSnapshotLocked() *SanctumCollection {
	if w.batch == nil {
		return nil
	}
	v := *w.batch
	v.Items = append([]SanctumCollectionItem{}, w.batch.Items...)
	v.Notes = append([]SanctumCollectionNote{}, w.batch.Notes...)
	for i := range v.Items {
		v.Items[i].Ticket = ""
	}
	return &v
}

func (w *Sanctum) finishCollectionItemLocked(job *SanctumJob, phase, message string) {
	if job.BatchID == "" || w.batch == nil || w.batch.ID != job.BatchID || job.BatchIndex < 0 || job.BatchIndex >= len(w.batch.Items) {
		return
	}
	item := &w.batch.Items[job.BatchIndex]
	item.Status = phase
	item.Message = message
	item.JobID = job.ID
	w.recountCollectionLocked()
}
func (w *Sanctum) recountCollectionLocked() {
	b := w.batch
	if b == nil {
		return
	}
	b.Completed = 0
	b.Failed = 0
	b.Cancelled = 0
	for _, item := range b.Items {
		switch item.Status {
		case "complete":
			b.Completed++
		case "failed":
			b.Failed++
		case "cancelled", "undone":
			b.Cancelled++
		}
	}
	if b.Completed+b.Failed+b.Cancelled == len(b.Items) {
		b.State = "complete"
		if b.Failed > 0 || b.Cancelled > 0 {
			b.State = "partial"
		}
	}
}

func (w *Sanctum) cancelCollection() error {
	w.mu.Lock()
	if w.batch == nil || (w.batch.State != "review" && w.batch.State != "running" && w.batch.State != "loading") {
		w.mu.Unlock()
		return errors.New("There is no active collection")
	}
	b := w.batch
	kept := w.queue[:0]
	for _, q := range w.queue {
		if q.BatchID == b.ID {
			b.Items[q.BatchIndex].Status = "cancelled"
		} else {
			kept = append(kept, q)
		}
	}
	w.queue = kept
	id, worker, phase := "", "", ""
	if w.current != nil && !sanctumFinalPhase(w.current.Phase) && (w.current.BatchID == b.ID || w.current.Release == b.ID) {
		w.current.cancelWanted = true
		id = w.current.ID
		worker = w.current.worker
		phase = w.current.Phase
	}
	if b.State == "review" || b.State == "loading" {
		b.State = "cancelled"
	} else {
		w.recountCollectionLocked()
	}
	w.mu.Unlock()
	if worker != "" && sanctumActivePhase(phase) {
		_, err := w.s.getJob(worker, true)
		return err
	}
	if id != "" {
		w.failPhase(id, "cancelled", "Collection cancelled. Completed entries and their undo records are kept.")
	}
	return nil
}
