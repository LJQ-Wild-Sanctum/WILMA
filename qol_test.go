package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultGameFolderDetectionDoesNotCreateOrConnect(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	want := filepath.Join(local, "WildLifeC", "Saved", "SandboxSaveGames")
	r := detectGameFolder()
	if r.Found || r.Path != want {
		t.Fatal(r)
	}
	if _, err := os.Stat(want); !os.IsNotExist(err) {
		t.Fatal("detection created a folder")
	}
	if err := os.MkdirAll(filepath.Join(want, "Collections"), 0700); err != nil {
		t.Fatal(err)
	}
	r = detectGameFolder()
	if !r.Found || len(r.Folders) != 1 || r.Folders[0] != "Collections" {
		t.Fatal(r)
	}
	s := fixture(t)
	before := s.config.Library
	_ = detectGameFolder()
	if s.config.Library != before || s.scan.Running {
		t.Fatal("detection changed connection or started a scan")
	}
}

func TestPreparedPackageNamesLabelsAndUndoKeepArchiveAndAssetPaths(t *testing.T) {
	for _, level := range []string{"", "Showroom"} {
		t.Run(level, func(t *testing.T) {
			s := fixture(t)
			archive := packageFixture(t, "Bikini", level, "o original mesh")
			original, _ := os.ReadFile(archive)
			stored := collectFixture(t, s, archive, "Bikini.wlsave")
			name, folder := "Ready - {name}", "Creators/Studio A"
			if err := s.setPackagePreferences([]string{stored.ID}, PackagePreferences{NamePattern: &name, Folder: &folder, Labels: Meta{Creator: "Studio A", Tags: "Ready", Project: "My series"}}); err != nil {
				t.Fatal(err)
			}
			job, err := s.startInstallPrepare(nil, "", stored.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitInstallJob(t, s, job)
			if finished.Status != "complete" {
				t.Fatal(finished.Error)
			}
			session := finished.Result["session"].(*InstallSession)
			pkg := session.Packages[0]
			if pkg.Error != "" || pkg.Name != "Ready - Bikini" || pkg.Folder != packageSaveBase(pkg.Kind, level)+"/"+folder {
				t.Fatal(pkg)
			}
			p := testInstallPlan(t, s, session, "add")
			if p.Install.LabelChanges != 1 {
				t.Fatal("prepared labels missing from plan")
			}
			if _, err = s.commitInstall(context.Background(), p, installTestProgress); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(s.config.Library, filepath.FromSlash(pkg.Folder), "Ready - Bikini.json")); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(s.config.Library, "CustomAssets", "Bikini", "Models", "mesh.obj")); err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(filepath.Join(s.config.Library, filepath.FromSlash(pkg.Folder), "Ready - Bikini.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(body, []byte("Bikini/Models/mesh.obj")) {
				t.Fatal("renaming rewrote an asset reference")
			}
			key := strings.ToLower(s.config.Library) + "|" + itemID(pkg.Kind, pkg.Folder+"/Ready - Bikini.json")
			if s.config.Metadata[key].Creator != "Studio A" || s.config.Metadata[key].Project != "My series" {
				t.Fatal(s.config.Metadata[key])
			}
			undo, err := s.startInstallUndo(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if r := waitInstallJob(t, s, undo); r.Status != "complete" {
				t.Fatal(r.Error)
			}
			if s.config.Metadata[key] != (Meta{}) {
				t.Fatal("undo retained the installation labels")
			}
			after, _ := os.ReadFile(archive)
			if !bytes.Equal(original, after) {
				t.Fatal("archive changed")
			}
		})
	}
}

func corruptArchiveCRC(t *testing.T, archive, entry string) {
	t.Helper()
	b, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for i := 0; i+46 <= len(b); i++ {
		if binary.LittleEndian.Uint32(b[i:]) == 0x02014b50 {
			n := int(binary.LittleEndian.Uint16(b[i+28:]))
			if i+46+n <= len(b) && string(b[i+46:i+46+n]) == entry {
				binary.LittleEndian.PutUint32(b[i+16:], binary.LittleEndian.Uint32(b[i+16:])^0x31415926)
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("entry not found")
	}
	if err = os.WriteFile(archive, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCRCOverrideIsExplicitAndDoesNotBypassSizeOrJSONErrors(t *testing.T) {
	for _, entry := range []string{"Trusted/Models/mesh.obj", "Trusted/Trusted.json"} {
		t.Run(entry, func(t *testing.T) {
			s := fixture(t)
			archive := packageFixture(t, "Trusted", "", "o trusted")
			corruptArchiveCRC(t, archive, entry)
			strictStage := filepath.Join(t.TempDir(), "strict")
			_, err := inspectInstallPackage(context.Background(), PackageSource{Path: archive, Name: "Trusted.wlsave"}, strictStage, installTestProgress)
			if !errors.Is(err, zip.ErrChecksum) {
				t.Fatal("strict CRC was not blocked", err)
			}
			pkg, err := inspectInstallPackage(context.Background(), PackageSource{Path: archive, Name: "Trusted.wlsave", AllowChecksum: true}, filepath.Join(t.TempDir(), "allowed"), installTestProgress)
			if err != nil || len(pkg.Files) != 5 || !pkg.AllowChecksum || len(pkg.Warnings) == 0 {
				t.Fatal(pkg, err)
			}
			if !strings.Contains(strings.Join(pkg.Warnings, " "), "Checksum warning accepted") {
				t.Fatal("accepted warning not recorded")
			}
			bad := &archiveChecksumReader{Reader: &crcErrorReader{data: []byte("short")}, expected: 999, name: "broken", warnings: &[]string{}}
			buf := make([]byte, 20)
			_, err = bad.Read(buf)
			if !errors.Is(err, zip.ErrChecksum) {
				t.Fatal("wrong decoded size bypassed")
			}
			_ = s
		})
	}
	badJSON := archiveFixture(t, map[string][]byte{"Bad/Bad.json": []byte(`not json`)})
	corruptArchiveCRC(t, badJSON, "Bad/Bad.json")
	if _, err := readPackageManifest(context.Background(), PackageSource{Path: badJSON, Name: "Bad.wlsave", AllowChecksum: true}); err == nil {
		t.Fatal("override accepted invalid JSON")
	}
}

type crcErrorReader struct{ data []byte }

func (r *crcErrorReader) Read(p []byte) (int, error) { return copy(p, r.data), zip.ErrChecksum }

func TestPreparedNamesAndFoldersRejectTraversalWithoutChangingQueue(t *testing.T) {
	s := fixture(t)
	stored := collectFixture(t, s, packageFixture(t, "Safe", "", "mesh"), "Safe.wlsave")
	before, _ := os.ReadFile(filepath.Join(s.dir, "package-library.json"))
	for _, bad := range []string{"../Outside", "A/../../Outside", "C:/Outside", "A/CON"} {
		if err := s.setPackagePreferences([]string{stored.ID}, PackagePreferences{Folder: &bad}); err == nil {
			t.Fatal("unsafe folder accepted", bad)
		}
	}
	badName := "../oops"
	if err := s.setPackagePreferences([]string{stored.ID}, PackagePreferences{NamePattern: &badName}); err == nil {
		t.Fatal("unsafe name accepted")
	}
	after, _ := os.ReadFile(filepath.Join(s.dir, "package-library.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("invalid preferences changed queue")
	}
}

func TestMoreThanSixtyPackagesCanBePreparedTogether(t *testing.T) {
	s := fixture(t)
	ids := []string{}
	for n := 0; n < 65; n++ {
		name := fmt.Sprintf("Pack %03d", n)
		archive := packageFixture(t, name, "", "mesh")
		p := collectFixture(t, s, archive, fmt.Sprintf("Download %03d.wlsave", n))
		ids = append(ids, p.ID)
	}
	job, err := s.startInstallPrepare(nil, "", ids...)
	if err != nil {
		t.Fatal(err)
	}
	r := waitInstallJob(t, s, job)
	if r.Status != "complete" {
		t.Fatal(r.Error)
	}
	session := r.Result["session"].(*InstallSession)
	if len(session.Packages) != 65 {
		t.Fatal("batch was truncated")
	}
	for _, p := range session.Packages {
		if p.Error != "" {
			t.Fatal(p.Error)
		}
	}
	if b, err := json.Marshal(session); err != nil || len(b) == 0 {
		t.Fatal(err)
	}
}

func TestPreparedNameKeepsLiteralTokensFromOriginalName(t *testing.T) {
	s := fixture(t)
	stored := collectFixture(t, s, packageFixture(t, "Literal {n}", "", "mesh"), "Literal.wlsave")
	pattern := "{n} - {name}"
	if err := s.setPackagePreferences([]string{stored.ID}, PackagePreferences{NamePattern: &pattern}); err != nil {
		t.Fatal(err)
	}
	if got := s.packageBook.Items[0].InstallName; got != "1 - Literal {n}" {
		t.Fatal("original name was interpreted as a template", got)
	}
}

func TestLegacyChecksumWarningCanBeReviewedAfterUpgrade(t *testing.T) {
	s := fixture(t)
	stored := collectFixture(t, s, packageFixture(t, "Legacy", "", "mesh"), "Legacy.wlsave")
	s.packageBook.Items[0].Error = "Unable to read Legacy/Legacy.json: zip: checksum error"
	if err := s.savePackageBook(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(s.dir, "package-library.json"))
	s.packageBook = PackageBook{}
	if err := s.loadPackageBook(); err != nil {
		t.Fatal(err)
	}
	if len(s.packageBook.Items) != 1 || s.packageBook.Items[0].ID != stored.ID || !s.packageBook.Items[0].ChecksumError || s.packageBook.Items[0].AllowChecksum {
		t.Fatal("legacy warning was lost or trusted automatically", s.packageBook.Items)
	}
	after, _ := os.ReadFile(filepath.Join(s.dir, "package-library.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("reading the old queue rewrote it")
	}
}

func TestInstallationLabelsRespectChangesAfterReviewAndBeforeUndo(t *testing.T) {
	for _, when := range []string{"before install", "before undo"} {
		t.Run(when, func(t *testing.T) {
			s := fixture(t)
			stored := collectFixture(t, s, packageFixture(t, "Labels", "", "mesh"), "Labels.wlsave")
			if err := s.setPackagePreferences([]string{stored.ID}, PackagePreferences{Labels: Meta{Creator: "Prepared creator"}}); err != nil {
				t.Fatal(err)
			}
			job, err := s.startInstallPrepare(nil, "", stored.ID)
			if err != nil {
				t.Fatal(err)
			}
			r := waitInstallJob(t, s, job)
			if r.Status != "complete" {
				t.Fatal(r.Error)
			}
			p := testInstallPlan(t, s, r.Result["session"].(*InstallSession), "add")
			key := strings.ToLower(s.config.Library) + "|" + itemID("collections", "Collections/Labels.json")
			if when == "before undo" {
				if _, err := s.commitInstall(context.Background(), p, installTestProgress); err != nil {
					t.Fatal(err)
				}
			}
			s.mu.Lock()
			s.config.Metadata[key] = Meta{Creator: "User changed this"}
			s.mu.Unlock()
			if when == "before install" {
				if _, err := s.commitInstall(context.Background(), p, installTestProgress); err == nil {
					t.Fatal("installation overwrote a newer label")
				}
			} else {
				undo, err := s.startInstallUndo(p.ID)
				if err != nil {
					t.Fatal(err)
				}
				if result := waitInstallJob(t, s, undo); result.Status == "complete" {
					t.Fatal("undo overwrote a newer label")
				}
			}
			if s.config.Metadata[key].Creator != "User changed this" {
				t.Fatal("newer label was not preserved")
			}
			_, err = os.Stat(filepath.Join(s.config.Library, "Collections", "Labels.json"))
			if when == "before install" && !os.IsNotExist(err) || when == "before undo" && err != nil {
				t.Fatal("rejected operation changed the save", err)
			}
		})
	}
}
