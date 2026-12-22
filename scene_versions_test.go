package main

import (
	"os"
	"path/filepath"
	"testing"
)

func sceneVersionFixture(t *testing.T) (*Studio, []string) {
	t.Helper()
	s := fixture(t)
	ids := []string{}
	for _, name := range []string{"Harbour v1", "Harbour v2"} {
		rel := "MySaves/Showroom/Projects/" + name
		put(t, s.config.Library, rel+".json", []byte(`{"level":"Showroom","props":[]}`))
		put(t, s.config.Library, rel+".PNG", []byte("paired preview"))
		id := "scenes:" + rel + ".json"
		ids = append(ids, id)
		s.config.Metadata[s.metaKey("scenes", id)] = Meta{Creator: "Keep creator", Notes: "Keep notes", Favorite: true}
	}
	s.doScan(s.config)
	return s, ids
}

func TestSceneVersionGroupsPersistWithoutEditingSaves(t *testing.T) {
	s, ids := sceneVersionFixture(t)
	before, _ := os.ReadFile(filepath.Join(s.config.Library, "MySaves/Showroom/Projects/Harbour v1.json"))
	if err := s.setSceneVersions(ids, "Harbour", "group"); err != nil {
		t.Fatal(err)
	}
	a, _ := s.get(ids[0])
	b, _ := s.get(ids[1])
	if a.Meta.VersionGroup == "" || a.Meta.VersionGroup != b.Meta.VersionGroup || a.Meta.VersionName != "Harbour" || a.Meta.Creator != "Keep creator" || !a.Meta.Favorite {
		t.Fatal("explicit grouping lost metadata", a.Meta, b.Meta)
	}
	readSame(t, s.config.Library, "MySaves/Showroom/Projects/Harbour v1.json", string(before))
	if err := s.setSceneVersions(ids[:1], "", "separate"); err != nil {
		t.Fatal(err)
	}
	restarted, err := newStudio(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	m := restarted.config.Metadata[restarted.metaKey("scenes", ids[0])]
	if !m.VersionSeparate || m.VersionGroup != "" || m.Notes != "Keep notes" {
		t.Fatal("exclusion or prior labels lost at restart", m)
	}
	if err := s.setSceneVersions(ids, "Harbour", "group"); err != nil {
		t.Fatal(err)
	}
	a, _ = s.get(ids[0])
	if a.Meta.VersionSeparate {
		t.Fatal("manual grouping did not clear exclusion")
	}
}

func TestSceneVersionMovePreviewTransactionAndUndo(t *testing.T) {
	s, ids := sceneVersionFixture(t)
	dest := "MySaves/Showroom/Organised/Harbour"
	j, err := s.startSceneVersionMove(ids, dest, "Harbour", nil)
	if err != nil {
		t.Fatal(err)
	}
	job := awaitJob(t, s, j.ID)
	if job.Status != "complete" {
		t.Fatal(job.Error)
	}
	p := job.Result["plan"].(Plan)
	if len(p.Steps) != 4 || len(p.MetaAfter) != 2 {
		t.Fatal("scene thumbnails were not paired", p)
	}
	if _, err := os.Stat(filepath.Join(s.config.Library, filepath.FromSlash(dest))); !os.IsNotExist(err) {
		t.Fatal("preview created a destination folder", err)
	}
	if it, _ := s.get(ids[0]); it.Meta.VersionGroup != "" {
		t.Fatal("preview changed the live labels")
	}
	if _, err := s.commit(p.ID); err != nil {
		t.Fatal(err)
	}
	first, _ := s.get("scenes:" + dest + "/Harbour v1.json")
	second, _ := s.get("scenes:" + dest + "/Harbour v2.json")
	if first.Meta.VersionGroup == "" || first.Meta.VersionGroup != second.Meta.VersionGroup || first.Meta.Notes != "Keep notes" {
		t.Fatal("move lost the group or original metadata", first.Meta, second.Meta)
	}
	readSame(t, s.config.Library, dest+"/Harbour v1.PNG", "paired preview")
	key := s.metaKey("scenes", first.ID)
	changed := first.Meta
	changed.Notes = "A later edit"
	s.config.Metadata[key] = changed
	if err := s.undo(p.ID); err == nil {
		t.Fatal("undo overwrote newer scene metadata")
	}
	s.config.Metadata[key] = first.Meta
	if err := s.undo(p.ID); err != nil {
		t.Fatal(err)
	}
	first, _ = s.get(ids[0])
	if first.Meta.VersionGroup != "" || first.Meta.Notes != "Keep notes" {
		t.Fatal("undo did not restore the original metadata", first.Meta)
	}
	readSame(t, s.config.Library, "MySaves/Showroom/Projects/Harbour v1.PNG", "paired preview")
}

func TestSceneVersionMoveConflictsAndWorldProtection(t *testing.T) {
	s, ids := sceneVersionFixture(t)
	dest := "MySaves/Showroom/Taken"
	put(t, s.config.Library, dest+"/Harbour v1.json", []byte("existing"))
	j, err := s.startSceneVersionMove(ids, dest, "Harbour", nil)
	if err != nil {
		t.Fatal(err)
	}
	job := awaitJob(t, s, j.ID)
	p := job.Result["plan"].(Plan)
	if p.Status != "conflicts" || p.ID != "" || len(s.plans) != 0 || job.Result["versionName"] != "Harbour" {
		t.Fatal("conflict was not a read-only review", p, job.Result)
	}
	j, err = s.startSceneVersionMove(ids, dest, "Harbour", map[string]string{ids[0]: "keepboth"})
	if err != nil {
		t.Fatal(err)
	}
	job = awaitJob(t, s, j.ID)
	if job.Status != "complete" {
		t.Fatal(job.Error)
	}
	p = job.Result["plan"].(Plan)
	if _, err = s.commit(p.ID); err != nil {
		t.Fatal(err)
	}
	readSame(t, s.config.Library, dest+"/Harbour v1.json", "existing")
	readSame(t, s.config.Library, dest+"/Harbour v1 (2).PNG", "paired preview")
	for _, folder := range []string{"MySaves/NewWildLifeMap/Harbour", "CustomAssets/Harbour", "MySaves/Showroom", "MySaves/Showroom/../../Collections"} {
		if _, err := s.startSceneVersionMove(ids, folder, "Harbour", nil); err == nil {
			t.Fatal("protected destination accepted", folder)
		}
	}
}

func TestSceneVersionGroupsRejectInvalidSelectionAndSaveFailure(t *testing.T) {
	s, ids := sceneVersionFixture(t)
	for _, selected := range [][]string{ids[:1], {ids[0], ids[0]}, {ids[0], "collections:Collections/Characters/Hero.json"}, {ids[0], "scenes:MySaves/OldWildLifeMap/Legacy.json"}} {
		if err := s.setSceneVersions(selected, "Group", "group"); err == nil {
			t.Fatal("invalid group accepted", selected)
		}
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "settings.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.setSceneVersions(ids, "Group", "group"); err == nil {
		t.Fatal("failed write accepted")
	}
	for _, id := range ids {
		it, _ := s.get(id)
		if it.Meta.VersionGroup != "" || s.config.Metadata[s.metaKey("scenes", id)].VersionGroup != "" {
			t.Fatal("failed save committed labels")
		}
	}
}

func TestSceneVersionPartialMoveKeepsConfirmedGroupAcrossFolders(t *testing.T) {
	s, ids := sceneVersionFixture(t)
	if err := s.setSceneVersions(ids, "Harbour", "group"); err != nil {
		t.Fatal(err)
	}
	before, _ := s.get(ids[0])
	dest := "MySaves/Showroom/Sorted"
	j, err := s.startSceneVersionMove(ids, dest, "Harbour", map[string]string{ids[0]: "skip"})
	if err != nil {
		t.Fatal(err)
	}
	job := awaitJob(t, s, j.ID)
	if job.Status != "complete" {
		t.Fatal(job.Error)
	}
	p := job.Result["plan"].(Plan)
	if _, err := s.commit(p.ID); err != nil {
		t.Fatal(err)
	}
	a, _ := s.get(ids[0])
	b, _ := s.get("scenes:" + dest + "/Harbour v2.json")
	if a.Meta.VersionGroup != before.Meta.VersionGroup || a.Meta.VersionGroup != b.Meta.VersionGroup {
		t.Fatal("partial move split a confirmed group", a.Meta, b.Meta)
	}
}
