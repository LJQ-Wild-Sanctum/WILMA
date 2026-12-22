package main

import (
	"encoding/json"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Display-only cache. Every scan still enumerates and stats the connected library.
type ImageDimensions struct {
	Animation string  `json:"animation,omitempty"`
	Frames    int     `json:"frames,omitempty"`
	Duration  float64 `json:"duration,omitempty"`
	Size      int64   `json:"size"`
	Modified  int64   `json:"modified"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
}

func (s *Studio) loadImageCache() {
	s.imageCache = map[string]ImageDimensions{}
	f, err := os.Open(filepath.Join(s.dir, "image-index-cache.json"))
	if err != nil {
		return
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return
	}
	cache := map[string]ImageDimensions{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return
		}
		name, ok := key.(string)
		if !ok {
			return
		}
		var d ImageDimensions
		if decoder.Decode(&d) != nil {
			return
		}
		if d.Size >= 0 && d.Width >= 0 && d.Height >= 0 && d.Width <= 100000 && d.Height <= 100000 {
			cache[name] = d
		}
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') {
		return
	}
	s.imageCache = cache

}
func readImageDimensions(path string, info os.FileInfo) ImageDimensions {
	d := ImageDimensions{Size: info.Size(), Modified: info.ModTime().UnixNano()}
	ext := strings.ToLower(filepath.Ext(path))
	if mayAnimate(ext) {
		d.Width, d.Height, d.Animation, d.Frames, d.Duration = imageContainerDetails(path, info.Size())
		if d.Width > 0 && d.Height > 0 && d.Width <= 100000 && d.Height <= 100000 {
			return d
		}
		d.Width, d.Height, d.Frames, d.Duration = 0, 0, 0, 0
		d.Animation = "unknown"
	} else {
		d.Animation = "still"
	}
	f, err := os.Open(path)
	if err != nil {
		d.Size = -1
		return d
	}
	defer f.Close()
	// Damaged images cannot cause indexing to read gigabytes looking for a header.
	c, _, err := image.DecodeConfig(io.LimitReader(f, 1<<20))
	if err != nil {
		d.Size = -1
	}
	if err == nil && c.Width > 0 && c.Height > 0 && c.Width <= 100000 && c.Height <= 100000 {
		d.Width, d.Height = c.Width, c.Height
		if (strings.HasSuffix(strings.ToLower(path), ".jpg") || strings.HasSuffix(strings.ToLower(path), ".jpeg")) && jpegSwapsDimensions(path) {
			d.Width, d.Height = d.Height, d.Width
		}
	}
	return d
}
