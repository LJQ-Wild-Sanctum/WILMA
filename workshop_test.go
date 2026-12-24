package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wsQuiet(string) {}
func wsPut(t *testing.T, root, rel, s string) string {
	t.Helper()
	p := filepath.Join(root, rel)
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
	return p
}

const wsExample = "\xef\xbb\xbf" + `{ "number": 9007199254740993, "TexturePath": "Bay (1)/Textures/A.png", "MeshPath":"CustomAssets\\Bay (1)\\Textures\\A.png", "title":"Bay (1)" }`

func wsStart(t *testing.T) (string, string, string, wsPlan) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "SandboxSaveGames")
	for _, name := range []string{"Bay", "Bay (1)", "Bay (2)"} {
		data := "text"
		if name == "Bay (2)" {
			data = "diff"
		}
		wsPut(t, root, "CustomAssets/"+name+"/Textures/A.png", data)
	}
	f := wsPut(t, root, "MySaves/Showroom/House.json", wsExample)
	ctx := context.Background()
	list, e := wsDuplicates(ctx, root, wsQuiet)
	if e != nil || len(list) != 1 || list[0].From != "Bay (1)" || list[0].To != "Bay" {
		t.Fatal(e, list)
	}
	p, e := wsReview(ctx, root, "Bay (1)", "Bay", wsQuiet)
	if e != nil || len(p.Reasons) != 0 || p.Refs != 2 || len(p.Changes) != 1 {
		t.Fatal(e, p)
	}
	p.ID = uid()
	return root, t.TempDir(), f, p
}
func wsGet(t *testing.T, file string) string {
	t.Helper()
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func TestWorkshopMerge(t *testing.T) {
	root, dir, f, p := wsStart(t)
	if e := wsApply(dir, p, wsQuiet); e != nil {
		t.Fatal(e)
	}
	expected := strings.Replace(wsExample, "Bay (1)", "Bay", 2)
	if wsGet(t, f) != expected {
		t.Fatal("unrelated JSON changed")
	}
	if _, e := os.Stat(filepath.Join(root, "CustomAssets", "Bay (1)")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	rec, e := wsReadPlan(dir, root, p.ID)
	if e != nil || !rec.Done {
		t.Fatal(e)
	}
	wsPut(t, root, p.Changes[0].Path, "{}")
	if wsUndo(dir, rec, wsQuiet) == nil || wsGet(t, f) != "{}" {
		t.Fatal("overwrote a later edit")
	}
	wsPut(t, root, p.Changes[0].Path, expected)
	if e = wsUndo(dir, rec, wsQuiet); e != nil || wsGet(t, f) != wsExample {
		t.Fatal(e)
	}
	if wsGet(t, filepath.Join(root, "CustomAssets/Bay (1)/Textures/A.png")) != "text" {
		t.Fatal("missing asset")
	}
}
func TestWorkshopBlockUncertain(t *testing.T) {
	root, _, _, _ := wsStart(t)
	for _, v := range []string{`{"x":"D:/CustomAssets/Bay (1)/Textures/A.png"}`, `{"x":"Bay (1)/unknown.obj"}`, `{"Bay (1)/Textures/A.png":1}`, "{"} {
		wsPut(t, root, "Collections/Other.json", v)
		p, e := wsReview(context.Background(), root, "Bay (1)", "Bay", wsQuiet)
		if e == nil && len(p.Reasons) == 0 {
			t.Fatal(v)
		}
	}
	wsPut(t, root, "Collections/Other.json", `{}`)
	wsPut(t, root, "CustomAssets/Bay (1)/Textures/A.png", "xxxx")
	if _, e := wsReview(context.Background(), root, "Bay (1)", "Bay", wsQuiet); e == nil {
		t.Fatal("different bytes")
	}
}
func TestWorkshopInterruption(t *testing.T) {
	root, dir, f, p := wsStart(t)
	inserted := false
	err := wsApply(dir, p, func(s string) {
		if !inserted && strings.HasPrefix(s, "Updating ") {
			inserted = true
			wsPut(t, root, "Collections/New.json", wsExample)
		}
	})
	if err == nil || !inserted || wsGet(t, f) != wsExample {
		t.Fatal("should roll back", err)
	}
	if _, e := os.Stat(filepath.Join(root, "CustomAssets/Bay (1)")); e != nil {
		t.Fatal(e)
	}
}
func TestWorkshopInterruptedJournal(t *testing.T) {
	root, dir, f, p := wsStart(t)
	if e := wsApply(dir, p, wsQuiet); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(wsJournal(dir, p.ID), p); e != nil {
		t.Fatal(e)
	}
	rec, e := wsReadPlan(dir, root, p.ID)
	if e != nil || rec.Done {
		t.Fatal(e)
	}
	if e = wsUndo(dir, rec, wsQuiet); e != nil || wsGet(t, f) != wsExample {
		t.Fatal(e)
	}
}
func TestWorkshop8K(t *testing.T) {
	if testing.Short() {
		t.Skip("full 8K image")
	}
	var b bytes.Buffer
	src := image.NewYCbCr(image.Rect(0, 0, 8192, 8192), image.YCbCrSubsampleRatio420)
	for i := range src.Y {
		src.Y[i] = byte(i * 31)
	}
	if e := jpeg.Encode(&b, src, nil); e != nil {
		t.Fatal(e)
	}
	x := Item{Kind: "assets", Name: "BaseColor", Ext: ".jpeg", Path: "CustomAssets/Bay/Textures/BaseColor.jpeg"}
	q := variantRequest{Format: "jpg", Quality: 92, Limit: 2048}
	plan, e := makeVariant(x, b.Bytes(), q)
	if e != nil || plan.OutWidth != 2048 || plan.OutHeight != 2048 || plan.After >= plan.Before {
		t.Fatal("8K conversion failed", e)
	}
	x.Name = "norm cloth_001_001"
	if _, e = makeVariant(x, b.Bytes(), q); e == nil {
		t.Fatal("normal map was converted")
	}
}
