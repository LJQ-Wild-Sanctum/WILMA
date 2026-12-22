package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArchiveShelfCanGrowPastOneThousandAndRestart(t *testing.T) {
	s := fixture(t)
	for n := 0; n < 1000; n++ {
		s.packageBook.Items = append(s.packageBook.Items, StoredPackage{ID: fmt.Sprintf("legacy-%d", n), Name: fmt.Sprintf("Stored %d", n), Hash: fmt.Sprintf("%064d", n), Path: filepath.Join(s.dir, "old", fmt.Sprint(n)), Labels: Meta{Creator: "Saved creator"}})
	}
	if err := s.savePackageBook(); err != nil {
		t.Fatal(err)
	}
	archive := packageFixture(t, "Beyond the shelf", "", "mesh")
	before, _ := os.ReadFile(archive)
	stored := collectFixture(t, s, archive, "Beyond.wlsave")
	if len(s.packageBook.Items) != 1001 {
		t.Fatal("shelf was capped", len(s.packageBook.Items))
	}
	if err := s.loadPackageBook(); err != nil {
		t.Fatal(err)
	}
	if len(s.packageBook.Items) != 1001 || s.packageBook.Items[1000].ID != stored.ID || s.packageBook.Items[0].Labels.Creator != "Saved creator" {
		t.Fatal("shelf records or labels were lost")
	}
	after, _ := os.ReadFile(archive)
	if !bytes.Equal(before, after) {
		t.Fatal("collection changed the original")
	}
}

func TestMoreThanFiveHundredPackagesPrepareInstallAndUndo(t *testing.T) {
	s := fixture(t)
	ids := make([]string, 0, 501)
	for n := 0; n < 501; n++ {
		name := fmt.Sprintf("Scale %03d", n)
		p := collectFixture(t, s, packageFixture(t, name, "", "mesh"), name+".wlsave")
		ids = append(ids, p.ID)
	}
	folder := "Large selection"
	if err := s.setPackagePreferences(ids, PackagePreferences{Folder: &folder, Labels: Meta{Creator: "Scale creator"}}); err != nil {
		t.Fatal(err)
	}
	job, err := s.startInstallPrepare(nil, "", ids...)
	if err != nil {
		t.Fatal(err)
	}
	r := waitInstallJobWithin(t, s, job, 2*time.Minute)
	if r.Status != "complete" {
		t.Fatal(r.Error)
	}
	session := r.Result["session"].(*InstallSession)
	choices := []InstallChoice{}
	for _, p := range session.Packages {
		if p.Error != "" {
			t.Fatal(p.Error)
		}
		choices = append(choices, InstallChoice{ID: p.ID, Folder: p.Folder, Policy: "add"})
	}
	plan, err := s.buildInstallPlan(context.Background(), session, choices, installTestProgress)
	if err != nil || len(plan.Install.Packages) != 501 || plan.Install.LabelChanges != 501 {
		t.Fatal("large review failed", err)
	}
	if _, err = s.commitInstall(context.Background(), plan, installTestProgress); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Scale 000", "Scale 500"} {
		if _, err := os.Stat(filepath.Join(s.config.Library, "Collections", folder, name+".json")); err != nil {
			t.Fatal(err)
		}
	}
	undo, err := s.startInstallUndo(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result := waitInstallJobWithin(t, s, undo, 2*time.Minute); result.Status != "complete" {
		t.Fatal(result.Error)
	}
	if _, err := os.Stat(filepath.Join(s.config.Library, "Collections", folder, "Scale 500.json")); !os.IsNotExist(err) {
		t.Fatal("the end of the selection was not undone", err)
	}
}

