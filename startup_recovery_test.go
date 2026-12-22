package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func legacyDeletionFixture(t *testing.T, count int) (*Studio, Plan) {
	t.Helper()
	s, ids := deletionFixture(t, count, 0)
	p, e := s.plan("trash", ids, "", "", "")
	if e != nil {
		t.Fatal(e)
	}
	p.Permanent, p.Status = true, "applying"
	if e = s.journal(p); e != nil {
		t.Fatal(e)
	}
	return s, p
}
func waitRecoveryScan(t *testing.T, s *Studio) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		s.mu.Lock()
		running := s.scan.Running
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("recovery scan did not finish")
}

func TestDeferredDeletionStartupDoesNotReadGigabytesOrChangeJournal(t *testing.T) {
	s, ids := deletionFixture(t, 1, 9<<30)
	source := filepath.Join(s.config.Media, "Clips/Clip 000.mp4")
	info, _ := os.Stat(source)
	p := Plan{ID: uid(), Action: "trash", Permanent: true, Status: "applying", Items: ids, Steps: []Step{{Source: source, SourceRoot: s.config.Media, DestRoot: s.dir, Size: info.Size(), Modified: info.ModTime().UnixNano(), Hash: strings.Repeat("a", 64)}}}
	p.Steps[0].Dest = filepath.Join(s.dir, "recovery", p.ID, "media", "Clips", "Clip 000.mp4")
	s.journal(p)
	journalPath := filepath.Join(s.dir, "journal", p.ID+".json")
	before, _ := os.ReadFile(journalPath)
	start := time.Now()
	reopened, e := newStudio(s.dir, true)
	if e != nil {
		t.Fatal(e)
	}
	if time.Since(start) > time.Second || len(reopened.startupRecovery) != 1 {
		t.Fatal("startup blocked on file recovery")
	}
	after, _ := os.ReadFile(journalPath)
	if !bytes.Equal(before, after) {
		t.Fatal("opening the window changed the interrupted journal")
	}
	if _, e := os.Stat(source); e != nil {
		t.Fatal("opening the window changed original")
	}
	if _, e := os.Stat(p.Steps[0].Dest); !os.IsNotExist(e) {
		t.Fatal("opening the window created a recovery copy")
	}
	if e := reopened.mutationAllowed("deleteapply"); e == nil {
		t.Fatal("allowed another deletion before recovery")
	}
	if e := reopened.mutationAllowed("history"); e != nil {
		t.Fatal("blocked read-only recovery view")
	}
}

