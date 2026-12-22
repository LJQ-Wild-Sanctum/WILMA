package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func dimensionPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	im.Set(0, 0, color.RGBA{12, 50, 20, 255})
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestImageScanCachePersistsAndRefreshesChangedFiles(t *testing.T) {
	s := fixture(t)
	path := "CustomAssets/Pack/Textures/Cache.png"
	put(t, s.config.Library, path, dimensionPNG(t, 11, 7))
	s.doScan(s.config)
	if s.scan.ReadImages != 1 || s.scan.CachedImages != 0 {
		t.Fatal(s.scan.ReadImages, s.scan.CachedImages)
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	reopened, err := newStudio(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	reopened.doScan(reopened.config)
	if reopened.scan.ReadImages != 0 || reopened.scan.CachedImages != 1 {
		t.Fatal("persisted cache not reused", reopened.scan.ReadImages, reopened.scan.CachedImages)
	}
	put(t, s.config.Library, path, dimensionPNG(t, 19, 13))
	full := filepath.Join(s.config.Library, filepath.FromSlash(path))
	now := time.Now().Add(time.Second)
	os.Chtimes(full, now, now)
	reopened.doScan(reopened.config)
	it, err := reopened.get(itemID("assets", path))
	if err != nil || it.Width != 19 || it.Height != 13 || reopened.scan.ReadImages != 1 {
		t.Fatal(it, err)
	}
	if err = os.Remove(full); err != nil {
		t.Fatal(err)
	}
	reopened.doScan(reopened.config)
	if _, err = reopened.get(itemID("assets", path)); err == nil {
		t.Fatal("removed image remained indexed")
	}
	if len(reopened.imageCache) != 0 {
		t.Fatal("removed image remained cached")
	}
}
func TestScanSkipsLinkedFilesFoldersAndPreviewImages(t *testing.T) {
	s := fixture(t)
	outside := t.TempDir()
	put(t, outside, "Outside.json", []byte(`{}`))
	put(t, outside, "Outside.png", dimensionPNG(t, 40, 30))
	targets := []struct{ from, to string }{{filepath.Join(outside, "Outside.json"), filepath.Join(s.config.Library, "Collections/Characters/Linked.json")}, {filepath.Join(outside, "Outside.png"), filepath.Join(s.config.Library, "Collections/Characters/Linked.PNG")}, {outside, filepath.Join(s.config.Library, "CustomAssets/External")}}
	for _, pair := range targets {
		if err := os.Symlink(pair.from, pair.to); err != nil {
			t.Skip(err)
		}
	}
	s.doScan(s.config)
	for _, it := range s.scan.Items {
		if it.Name == "Linked" || it.Folder == "CustomAssets/External" {
			t.Fatal("external link indexed", it)
		}
	}
	if len(s.scan.Warnings) < 3 {
		t.Fatal("links not reported", s.scan.Warnings)
	}
	put(t, s.config.Library, "Collections/Characters/PreviewLink.json", []byte(`{}`))
	if err := os.Symlink(filepath.Join(outside, "Outside.png"), filepath.Join(s.config.Library, "Collections/Characters/PreviewLink.PNG")); err != nil {
		t.Fatal(err)
	}
	s.doScan(s.config)
	it, err := s.get("collections:Collections/Characters/PreviewLink.json")
	if err != nil || it.Preview != "" {
		t.Fatal("linked preview accepted", it, err)
	}
}

func TestCorruptImageCacheIsOptional(t *testing.T) {
	s := fixture(t)
	if err := os.WriteFile(filepath.Join(s.dir, "image-index-cache.json"), []byte("not JSON"), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := newStudio(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.imageCache) != 0 {
		t.Fatal("invalid cache accepted")
	}
}