func TestUploadRoutesDoNotStopAtFormerFileCounts(t *testing.T) {
	s := fixture(t)
	archive := packageFixture(t, "Repeated", "", "mesh")
	archiveBytes, _ := os.ReadFile(archive)
	mux := http.NewServeMux()
	s.packageRoutes(mux)
	s.installRoutes(mux)
	s.inboxRoutes(mux)
	for _, test := range []struct {
		path, field, name string
		count             int
		data              []byte
	}{{"/api/packages/upload", "packages", "Repeated.wlsave", 501, archiveBytes}, {"/api/install/upload", "packages", "Repeated.wlsave", 501, archiveBytes}, {"/api/inbox/upload", "media", "Image.png", 51, []byte("image bytes")}} {
		t.Run(test.path, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			for n := 0; n < test.count; n++ {
				part, err := form.CreateFormFile(test.field, test.name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write(test.data); err != nil {
					t.Fatal(err)
				}
			}
			form.Close()
			req := httptest.NewRequest("POST", test.path, &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			if response.Code != 200 {
				t.Fatal(response.Code, response.Body.String())
			}
			var result struct {
				Files int      `json:"files"`
				IDs   []string `json:"ids"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if test.field == "packages" && result.Files != test.count || test.field == "media" && len(result.IDs) != test.count {
				t.Fatal("upload stopped early", result)
			}
		})
	}
}

func TestIncomingMediaShelfAndImportPastFormerLimits(t *testing.T) {
	s := inboxFixture(t)
	for n := 0; n < 10000; n++ {
		s.inboxBook.Items = append(s.inboxBook.Items, IncomingFile{ID: fmt.Sprintf("old-%d", n), Path: filepath.Join(s.dir, "missing", fmt.Sprint(n)+".png"), Name: "Old.png", Kind: "image"})
	}
	paths := []string{}
	incoming := t.TempDir()
	for n := 0; n < 501; n++ {
		paths = append(paths, incomingPNG(t, incoming, fmt.Sprintf("Image %03d.png", n), 1, 1))
	}
	queued, err := s.queueIncomingFiles(paths)
	if err != nil {
		t.Fatal(err)
	}
	ids := queued["ids"].([]string)
	if len(ids) != 501 || len(s.inboxBook.Items) != 10501 {
		t.Fatal("media count was capped")
	}
	listing, err := s.inboxList(context.Background(), "added", "", "", 0, 0)
	if err != nil || len(listing.Items) != 10501 {
		t.Fatal("added media listing was truncated", len(listing.Items), err)
	}
	q := MediaImportRequest{IDs: ids, LibraryID: s.config.MediaLibraries[0].ID, Mode: "copy", Policy: "keepboth", Folder: "Large import"}
	preview := previewImport(t, s, q)
	if preview.Ready != 501 || len(preview.Rows) != 501 {
		t.Fatal("media review was capped", preview.Ready)
	}
	job, err := s.startMediaImportCommit(preview.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result := waitLargeContentJob(t, s, job); result.Status != "complete" {
		t.Fatal(result.Error)
	}
	if _, err := os.Stat(filepath.Join(s.config.Media, "Large import", "Image 500.png")); err != nil {
		t.Fatal(err)
	}
}

func waitLargeContentJob(t *testing.T, s *Studio, job Job) Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		result, err := s.getJob(job.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != "running" {
			return result
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("large content operation timed out")
	return Job{}
}

func TestStreamingWithoutBatchBudgetRetainsCleanupAndArchiveGuards(t *testing.T) {
	dir := t.TempDir()
	data := bytes.Repeat([]byte("streamed data"), 50000)
	dest := filepath.Join(dir, "unbounded.mp4")
	_, size, err := writeInstallStream(context.Background(), bytes.NewReader(data), dest, 0, nil)
	if err != nil || size != int64(len(data)) {
		t.Fatal(err, size)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) {
		t.Fatal("streamed bytes changed")
	}
	bounded := filepath.Join(dir, "bounded.zip")
	if _, _, err := writeInstallStream(context.Background(), bytes.NewReader(data), bounded, 1000, nil); err == nil {
		t.Fatal("per-archive bound was bypassed")
	}
	if _, err := os.Stat(bounded); !os.IsNotExist(err) {
		t.Fatal("failed stream left a partial copy")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancelled := filepath.Join(dir, "cancelled.mp4")
	_, _, err = writeInstallStream(ctx, bytes.NewReader(data), cancelled, 0, func(int64) error { cancel(); return ctx.Err() })
	if err == nil {
		t.Fatal("cancel did not stop streaming")
	}
	if _, err := os.Stat(cancelled); !os.IsNotExist(err) {
		t.Fatal("cancelled stream left a partial copy")
	}
	large := filepath.Join(dir, "large.wlsave")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(installByteLimit + 1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readPackageManifest(context.Background(), PackageSource{Path: large, Name: "large.wlsave"}); err == nil || !strings.Contains(err.Error(), "Archive exceeds") {
		t.Fatal("single-archive guard was lost", err)
	}
}

func TestContentJobsHaveNoFixedDeadlineAndStillCancel(t *testing.T) {
	for _, kind := range []string{"install", "incoming"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture(t)
			deadline := make(chan bool, 1)
			work := func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
				_, hasDeadline := ctx.Deadline()
				deadline <- hasDeadline
				<-ctx.Done()
				return nil, ctx.Err()
			}
			var job Job
			var err error
			if kind == "install" {
				job, err = s.startInstallJob("packagemove", work)
			} else {
				job, err = s.backgroundTask("inboxadd", "Collecting", 0, work)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.getJob(job.ID, true)
			if <-deadline {
				t.Fatal("content job still has a fixed deadline")
			}
			if _, err := s.getJob(job.ID, true); err != nil {
				t.Fatal(err)
			}
			if result := waitLargeContentJob(t, s, job); result.Status != "cancelled" {
				t.Fatal(result.Status, result.Error)
			}
		})
	}
}
