package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupCatalogReadsNewAndLegacyZIPsAndRestores(t *testing.T) {
	s := fixture(t)
	file, err := s.export([]string{"collections:Collections/Characters/Hero.json"}, false)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.backups()
	if err != nil || len(rows) != 1 || rows[0].Error != "" || rows[0].Items != 1 || rows[0].Files != 2 || len(rows[0].Contents) != 2 {
		t.Fatal("backup inventory unavailable", rows, err)
	}
	old := filepath.Join(filepath.Dir(file), "WL-package-legacy.zip")
	if err := os.Rename(file, old); err != nil {
		t.Fatal(err)
	}
	rows, err = s.backups()
	if err != nil || len(rows) != 1 || rows[0].ID != "WL-package-legacy.zip" {
		t.Fatal("older ZIP was not recognised", rows, err)
	}
	root := s.config.Library
	if err := os.Remove(filepath.Join(root, "Collections/Characters/Hero.json")); err != nil {
		t.Fatal(err)
	}
	p, err := s.importPlan(old)
	if err != nil || len(p.Steps) != 1 {
		t.Fatal("restore preview failed", p, err)
	}
	if _, err := s.commit(p.ID); err != nil {
		t.Fatal(err)
	}
	readSame(t, root, "Collections/Characters/Hero.json", `{"props":[{"MeshPath":"Pack/Models/test.obj"}],"characters":[{},{}]}`)
}

func TestBackupCatalogRejectsTraversalLinksAndBadZIPs(t *testing.T) {
	s := fixture(t)
	if rows, err := s.backups(); err != nil || len(rows) != 0 {
		t.Fatal("empty inventory failed", rows, err)
	}
	for _, name := range []string{"../settings.json", "WILMA-backup-../../settings.zip", "another.zip", "WL-package-link/../test.zip", "C:\\WILMA-backup-test.zip"} {
		if _, err := s.backupPath(name); err == nil {
			t.Fatal("unsafe backup reference accepted", name)
		}
	}
	put(t, s.dir, "exports/WILMA-backup-broken.zip", []byte("not a ZIP"))
	put(t, s.dir, "exports/Unrelated.zip", []byte("not a backup"))
	if err := os.Symlink(filepath.Join(s.dir, "exports/WILMA-backup-broken.zip"), filepath.Join(s.dir, "exports/WILMA-backup-link.zip")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.backupPath("WILMA-backup-link.zip"); err == nil {
		t.Fatal("symlink accepted")
	}
	rows, err := s.backups()
	if err != nil || len(rows) != 1 || rows[0].ID != "WILMA-backup-broken.zip" || rows[0].Error == "" {
		t.Fatal("bad or unrelated files misreported", rows, err)
	}
}
