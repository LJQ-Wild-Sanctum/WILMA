package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBatchTriage(t *testing.T) {
	root := t.TempDir()
	asset := InstallFile{Kind: "assets", Rel: "CustomAssets/Sky/mesh.obj", Hash: "11"}
	build := func(name string) InstallPackage {
		return InstallPackage{ID: name, New: 1, Folder: "Collections", SaveName: name + ".json", HasPreview: true, Files: []InstallFile{{Kind: "collections", Rel: name + ".json", Hash: name}}}
	}
	a, b, c, d, e, f, g, h := build("a"), build("b"), build("c"), build("d"), build("e"), build("f"), build("g"), build("h")
	a.Refs = []string{"Sky/mesh.obj"}
	b.Files = append(b.Files, asset)
	c.Files = append(c.Files, asset)
	d.Error = "Broken"
	e.Updated = 1
	f.New = 0
	g.Refs = []string{"../outside.png"}
	h.Refs = []string{"People/missing.jpg"}
	session := InstallSession{Root: root, Packages: []InstallPackage{a, b, c, d, e, f, g, h}}
	check := func(expected string) {
		t.Helper()
		rows, err := assessInstallBatch(context.Background(), &session)
		if err != nil {
			t.Fatal(err)
		}
		for i, key := range expected {
			want := map[rune]string{'n': "new", 'c': "conflict", 'b': "blocked", 'i': "installed", 'm': "missing", 'r': "check", 'e': "elsewhere"}[key]
			id := session.Packages[i].ID
			if have := rows[id]; have.Group != want {
				t.Fatalf("%s: %v, want %s", id, have, want)
			}
		}
	}
	check("nnnbcimm")
	session.Packages[2].Files[1].Hash = "22"
	check("mccbcimm")
	session.Packages[2].Files[1].Hash = "11"
	session.Packages[1].Refs = []string{"People/missing.jpg"}
	session.Packages[2].AlsoInstalled = []string{"Collections/Elsewhere"}
	check("mmebcimm")
	if err := os.MkdirAll(filepath.Join(root, "CustomAssets", "People"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CustomAssets", "People", "missing.jpg"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	check("nnebcimn")
	session.Packages[1].AllowChecksum = true
	check("mrebcimn")
	session.Packages[0].Files[0].Rel = "h.json"
	check("crebcimc")
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := assessInstallBatch(ctx, &session); err != context.Canceled {
		t.Fatal(err)
	}
}
