package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateMultiple(t *testing.T) {
	root, dir, f, p := wsStart(t)
	const more = "Bay (3)"
	wsPut(t, root, "CustomAssets/"+more+"/Textures/A.png", "text")
	before := strings.Replace(wsExample, "Bay (1)", more, 1)
	wsPut(t, root, "MySaves/Showroom/House.json", before)
	p, e := wsMany(context.Background(), root, []wsPair{p.Pair, {From: more, To: "Bay"}}, wsQuiet, true)
	if e != nil || len(p.Reasons) > 0 || p.Refs != 2 || len(p.Changes) != 1 {
		t.Fatal(e, p)
	}
	p.ID = uid()
	if e = wsApply(dir, p, wsQuiet); e != nil {
		t.Fatal(e)
	}
	if wsGet(t, f) != strings.Replace(wsExample, "Bay (1)", "Bay", 2) {
		t.Fatal("Wrong replacement")
	}
	rec, e := wsReadPlan(dir, root, p.ID)
	if e != nil || !rec.Done || len(rec.More) != 1 {
		t.Fatal(rec, e)
	}
	if e = wsUndo(dir, rec, wsQuiet); e != nil || wsGet(t, f) != before {
		t.Fatal("Restore", e)
	}
	for _, x := range p.pairs() {
		if wsGet(t, filepath.Join(root, "CustomAssets", x.From, "Textures", "A.png")) != "text" {
			t.Fatal(x)
		}
	}
}
func TestPrivateIndexedLinks(t *testing.T) {
	root, dir, _, _ := wsStart(t)
	s := snapshot{root: root, dir: dir, items: []Item{{Kind: "scenes", ID: "scene", Path: "MySaves/Showroom/House.json", Modified: 3, Size: int64(len(wsExample))}, {Kind: "assets", ID: "file", Path: "CustomAssets/Bay (1)/Textures/A.png"}}}
	for i := 0; i < 4; i++ {
		if i == 2 {
			s.items[0].Modified++
			s.items = s.items[:1]
		}
		r, e := wsLinkCache(context.Background(), s, wsQuiet, i == 3)
		if e != nil || r.Checked != 1 || (r.Reused == 1) != (i == 1) || (len(r.Issues) > 0) != (i >= 2) || (i < 2 && len(r.BySave["scene"]) != 1) {
			t.Fatal(i, e, r)
		}
	}
}
func TestPrivateInGameResize(t *testing.T) {
	root, dir, _, _ := wsStart(t)
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if e := enc.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 2048, 16))); e != nil {
		t.Fatal(e)
	}
	rel := "CustomAssets/New/Textures/Albedo.png"
	f := wsPut(t, root, rel, buf.String())
	st, _ := os.Stat(f)
	s := snapshot{root: root, dir: dir, items: []Item{{Kind: "assets", Name: "Albedo", Ext: ".png", Path: rel, ID: "abc", Width: 2048, Height: 16, Modified: st.ModTime().UnixMilli(), Size: st.Size()}}}
	q := workshopReq{Action: "resize", Format: "same", Quality: 89, Limit: 1024, IDs: []string{"abc"}, Closed: true}
	r, e := resizeRun(context.Background(), s, q, wsQuiet)
	if e != nil || r.Count != 1 {
		t.Fatal(r, e)
	}
	after := wsGet(t, f)
	im, e := png.Decode(strings.NewReader(after))
	if e != nil || im.Bounds().Dx() != 1024 || im.Bounds().Dy() != 8 {
		t.Fatal(e)
	}
	list, e := resizeHistory(s)
	if e != nil || len(list) != 1 || !list[0].Done {
		t.Fatal(list, e)
	}
	wsPut(t, root, rel, "new")
	if e = list[0].restore(s, wsQuiet); e == nil || wsGet(t, f) != "new" {
		t.Fatal("Later edit overwritten")
	}
	wsPut(t, root, rel, after)
	if e = list[0].restore(s, wsQuiet); e != nil || wsGet(t, f) != buf.String() {
		t.Fatal("restore", e)
	}
}
func TestPrivate276Pairs(t *testing.T) {
	root := t.TempDir()
	var pairs []wsPair
	var values []string
	for i := 1; i <= 276; i++ {
		from := fmt.Sprintf("Park (%d)", i)
		pairs = append(pairs, wsPair{From: from, To: "Park"})
		values = append(values, fmt.Sprintf("%q", from+"/A.png"))
		wsPut(t, root, "CustomAssets/"+from+"/A.png", "test")
	}
	wsPut(t, root, "CustomAssets/Park/A.png", "test")
	for i := 0; i < 2295; i++ {
		wsPut(t, root, fmt.Sprintf("MySaves/Showroom/s%d.json", i), "{\"texture\":"+values[i%len(values)]+"}")
	}
	p, e := wsMany(context.Background(), root, pairs, wsQuiet, true)
	if e != nil || len(p.Reasons) != 0 || len(p.Changes) != 2295 || p.Checked != 2295 || p.Refs != 2295 {
		t.Fatal(e, p.Checked, p.Refs, p.Reasons)
	}
}
