package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func deletionFixture(t *testing.T, count int, size int64) (*Studio, []string) {
	t.Helper()
	s := fixture(t)
	ids := []string{}
	for i := 0; i < count; i++ {
		rel := fmt.Sprintf("Clips/Clip %03d.mp4", i)
		put(t, s.config.Media, rel, []byte("video fixture"))
		if size > 0 {
			path := filepath.Join(s.config.Media, filepath.FromSlash(rel))
			if e := makeSparseDeletionFixture(path); e != nil {
				t.Fatal(e)
			}
			if e := os.Truncate(path, size); e != nil {
				t.Fatal(e)
			}
			if e := checkSparseDeletionFixture(path); e != nil {
				t.Fatal(e)
			}
		}
		id := "media:" + rel
		ids = append(ids, id)
		s.config.Metadata[s.metaKey("media", id)] = Meta{Creator: "Keep my labels", Notes: "Saved notes", Favorite: true}
	}
	s.doScan(s.config)
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	return s, ids
}

func TestPermanentDeleteLargeSelectionVerifiesWholeVideosWithoutCopying(t *testing.T) {
	// Test 5 reads full bytes. Use 87 files spanning several hash blocks.
	s, ids := deletionFixture(t, 87, 2<<20)
	cache := []byte(`{"retained":"saved visual analysis must not be rewritten"}`)
	cachePath := filepath.Join(s.dir, "media-details-cache.json")
	os.WriteFile(cachePath, cache, 0600)
	start := time.Now()
	p, e := s.permanentPlan(ids)
	if e != nil || len(p.Steps) != 87 {
		t.Fatalf("preview: %v", e)
	}
	for _, step := range p.Steps {
		var read int64
		_, _, err := deletionStepSnapshot(context.Background(), step, step.Source, func(n int64) error { read = n; return nil })
		if err != nil || read != step.Size {
			t.Fatalf("incomplete preview read: %d bytes, %v", read, err)
		}
	}
	for _, st := range p.Steps {
		if st.SourceRoot != st.DestRoot || st.DestRoot == s.dir {
			t.Fatal("deletion would copy into profile recovery")
		}
		if _, e := os.Stat(st.Source); e != nil {
			t.Fatal("preview changed a file")
		}
	}
	start = time.Now()
	p, e = s.commitReviewed(p.ID)
	if e != nil || p.Status != "permanently deleted" {
		t.Fatalf("delete: %s %v", p.Status, e)
	}

	for _, st := range p.Steps {
		if _, e := os.Stat(st.Source); !os.IsNotExist(e) {
			t.Fatal("source retained")
		}
		if _, e := os.Stat(st.Dest); !os.IsNotExist(e) {
			t.Fatal("staged bytes retained")
		}
	}
	got, _ := os.ReadFile(cachePath)
	if string(got) != string(cache) || s.scan.Counts["media"] != 0 || s.scan.Running {
		t.Fatal("deletion rewrote saved analysis, retained index entries, or triggered reindexing")
	}
	if e := s.undo(p.ID); e == nil {
		t.Fatal("permanent deletion offered undo")
	}
	t.Logf("174 MiB logical selection deleted in %s", time.Since(start))
}

