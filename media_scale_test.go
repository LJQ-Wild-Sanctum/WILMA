package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestLabelCatalogPersistsChoicesAndRetainsAssignments(t *testing.T) {
	s := fixture(t)
	id := "collections:Collections/Characters/Hero.json"
	key := s.metaKey("collections", id)
	s.config.Metadata[key] = Meta{Creator: "Already assigned", Project: "Comic one", Tags: "animated, custom"}
	s.migrateLabelCatalog()
	if !containsValue(s.config.LabelCatalog["creator"], "Already assigned") || !containsValue(s.config.LabelCatalog["project"], "Comic one") {
		t.Fatal(s.config.LabelCatalog)
	}
	if e := s.saveLabelCatalog("creator", []string{"  New creator ", "new CREATOR", "Other"}); e != nil {
		t.Fatal(e)
	}
	if s.config.Metadata[key].Creator != "Already assigned" {
		t.Fatal("Editing choices changed a file assignment")
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	if !containsValue(again.config.LabelCatalog["creator"], "New creator") || again.config.Metadata[key].Project != "Comic one" {
		t.Fatal(again.config)
	}
	if e := s.saveLabelCatalog("unknown", []string{"x"}); e == nil {
		t.Fatal("unsupported list accepted")
	}
	if e := s.saveLabelCatalog("creator", []string{"bad\nname"}); e == nil {
		t.Fatal("embedded line break accepted")
	}
	names := make([]string, 3001)
	for i := range names {
		names[i] = fmt.Sprintf("name%d", i)
	}
	if e := s.saveLabelCatalog("creator", names); e == nil {
		t.Fatal("oversized catalogue accepted")
	}
}
func containsValue(a []string, b string) bool {
	for _, v := range a {
		if v == b {
			return true
		}
	}
	return false
}

func TestMediaAnalysisMoreThan5000ResumesSavedWork(t *testing.T) {
	if !mediaToolsAvailable("") {
		t.Skip("ffmpeg unavailable")
	}
	s := fixture(t)
	const count = 5101
	items := make([]Item, 0, count)
	for n := 0; n < count; n++ {
		name := fmt.Sprintf("Image%05d.png", n)
		p := filepath.Join(s.config.Media, name)
		if e := os.WriteFile(p, []byte("fixture; dimensions already read by index"), 0600); e != nil {
			t.Fatal(e)
		}
		st, _ := os.Stat(p)
		items = append(items, Item{ID: "media:" + name, Kind: "media", Path: name, Name: name, Ext: ".png", Size: st.Size(), Modified: st.ModTime().UnixMilli(), Width: 1200, Height: 2000})
	}
	snap := s.snapshot()
	snap.items = items
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	_, e := s.runMediaAnalysisWithOptions(context.Background(), snap, nil, false, MediaAnalysisOptions{Mode: "details"}, func(d, total int, msg string) error {
		if d >= 125 {
			return context.Canceled
		}
		return nil
	})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	saved := len(again.mediaCache)
	if saved < 125 || saved >= count {
		t.Fatalf("partial cache not saved: %d", saved)
	}
	seenMax := 0
	r, e := again.runMediaAnalysisWithOptions(context.Background(), snap, nil, false, MediaAnalysisOptions{Mode: "details"}, func(d, total int, msg string) error {
		if total != count {
			t.Fatalf("wrong whole-library total %d", total)
		}
		seenMax = max(d, seenMax)
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if r["checked"] != count || r["reused"] != saved || seenMax != count {
		t.Fatal(r, seenMax, saved)
	}
	reloaded, e := newStudio(s.dir)
	if e != nil || len(reloaded.mediaCache) != count {
		t.Fatal("completed cache missing", e, len(reloaded.mediaCache))
	}
}
func TestIndexedVisualCandidatesMatchBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	entries := []mediaVersionCandidate{}
	for n := 0; n < 70; n++ {
		hashes := []string{}
		for i := 0; i < 6; i++ {
			hashes = append(hashes, fmt.Sprintf("%016x:708090", rng.Uint64()))
		}
		a := mediaVersionCandidate{Item{ID: fmt.Sprintf("%d", n), Ext: ".mp4"}, MediaDetails{Width: 640, Height: 360, Duration: float64(6 + n%4), Fingerprints: hashes}}
		entries = append(entries, a)
		if n%2 == 0 {
			b := a
			b.item.ID += "-alternate"
			b.details.Fingerprints = append([]string{}, hashes...)
			for f := range hashes {
				v := parseMediaFingerprint(hashes[f])
				b.details.Fingerprints[f] = fmt.Sprintf("%016x:708090", v.hash^0x01010101010101)
			}
			if n%4 == 0 {
				b.details.Fingerprints[0] = ""
			}
			entries = append(entries, b)
		}
	}
	actual, truncated, e := findMediaVersions(context.Background(), entries, func(int, string) error { return nil })
	if e != nil || truncated {
		t.Fatal(e, truncated)
	}
	key := func(a, b string) string { v := []string{a, b}; sort.Strings(v); return strings.Join(v, "|") }
	got, want := []string{}, []string{}
	for _, p := range actual {
		got = append(got, key(p["a"].(string), p["b"].(string)))
	}
	for i, a := range entries {
		for _, b := range entries[i+1:] {
			if math.Abs(a.details.Duration-b.details.Duration) > .35 {
				continue
			}
			valid, matches := 0, 0
			for n, x := range a.details.Fingerprints {
				y := b.details.Fingerprints[n]
				if x != "" && y != "" {
					valid++
					if fingerprintsMatch(x, y) {
						matches++
					}
				}
			}
			if valid >= 4 && matches >= 4 && float64(matches)/float64(valid) >= .8 {
				want = append(want, key(a.item.ID, b.item.ID))
			}
		}
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) || len(got) != 35 {
		t.Fatal("indexed comparison changed accepted candidates", len(got), len(want))
	}
}
func TestVisualCandidateIndexScalesAndRemainsCancellable(t *testing.T) {
	rng := rand.New(rand.NewSource(29))
	entries := make([]mediaVersionCandidate, 9000)
	for n := range entries {
		entries[n] = mediaVersionCandidate{Item{ID: fmt.Sprintf("image:%d", n), Ext: ".png"}, MediaDetails{Fingerprints: []string{fmt.Sprintf("%016x:708090", rng.Uint64())}}}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pairs, _, e := findMediaVersions(ctx, entries, func(int, string) error { return nil })
	if e != nil || len(pairs) != 0 {
		t.Fatal(e, len(pairs))
	}
	_, _, e = findMediaVersions(context.Background(), entries, func(n int, _ string) error {
		if n == 100 {
			return context.Canceled
		}
		return nil
	})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
