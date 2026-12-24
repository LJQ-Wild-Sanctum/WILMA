package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func fixtureStill(t *testing.T, src image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestPrivateVariantSafety(t *testing.T) {
	c := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			c.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 190, 255})
		}
	}
	src := fixtureStill(t, c)
	x := Item{Kind: "assets", Name: "Stone_BaseColor", Ext: ".png"}
	q := variantRequest{Format: "jpg", Quality: 92}
	p, err := makeVariant(x, src, q)
	if err != nil {
		t.Fatal(err)
	}
	if !p.CanJPEG || p.After >= p.Before {
		t.Fatal("expected a smaller JPEG")
	}
	if _, err = jpeg.Decode(bytes.NewReader(p.data)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	original := filepath.Join(dir, "Stone_BaseColor.png")
	if err = os.WriteFile(original, src, 0600); err != nil {
		t.Fatal(err)
	}
	a, err := variantSave(dir, p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := variantSave(dir, p)
	if err != nil || a == b {
		t.Fatal("overwriting output", err)
	}
	for path, data := range map[string][]byte{original: src, a: p.data, b: p.data} {
		got, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(got, data) {
			t.Fatal("wrong bytes", path)
		}
	}
	p.After = p.Before
	if _, e := variantSave(dir, p); e == nil {
		t.Fatal("exported without savings")
	}
	for _, name := range []string{"Rock_Normal", "Rock_BaseColor_ORM", "Rock_BaseColor_Alpha", "Map", "Metalness", "Stone_Roughness", "Rock_AO"} {
		x.Name = name
		if _, e := makeVariant(x, src, q); e == nil {
			t.Fatal("unknown or material texture permitted", name)
		}
	}
	x.Name = "Brick_Albedo"
	c.SetNRGBA(1, 1, color.NRGBA{255, 0, 0, 0})
	transparent := fixtureStill(t, c)
	palette := fixtureStill(t, image.NewPaletted(image.Rect(0, 0, 7, 9), color.Palette{color.White, color.Black}))
	for _, bad := range [][]byte{transparent, palette, src[:55], []byte("not an image")} {
		if _, e := makeVariant(x, bad, q); e == nil {
			t.Fatal("unsafe JPEG permitted")
		}
	}
	q.Format = "png"
	p, err = makeVariant(x, transparent, q)
	if err != nil || p.CanJPEG {
		t.Fatal("alpha check", err)
	}
	img, err := png.Decode(bytes.NewReader(p.data))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := img.At(1, 1).RGBA(); a != 0 {
		t.Fatal("lost alpha")
	}
}
func TestPrivateResize(t *testing.T) {
	c := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	c.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	c.SetNRGBA(1, 0, color.NRGBA{0, 255, 0, 0})
	c.SetNRGBA(2, 0, color.NRGBA{0, 0, 255, 255})
	out := shrinkVariant(c, 2, 1).(*image.NRGBA)
	if out.NRGBAAt(0, 0) != (color.NRGBA{255, 0, 0, 170}) || out.NRGBAAt(1, 0) != (color.NRGBA{0, 0, 255, 170}) {
		t.Fatal(out.Pix)
	}
	if w, h := variantSize(4096, 2048, 1024); w != 1024 || h != 512 {
		t.Fatal(w, h)
	}
}