func TestPermanentDeleteChangedOrReplacedFileBlocksWholeBatch(t *testing.T) {
	for _, change := range []string{"changed", "replaced", "sample with restored timestamp"} {
		t.Run(change, func(t *testing.T) {
			s, ids := deletionFixture(t, 3, 1<<20)
			p, e := s.permanentPlan(ids)
			if e != nil {
				t.Fatal(e)
			}
			st := p.Steps[2]
			opened, err := os.Open(st.Source)
			if err != nil {
				t.Fatal(err)
			}
			info, err := opened.Stat()
			if closeErr := opened.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				t.Fatal(err)
			}
			if change == "replaced" {
				data, err := os.ReadFile(st.Source)
				if err != nil {
					t.Fatal(err)
				}
				other := st.Source + ".replacement"
				if err = os.WriteFile(other, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.Chtimes(other, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				if err = os.Rename(other, st.Source); err != nil {
					t.Fatal("replacement setup failed", err)
				}
				current, err := os.Open(st.Source)
				if err != nil {
					t.Fatal(err)
				}
				replacement, err := current.Stat()
				if closeErr := current.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					t.Fatal(err)
				}
				if os.SameFile(info, replacement) {
					t.Fatal("fixture did not replace the file identity")
				}
			} else {
				f, err := os.OpenFile(st.Source, os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.WriteAt([]byte("changed bytes"), 0)
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					t.Fatal(err)
				}
				if change == "sample with restored timestamp" {
					if err = os.Chtimes(st.Source, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, e = s.commitReviewed(p.ID); e == nil {
				t.Fatal("changed source allowed")
			}
			for _, st := range p.Steps {
				if _, e := os.Stat(st.Source); e != nil {
					t.Fatal("partial deletion before full selection check")
				}
				if _, e := os.Stat(st.Dest); !os.IsNotExist(e) {
					t.Fatal("file staged before full check")
				}
			}
		})
	}
}

func TestPermanentDeleteCancellationKeepsRemainingFilesAndLabels(t *testing.T) {
	for _, phase := range []string{"preview", "staging", "deleting"} {
		t.Run(phase, func(t *testing.T) {
			s, ids := deletionFixture(t, 4, 0)
			if phase == "preview" {
				_, e := s.fileDeletionPreview(context.Background(), ids, func(d, total int, message string) error {
					if d == 1 {
						return context.Canceled
					}
					return nil
				})
				if !errors.Is(e, context.Canceled) || len(s.plans) != 0 {
					t.Fatal("cancelled preview was retained", e)
				}
				return
			}
			p, _ := s.permanentPlan(ids)
			p, e := s.applyFileDeletion(context.Background(), p.ID, func(d, total int, message string) error {
				if phase == "staging" && strings.HasPrefix(message, "Preparing deletion:") && d == 5 || phase == "deleting" && strings.HasPrefix(message, "Deleting permanently 2") {
					return context.Canceled
				}
				return nil
			})
			if !errors.Is(e, context.Canceled) {
				t.Fatal(e)
			}
			removed := 0
			if phase == "deleting" {
				removed = 1
			}
			if len(p.Deletion.Removed) != removed {
				t.Fatalf("removed %d, expected %d", len(p.Deletion.Removed), removed)
			}
			for i, st := range p.Steps {
				_, e := os.Stat(st.Source)
				if i < removed && !os.IsNotExist(e) || i >= removed && e != nil {
					t.Fatal("incorrect retained file", i, e)
				}
				_, labelled := s.config.Metadata[s.metaKey("media", ids[i])]
				if labelled != (i >= removed) {
					t.Fatal("incorrect retained labels", i)
				}
				if _, e := os.Stat(st.Dest); !os.IsNotExist(e) {
					t.Fatal("cancelled files stranded in staging")
				}
			}
			if s.scan.Counts["media"] != 4-removed || s.installBusy {
				t.Fatal("stale count or busy state")
			}
			if removed > 0 && p.Status != "partially deleted" || removed == 0 && p.Status != "rolled back" {
				t.Fatal("misleading cancellation status", p.Status)
			}
		})
	}
}

func TestPermanentDeleteInterruptedStartupRestoresWithoutDeletingMore(t *testing.T) {
	for _, phase := range []string{"applying", "deleting"} {
		t.Run(phase, func(t *testing.T) {
			s, ids := deletionFixture(t, 3, 0)
			p, _ := s.permanentPlan(ids)
			p.Status = phase
			for i, st := range p.Steps {
				if phase == "applying" && i > 0 {
					break
				}
				os.MkdirAll(filepath.Dir(st.Dest), 0700)
				if e := renameDirectoryNoReplace(st.Source, st.Dest); e != nil {
					t.Fatal(e)
				}
			}
			if phase == "deleting" {
				os.Remove(p.Steps[0].Dest)
			} // Crash before recording the completed unlink.
			if e := s.journal(p); e != nil {
				t.Fatal(e)
			}
			reopened, e := newStudio(s.dir)
			if e != nil {
				t.Fatal(e)
			}
			rows := reopened.history()
			if len(rows) != 1 {
				t.Fatal("lost recovery record")
			}
			p = rows[0]
			for i, st := range p.Steps {
				_, e := os.Stat(st.Source)
				if phase == "deleting" && i == 0 {
					if !os.IsNotExist(e) {
						t.Fatal("deleted file reappeared")
					}
				} else if e != nil {
					t.Fatal("remaining file was not restored", e)
				}
			}
			if phase == "deleting" && (p.Status != "partially deleted" || len(p.Deletion.Removed) != 1) || phase == "applying" && p.Status != "rolled back" {
				t.Fatal("incorrect restart recovery", p.Status)
			}
		})
	}
}

func TestPermanentDeleteRollbackNeverOverwritesConflict(t *testing.T) {
	s, ids := deletionFixture(t, 2, 0)
	p, _ := s.permanentPlan(ids)
	first := p.Steps[0]
	p, e := s.applyFileDeletion(context.Background(), p.ID, func(d, total int, message string) error {
		if strings.HasPrefix(message, "Preparing deletion:") && d == 3 {
			os.WriteFile(first.Source, []byte("new external file"), 0600)
			return context.Canceled
		}
		return nil
	})
	if e == nil || p.Status != "recovery required" {
		t.Fatal("recovery conflict was hidden", e)
	}
	b, _ := os.ReadFile(first.Source)
	if string(b) != "new external file" {
		t.Fatal("overwrote external file")
	}
	b, _ = os.ReadFile(first.Dest)
	if string(b) != "video fixture" {
		t.Fatal("lost staged original")
	}
	os.Rename(first.Source, first.Source+".external")
	j, e := s.startDeletionRestore(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	job := finishNewJob(t, s, j)
	if job.Status != "complete" {
		t.Fatal(job.Error)
	}
	b, _ = os.ReadFile(first.Source)
	if string(b) != "video fixture" {
		t.Fatal("remaining original was not restored")
	}
}

func TestPermanentDeleteProtectedPathsAndSymlinks(t *testing.T) {
	s, ids := deletionFixture(t, 1, 0)
	p, _ := s.permanentPlan(ids)
	outside := t.TempDir()
	put(t, outside, "Keep.txt", []byte("keep"))
	if e := os.Symlink(outside, filepath.Join(s.config.Media, ".wlstudio-recovery")); e != nil {
		t.Skip(e)
	}
	if _, e := s.commitReviewed(p.ID); e == nil {
		t.Fatal("followed staging symlink")
	}
	b, _ := os.ReadFile(filepath.Join(outside, "Keep.txt"))
	if string(b) != "keep" {
		t.Fatal("outside file touched")
	}
	if _, e := s.permanentPlan([]string{"assets:CustomAssets/Pack/Models/test.obj"}); e == nil {
		t.Fatal("protected CustomAssets accepted")
	}
	bad := p
	bad.Steps = append([]Step(nil), p.Steps...)
	bad.Steps[0].Dest = filepath.Join(outside, "Keep.txt")
	if e := validateFileDeletion(bad); e == nil {
		t.Fatal("out-of-bound record accepted")
	}
}

func TestPermanentDeletePreviewJobCanResumeReview(t *testing.T) {
	s, ids := deletionFixture(t, 3, 0)
	j, e := s.startDeletePreview(ids)
	if e != nil {
		t.Fatal(e)
	}
	done := finishNewJob(t, s, j)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	b, _ := json.Marshal(done.Result)
	if !strings.Contains(string(b), `"permanent":true`) || strings.Contains(string(b), `Identities`) {
		t.Fatal("invalid client result")
	}
}

func TestPermanentDeleteInterruptedPurgeConflictCanBeRecoveredLater(t *testing.T) {
	s, ids := deletionFixture(t, 3, 0)
	p, _ := s.permanentPlan(ids)
	p.Status, p.Deletion.Purging = "deleting", true
	for _, st := range p.Steps {
		os.MkdirAll(filepath.Dir(st.Dest), 0700)
		if e := renameDirectoryNoReplace(st.Source, st.Dest); e != nil {
			t.Fatal(e)
		}
	}
	os.Remove(p.Steps[0].Dest) // Crash before recording this completed deletion.
	os.WriteFile(p.Steps[2].Source, []byte("new external file"), 0600)
	s.journal(p)
	reopened, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	if reopened.history()[0].Status != "recovery required" {
		t.Fatal("hidden occupied original")
	}
	os.Rename(p.Steps[2].Source, p.Steps[2].Source+".external")
	j, e := reopened.startDeletionRestore(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	if done := finishNewJob(t, reopened, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	result := reopened.history()[0]
	if result.Status != "partially deleted" || len(result.Deletion.Removed) != 1 {
		t.Fatal("lost interrupted unlink phase")
	}
	for _, st := range p.Steps[1:] {
		if b, e := os.ReadFile(st.Source); e != nil || string(b) != "video fixture" {
			t.Fatal("remaining file not recovered", e)
		}
	}
}

func TestPermanentDeleteDisconnectedDriveDoesNotBlockAppStartup(t *testing.T) {
	s, ids := deletionFixture(t, 1, 0)
	p, _ := s.permanentPlan(ids)
	p.Status = "applying"
	os.MkdirAll(filepath.Dir(p.Steps[0].Dest), 0700)
	renameDirectoryNoReplace(p.Steps[0].Source, p.Steps[0].Dest)
	s.journal(p)
	if e := os.Rename(s.config.Media, s.config.Media+".offline"); e != nil {
		t.Fatal(e)
	}
	reopened, e := newStudio(s.dir)
	if e != nil {
		t.Fatal("offline drive blocked startup", e)
	}
	if reopened.history()[0].Status != "recovery required" {
		t.Fatal("missing drive not explained")
	}
	os.Rename(s.config.Media+".offline", s.config.Media)
	j, e := reopened.startDeletionRestore(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	if done := finishNewJob(t, reopened, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if _, e = os.Stat(p.Steps[0].Source); e != nil {
		t.Fatal("reconnected file not recovered", e)
	}
}