func TestLegacyRecoveryKeepsPartialCopiesAndAllowsSafeCleanup(t *testing.T) {
	s, p := legacyDeletionFixture(t, 3)
	first := p.Steps[0]
	os.MkdirAll(filepath.Dir(first.Dest), 0700)
	os.WriteFile(first.Dest, []byte("part"), 0600)
	profileCache := filepath.Join(s.dir, "media-details-cache.json")
	cache := []byte("{}\n")
	os.WriteFile(profileCache, cache, 0600)
	reopened, e := newStudio(s.dir, true)
	if e != nil {
		t.Fatal(e)
	}
	j, e := reopened.startStartupRecovery("")
	if e != nil {
		t.Fatal(e)
	}
	job := finishNewJob(t, reopened, j)
	if job.Status != "complete" {
		t.Fatal(job.Error)
	}
	waitRecoveryScan(t, reopened)
	if len(reopened.startupRecovery) != 0 {
		t.Fatal("successful recovery left a blocking notice")
	}
	b, _ := os.ReadFile(first.Dest)
	if string(b) != "part" {
		t.Fatal("partial extra copy was deleted or replaced")
	}
	for _, st := range p.Steps {
		b, e := os.ReadFile(st.Source)
		if e != nil || string(b) != "video fixture" {
			t.Fatal("original was not kept", e)
		}
	}
	after, _ := os.ReadFile(profileCache)
	if !bytes.Equal(after, cache) {
		t.Fatal("recovery rewrote saved media analysis")
	}
	row := reopened.history()[0]
	if row.Status != "originals restored" || row.RestoredDeletion == nil || len(row.RestoredDeletion.OriginalSteps) != 3 || len(row.Steps) != 1 || row.Steps[0].Size != 4 {
		t.Fatal("retained copy manifest was not recorded")
	}
	preview, e := reopened.purgePreview([]string{p.ID})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = reopened.purgeCommit(preview.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(first.Dest); !os.IsNotExist(e) {
		t.Fatal("explicit cleanup retained partial extra copy")
	}
	if b, _ = os.ReadFile(first.Source); string(b) != "video fixture" {
		t.Fatal("cleanup removed original")
	}
}

func TestLegacyRecoveryRestoresMissingOriginalWithCachedTimestamp(t *testing.T) {
	s, p := legacyDeletionFixture(t, 2)
	for _, st := range p.Steps {
		if e := copyFile(st.Source, st.Dest); e != nil {
			t.Fatal(e)
		}
		os.Remove(st.Source)
	}
	s.config.Metadata = map[string]Meta{}
	s.save()
	reopened, e := newStudio(s.dir, true)
	if e != nil {
		t.Fatal(e)
	}
	j, e := reopened.startStartupRecovery(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	if job := finishNewJob(t, reopened, j); job.Status != "complete" {
		t.Fatal(job.Error)
	}
	waitRecoveryScan(t, reopened)
	for _, st := range p.Steps {
		b, e := os.ReadFile(st.Source)
		if e != nil || string(b) != "video fixture" {
			t.Fatal("missing original not restored", e)
		}
		info, _ := os.Stat(st.Source)
		if info.ModTime().UnixNano() != st.Modified {
			t.Fatal("restored timestamp invalidates cached analysis")
		}
		if _, e = os.Stat(st.Dest); e != nil {
			t.Fatal("recovery copy discarded")
		}
	}
	for k, v := range p.MetaBefore {
		if reopened.config.Metadata[k] != v {
			t.Fatal("old labels were not restored")
		}
	}
	if _, e = os.Stat(filepath.Join(s.dir, "RecoverySnapshots", p.ID+".json")); e != nil {
		t.Fatal("original operation record was not preserved")
	}
}

func TestLegacyRecoveryChangedOriginalNeverOverwritten(t *testing.T) {
	s, p := legacyDeletionFixture(t, 1)
	st := p.Steps[0]
	copyFile(st.Source, st.Dest)
	os.WriteFile(st.Source, []byte("new original"), 0600)
	reopened, e := newStudio(s.dir, true)
	if e != nil {
		t.Fatal(e)
	}
	j, e := reopened.startStartupRecovery("")
	if e != nil {
		t.Fatal(e)
	}
	job := finishNewJob(t, reopened, j)
	if job.Status != "failed" || !strings.Contains(job.Error, "changed") {
		t.Fatal("conflict was hidden", job.Error)
	}
	b, _ := os.ReadFile(st.Source)
	if string(b) != "new original" {
		t.Fatal("overwrote new original")
	}
	b, _ = os.ReadFile(st.Dest)
	if string(b) != "video fixture" {
		t.Fatal("lost recovery original")
	}
	if len(reopened.startupRecovery) != 1 || reopened.installBusy {
		t.Fatal("incorrect recovery/busy state after conflict")
	}
}

func TestLegacyRecoveryCancellationKeepsCopyAndCleansOnlyOwnedTemporary(t *testing.T) {
	s, ids := deletionFixture(t, 1, 8<<20)
	p, e := s.plan("trash", ids, "", "", "")
	if e != nil {
		t.Fatal(e)
	}
	p.Status = "applying"
	s.journal(p)
	st := p.Steps[0]
	copyFile(st.Source, st.Dest)
	os.Remove(st.Source)
	_, e = s.restoreLegacyDeletion(context.Background(), p, func(d, total int, message string) error {
		if strings.HasPrefix(message, "Restoring ") {
			return context.Canceled
		}
		return nil
	})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = os.Stat(st.Source); !os.IsNotExist(e) {
		t.Fatal("published a partial original")
	}
	if info, e := os.Stat(st.Dest); e != nil || info.Size() != st.Size {
		t.Fatal("recovery copy was damaged", e)
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(st.Source), ".wlstudio-restore-*.tmp"))
	if len(files) != 0 {
		t.Fatal("stranded temporary copy")
	}
	reopened, e := newStudio(s.dir, true)
	if e != nil || len(reopened.startupRecovery) != 1 {
		t.Fatal("cancelled recovery blocked next startup", e)
	}
}

func TestLegacyInterruptedPurgeCanPauseAndRestoreOnlyRemainingCopies(t *testing.T) {
	s, p := legacyDeletionFixture(t, 3)
	p.Status = "purging"
	for i, st := range p.Steps {
		if i > 0 {
			copyFile(st.Source, st.Dest)
		}
		os.Remove(st.Source)
	}
	s.journal(p)
	_, e := s.restoreLegacyDeletion(context.Background(), p, func(d, total int, message string) error {
		if d == 1 {
			return context.Canceled
		}
		return nil
	})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	p = s.history()[0]
	if !p.PurgeInterrupted {
		t.Fatal("lost irreversible purge phase")
	}
	r, e := s.restoreLegacyDeletion(context.Background(), p, nil)
	if e != nil {
		t.Fatal(e)
	}
	if r.AlreadyDeleted != 1 || r.Restored != 2 {
		t.Fatal("wrong irreversible/retained counts", r)
	}
	if _, e = os.Stat(p.Steps[0].Source); !os.IsNotExist(e) {
		t.Fatal("already deleted file reappeared")
	}
}

func TestDeferredCorruptJournalDoesNotPreventOpeningApp(t *testing.T) {
	s := fixture(t)
	s.save()
	path := filepath.Join(s.dir, "journal", uid()+".json")
	os.MkdirAll(filepath.Dir(path), 0700)
	raw := []byte("{broken operation record")
	os.WriteFile(path, raw, 0600)
	reopened, e := newStudio(s.dir, true)
	if e != nil || len(reopened.startupRecovery) != 1 || reopened.startupRecovery[0].Error == "" {
		t.Fatal("corrupt operation record blocked startup", e)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(raw, after) {
		t.Fatal("rewrote unreadable record")
	}
}

func TestRetainedRecoveryCleanupTouchesOnlyReviewedCopy(t *testing.T) {
	s, p := legacyDeletionFixture(t, 1)
	st := p.Steps[0]
	copyFile(st.Source, st.Dest)
	if _, e := s.restoreLegacyDeletion(context.Background(), p, nil); e != nil {
		t.Fatal(e)
	}
	// The user can explicitly discard an old extra copy after editing the original.
	// Cleanup verifies the reviewed recovery copy and never touches that original.
	os.WriteFile(st.Source, []byte("changed after recovery"), 0600)
	review, e := s.purgePreview([]string{p.ID})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.purgeCommit(review.ID); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(st.Source)
	if e != nil || string(b) != "changed after recovery" {
		t.Fatal("cleanup touched original", e)
	}
	if _, e = os.Stat(st.Dest); !os.IsNotExist(e) {
		t.Fatal("explicitly reviewed extra copy not removed")
	}
}

func TestStartupRecoveryMetadataSerializationKeepsLegacyManifest(t *testing.T) {
	s, p := legacyDeletionFixture(t, 1)
	st := p.Steps[0]
	copyFile(st.Source, st.Dest)
	if _, e := s.restoreLegacyDeletion(context.Background(), p, nil); e != nil {
		t.Fatal(e)
	}
	row := s.history()[0]
	b, e := json.Marshal(row)
	if e != nil {
		t.Fatal(e)
	}
	var roundtrip Plan
	if e = json.Unmarshal(b, &roundtrip); e != nil {
		t.Fatal(e)
	}
	if roundtrip.RestoredDeletion.OriginalSteps[0].Hash != st.Hash || pendingDeletionRecovery(roundtrip) {
		t.Fatal("finished retained-copy record would block startup")
	}
}
