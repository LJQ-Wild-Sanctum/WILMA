package main

import (
	"container/heap"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type mediaMatchOptions struct {
	Mode  string
	Limit int
}

func matchOptions(options MediaAnalysisOptions) (mediaMatchOptions, error) {
	m := mediaMatchOptions{Mode: options.MatchMode, Limit: options.MaxPairs}
	if m.Mode == "" {
		m.Mode = "balanced"
	}
	if m.Limit == 0 {
		m.Limit = 5000
	}
	if m.Mode != "strict" && m.Mode != "balanced" && m.Mode != "broad" && m.Mode != "metadata" {
		return m, errors.New("Choose Strict, Balanced, Broad or Names & duration")
	}
	if m.Limit < 200 || m.Limit > 20000 {
		return m, errors.New("Choose a report limit from 200 to 20,000 matches")
	}
	return m, nil
}

type scoredMediaPair struct {
	a, b                     string
	matching, sampled, score int
	difference               float64
	method, reason           string
}
type mediaPairHeap []scoredMediaPair

func (h mediaPairHeap) Len() int { return len(h) }
func (h mediaPairHeap) Less(i, j int) bool {
	return h[i].score < h[j].score || h[i].score == h[j].score && h[i].a+"|"+h[i].b > h[j].a+"|"+h[j].b
}
func (h mediaPairHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *mediaPairHeap) Push(x any)   { *h = append(*h, x.(scoredMediaPair)) }
func (h *mediaPairHeap) Pop() any     { v := *h; x := v[len(v)-1]; *h = v[:len(v)-1]; return x }
func keepMediaPair(h *mediaPairHeap, p scoredMediaPair, limit int) {
	if h.Len() < limit {
		heap.Push(h, p)
		return
	}
	worst := (*h)[0]
	if p.score > worst.score || p.score == worst.score && p.a+"|"+p.b < worst.a+"|"+worst.b {
		(*h)[0] = p
		heap.Fix(h, 0)
	}
}
func mediaPairsForUI(h mediaPairHeap) []map[string]any {
	sort.Slice(h, func(i, j int) bool {
		if h[i].score != h[j].score {
			return h[i].score > h[j].score
		}
		return h[i].a+"|"+h[i].b < h[j].a+"|"+h[j].b
	})
	out := make([]map[string]any, 0, len(h))
	for _, p := range h {
		out = append(out, map[string]any{"a": p.a, "b": p.b, "matchingFrames": p.matching, "sampledFrames": p.sampled, "durationDifference": p.difference, "score": p.score, "method": p.method, "reason": p.reason})
	}
	return out
}

type versionBucket struct {
	video              bool
	duration           int
	frame, part, value uint8
}

func durationBucket(v float64) int { return int(math.Floor(math.Log1p(max(0, v)) * 20)) }
func versionTolerance(v float64, mode string) float64 {
	if mode == "strict" {
		return max(.35, v*.01)
	}
	if mode == "broad" {
		return max(2, v*.03)
	}
	return max(1, v*.02)
}
func visualFrameMatch(a, b mediaFingerprint, threshold, color int) bool {
	if !a.valid || !b.valid || bits.OnesCount64(a.hash^b.hash) > threshold {
		return false
	}
	for n := 0; n < 3; n++ {
		if abs(a.rgb[n]-b.rgb[n]) > color {
			return false
		}
	}
	return true
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func visualPair(a, b mediaVersionCandidate, aa, bb []mediaFingerprint, mode string) (scoredMediaPair, bool) {
	video := videoExt(a.item.Ext)
	if video != videoExt(b.item.Ext) || !video && (a.item.Animation == "animated") != (b.item.Animation == "animated") {
		return scoredMediaPair{}, false
	}
	diff := math.Abs(a.details.Duration - b.details.Duration)
	if video && (a.details.Duration <= 0 || b.details.Duration <= 0 || diff > versionTolerance(min(a.details.Duration, b.details.Duration), mode)) {
		return scoredMediaPair{}, false
	}
	threshold, color, required, ratio := 7, 40, 1, 1.0
	if video {
		required, ratio = 4, .8
	}
	if mode == "balanced" {
		threshold, color = 12, 60
		if video {
			required, ratio = 3, .6
		}
	}
	if mode == "broad" {
		threshold, color = 15, 72
		if video {
			required, ratio = 3, .5
		}
	}
	best := scoredMediaPair{}
	shifts := []int{0}
	if video && mode == "broad" {
		shifts = []int{0, -1, 1}
	}
	for _, shift := range shifts {
		valid, matches, distance := 0, 0, 0
		for i, x := range aa {
			j := i + shift
			if j < 0 || j >= len(bb) {
				continue
			}
			y := bb[j]
			if x.valid && y.valid {
				valid++
				if visualFrameMatch(x, y, threshold, color) {
					matches++
					distance += bits.OnesCount64(x.hash ^ y.hash)
				}
			}
		}
		if valid < required || matches < required || float64(matches)/float64(valid) < ratio {
			continue
		}
		score := int(1000*float64(matches)/float64(valid)) - distance*3 - abs(shift)*30
		if best.a != "" && score <= best.score {
			continue
		}
		reason := "Close visual match"
		if mode != "strict" && (matches < valid || distance > matches*7 || shift != 0) {
			reason = "Broader visual lead"
		}
		if a.item.Animation == "animated" {
			reason = "Animated images: opening-frame lead only"
		}
		best = scoredMediaPair{b.item.ID, a.item.ID, matches, valid, score, diff, "visual", reason}
	}
	return best, best.a != ""
}

// Same 64-bit fingerprints as 0.7–0.9. Balanced searches each byte and its
// one-bit neighbours, so a <=15-bit match shares at least one indexed byte.
// Duration buckets keep video searches away from unrelated-length clips.
// All sources are visited even when the retained report reaches its limit.
func findMediaVersionsWithOptions(ctx context.Context, entries []mediaVersionCandidate, options mediaMatchOptions, progress func(int, string) error) ([]map[string]any, bool, error) {
	if options.Mode == "metadata" {
		return findMediaMetadataCandidates(ctx, entries, options.Limit, progress)
	}
	// A single-frame index has much denser postings than sampled video.
	// Keep the full video algorithm for mixed or shifted sequences.
	if len(entries) >= 4096 && allSingleFrames(entries) {
		return matchStillImages(ctx, entries, options, progress)
	}
	stamps := make([]uint64, len(entries))
	var pass uint64
	index := map[versionBucket][]int{}
	parsed := make([][]mediaFingerprint, len(entries))
	anchors := map[string]int{}
	pairs := mediaPairHeap{}
	total := 0
	threshold, color := 7, 40
	if options.Mode == "balanced" {
		threshold, color = 12, 60
	}
	if options.Mode == "broad" {
		threshold, color = 15, 72
	}
	for i, a := range entries {
		if e := ctx.Err(); e != nil {
			return nil, false, e
		}
		if e := progress(i, a.item.Name); e != nil {
			return nil, false, e
		}
		video := videoExt(a.item.Ext)
		fingerprints := make([]mediaFingerprint, len(a.details.Fingerprints))
		valid := 0
		for n, v := range a.details.Fingerprints {
			fingerprints[n] = parseMediaFingerprint(v)
			if fingerprints[n].valid {
				valid++
			}
		}
		parsed[i] = fingerprints
		if valid == 0 {
			continue
		}
		if video {
			required := 3
			if options.Mode == "strict" {
				required = 4
			}
			if valid < required || a.details.Duration <= 0 {
				continue
			}
		}
		// Identical sample signatures use an anchor rather than producing a
		// quadratic report for hundreds of copies of the same visual sequence.
		digest := sha256.Sum256([]byte(fmt.Sprintf("%t|%s|%.3f|%s", video, a.item.Animation, a.details.Duration, strings.Join(a.details.Fingerprints, ","))))
		signature := hex.EncodeToString(digest[:])
		if j, ok := anchors[signature]; ok {
			if p, ok := visualPair(a, entries[j], fingerprints, parsed[j], options.Mode); ok {
				keepMediaPair(&pairs, p, options.Limit)
				total++
				continue
			}
		}
		anchors[signature] = i
		lo, hi := 0, 0
		if video {
			tol := versionTolerance(a.details.Duration, options.Mode)
			lo, hi = durationBucket(a.details.Duration-tol), durationBucket(a.details.Duration+tol)
		}
		possible := map[int]bool{}
		for frame, f := range fingerprints {
			if !f.valid || frame >= 8 {
				continue
			}
			targets := []int{frame}
			if video && options.Mode == "broad" {
				targets = []int{frame - 1, frame, frame + 1}
			}
			for _, target := range targets {
				if target < 0 || target >= len(fingerprints) {
					continue
				}
				pass++
				for part := 0; part < 8; part++ {
					value := uint8(f.hash >> uint(part*8))
					variants := []uint8{value}
					if options.Mode != "strict" {
						for bit := 0; bit < 8; bit++ {
							variants = append(variants, value^(1<<bit))
						}
					}
					for _, v := range variants {
						for bucket := lo; bucket <= hi; bucket++ {
							for posting, j := range index[versionBucket{video, bucket, uint8(target), uint8(part), v}] {
								if posting%1024 == 0 {
									if e := ctx.Err(); e != nil {
										return nil, false, e
									}
								}
								if stamps[j] == pass || possible[j] {
									continue
								}
								stamps[j] = pass
								if visualFrameMatch(f, parsed[j][target], threshold, color) {
									possible[j] = true
								}
							}
						}
					}
				}
			}
		}
		candidates := make([]int, 0, len(possible))
		for j := range possible {
			candidates = append(candidates, j)
		}
		sort.Ints(candidates)
		for _, j := range candidates {
			if p, ok := visualPair(a, entries[j], fingerprints, parsed[j], options.Mode); ok {
				keepMediaPair(&pairs, p, options.Limit)
				total++
			}
		}
		bucket := 0
		if video {
			bucket = durationBucket(a.details.Duration)
		}
		for frame, f := range fingerprints {
			if !f.valid || frame >= 8 {
				continue
			}
			for part := 0; part < 8; part++ {
				key := versionBucket{video, bucket, uint8(frame), uint8(part), uint8(f.hash >> uint(part*8))}
				index[key] = append(index[key], i)
			}
		}
	}
	return mediaPairsForUI(pairs), total > options.Limit, nil
}

var qualityNameWords = regexp.MustCompile(`(?i)\b(?:[248]k|[0-9]{3,4}p|[0-9]{3,5}x[0-9]{3,5}|h26[45]|x26[45]|hevc|av1|webm|mp4|mov|mkv|jpg|jpeg|png|webp|gif|copy|final|remaster(?:ed)?|upscal(?:e|ed))\b`)
var nameSeparators = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func normalizedMediaName(v string) string {
	v = strings.ToLower(v)
	v = strings.NewReplacer("_", " ", "-", " ").Replace(v)
	v = qualityNameWords.ReplaceAllString(v, " ")
	return strings.TrimSpace(nameSeparators.ReplaceAllString(v, " "))
}
func sharedNameTokens(a, b string) int {
	seen := map[string]bool{}
	for _, w := range strings.Fields(a) {
		if len(w) >= 3 {
			seen[w] = true
		}
	}
	n := 0
	for _, w := range strings.Fields(b) {
		if seen[w] {
			n++
			delete(seen, w)
		}
	}
	return n
}

func mediaNameWords(name string) []string {
	out := []string{}
	for _, word := range strings.Fields(name) {
		letter := false
		for _, r := range word {
			if unicode.IsLetter(r) {
				letter = true
				break
			}
		}
		if len(word) >= 3 && letter && word != "video" && word != "image" && word != "clip" && word != "animation" {
			out = append(out, word)
			if len(out) >= 4 {
				break
			}
		}
	}
	return out
}

type mediaDurationWord struct {
	second int
	word   string
}

func findMediaMetadataCandidates(ctx context.Context, entries []mediaVersionCandidate, limit int, progress func(int, string) error) ([]map[string]any, bool, error) {
	names := map[string][]int{}
	duration := map[mediaDurationWord][]int{}
	normalized := make([]string, len(entries))
	pairs := mediaPairHeap{}
	total := 0
	for i, a := range entries {
		if e := ctx.Err(); e != nil {
			return nil, false, e
		}
		if e := progress(i, a.item.Name); e != nil {
			return nil, false, e
		}
		n := normalizedMediaName(a.item.Name)
		normalized[i] = n
		possible := map[int]bool{}
		if len([]rune(strings.ReplaceAll(n, " ", ""))) >= 6 {
			for _, j := range names[n] {
				possible[j] = true
			}
		}
		words := mediaNameWords(n)
		if videoExt(a.item.Ext) && a.details.Duration > 0 {
			bucket := int(math.Floor(a.details.Duration))
			for d := bucket - 1; d <= bucket+1; d++ {
				for _, word := range words {
					for _, j := range duration[mediaDurationWord{d, word}] {
						if math.Abs(a.details.Duration-entries[j].details.Duration) <= max(.2, min(.5, a.details.Duration*.002)) && sharedNameTokens(n, normalized[j]) >= 1 {
							possible[j] = true
						}
					}
				}
			}
		}
		candidates := make([]int, 0, len(possible))
		for j := range possible {
			candidates = append(candidates, j)
		}
		sort.Ints(candidates)
		for _, j := range candidates {
			b := entries[j]
			if videoExt(a.item.Ext) != videoExt(b.item.Ext) || (a.item.Animation == "animated") != (b.item.Animation == "animated") {
				continue
			}
			diff := math.Abs(a.details.Duration - b.details.Duration)
			sameName := n == normalized[j]
			reason, score := "Similar name and close duration (unverified)", 100
			if sameName {
				reason, score = "Same normalized filename (unverified)", 150
				if a.details.Duration > 0 && b.details.Duration > 0 && diff <= max(.2, a.details.Duration*.002) {
					reason, score = "Same normalized name and close duration (unverified)", 250
				}
			}
			keepMediaPair(&pairs, scoredMediaPair{b.item.ID, a.item.ID, 0, 0, score, diff, "metadata", reason}, limit)
			total++
		}
		// One representative per exact normalized name/duration keeps common
		// numbered exports bounded while still connecting each file to a lead.
		if len([]rune(strings.ReplaceAll(n, " ", ""))) >= 6 {
			if len(names[n]) < 8 {
				names[n] = append(names[n], i)
			}
		}
		if videoExt(a.item.Ext) && a.details.Duration > 0 {
			bucket := int(math.Floor(a.details.Duration))
			for _, word := range words {
				key := mediaDurationWord{bucket, word}
				if len(duration[key]) < 64 {
					duration[key] = append(duration[key], i)
				}
			}
		}
	}
	return mediaPairsForUI(pairs), total > limit, nil
}
