package main

import (
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFivePreviewConflictBeforeUndo(t *testing.T) {
	for _, which := range []string{"removed", "changed", "renamed"} {
		t.Run(which, func(t *testing.T) {
			s := fixture(t)
			p, e := s.plan("duplicate", []string{"collections:Collections/Characters/Hero.json"}, "Copy", "", "")
			auditOK(t, e)
			_, e = s.commitReviewed(p.ID)
			auditOK(t, e)
			if len(p.Steps) != 2 {
				t.Fatal("expected JSON plus preview")
			}
			preview := p.Steps[1].Source
			switch which {
			case "removed":
				auditOK(t, os.Remove(preview))
			case "changed":
				auditOK(t, os.WriteFile(preview, []byte("replaced data"), 0600))
			case "renamed":
				auditOK(t, os.Rename(preview, preview+".old"))
			}
			if s.undo(p.ID) == nil {
				t.Fatal("ambiguous pair accepted")
			}
			for _, st := range p.Steps {
				_, e = verifyVersion(st.Dest, st.Hash)
				auditOK(t, e)
			}
			if s.history()[0].Status != "complete" {
				t.Fatal("undo started despite conflict")
			}
		})
	}
}
func TestFiveJPEGSourceReuse(t *testing.T) {
	s := inboxFixture(t)
	path := filepath.Join(t.TempDir(), "Shot.jpg")
	write := func(width int) {
		f, e := os.Create(path)
		auditOK(t, e)
		auditOK(t, jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, width, 26)), nil))
		auditOK(t, f.Close())
	}
	write(32)
	old, e := fileHash(path)
	auditOK(t, e)
	preview := previewImport(t, s, importRequestFor(t, s, path))
	done := commitImport(t, s, preview)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	write(50)
	changed, e := fileHash(path)
	auditOK(t, e)
	if changed == old {
		t.Fatal("fixture")
	}
	j, e := s.startMediaImportUndo(done.Result["undo"].(string))
	auditOK(t, e)
	if waitEditorJob(t, s, j).Status != "failed" {
		t.Fatal("Undo proceeded")
	}
	_, e = verifyVersion(preview.Rows[0].Destination, old)
	auditOK(t, e)
	_, e = verifyVersion(path, changed)
	auditOK(t, e)
}
func TestFiveInterruptedMoveResumesAfterConflict(t *testing.T) {
	s := inboxFixture(t)
	auditOK(t, s.save())
	src := incomingPNG(t, t.TempDir(), "A.png", 31, 41)
	id := uid()
	h, e := fileHash(src)
	auditOK(t, e)
	stage := filepath.Join(s.config.Media, ".wlstudio-incoming-"+id+"-0.part")
	step := Step{Source: src, SourceRoot: filepath.Dir(src), DestRoot: s.config.Media, Dest: filepath.Join(s.config.Media, "A.png"), Hash: h, ImportStage: stage}
	auditOK(t, s.journal(Plan{ID: id, Action: "mediaimport", Status: "applying", MediaImport: &MediaImportChange{Mode: "move", Root: s.config.Media}, Steps: []Step{step}}))
	auditOK(t, os.Rename(src, stage))
	auditOK(t, os.WriteFile(src, []byte("second"), 0600))
	for i := 0; i < 2; i++ {
		s, e = newStudio(s.dir, true)
		auditOK(t, e)
		j, e := s.startStartupRecovery(id)
		auditOK(t, e)
		done := waitEditorJob(t, s, j)
		if i == 0 {
			if done.Status != "failed" || !strings.Contains(done.Error, src) {
				t.Fatal(done)
			}
			auditOK(t, os.Rename(src, src+".second"))
		} else {
			if done.Status != "complete" {
				t.Fatal(done)
			}
			waitFolderScan(t, s)
		}
	}
	for i := 0; i < 2; i++ {
		s, e = newStudio(s.dir, true)
		auditOK(t, e)
		if len(s.startupRecovery) != 0 || wsGet(t, src+".second") != "second" {
			t.Fatal("recovery not stable")
		}
		_, e = verifyVersion(src, h)
		auditOK(t, e)
	}
}
