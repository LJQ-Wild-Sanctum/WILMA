package main

import (
	"context"
	"math/bits"
)

// Split the existing visual signature into four independent 16-bit parts.
// Strict matches (distance <=7) must have one part within 1 bit. Balanced
// (<=12) must have one part within 2,2,2,3 respectively. Broad (<=15)
// must have one within 3. Every candidate still goes through visualPair.
// This is only a way to find candidates, never a test for file equality.
func allSingleFrames(entries []mediaVersionCandidate) bool {
	for i := range entries {
		a := &entries[i]
		if videoExt(a.item.Ext) || len(a.details.Fingerprints) != 1 || a.details.Duration != 0 {
			return false
		}
	}
	return true
}

func matchStillImages(ctx context.Context, entries []mediaVersionCandidate, opt mediaMatchOptions, progress func(int, string) error) ([]map[string]any, bool, error) {
	limit := 12
	radius := [4]int{2, 2, 2, 3}
	switch opt.Mode {
	case "strict":
		limit = 7
		radius = [4]int{1, 1, 1, 1}
	case "broad":
		limit = 15
		radius = [4]int{3, 3, 3, 3}
	}
	var masks [4][]uint16
	for x := 0; x < 65536; x++ {
		d := bits.OnesCount16(uint16(x))
		for part, r := range radius {
			if d <= r {
				masks[part] = append(masks[part], uint16(x))
			}
		}
	}
	type anchor struct{ animation, fp string }
	index := make([][]int, 4<<16)
	parsed := make([]mediaFingerprint, len(entries))
	hashes := make([]uint64, len(entries))
	first := make(map[anchor]int, len(entries))
	pairs := mediaPairHeap{}
	seen := make([]int, len(entries))
	total := 0
	for i := range entries {
		a := &entries[i]
		if e := ctx.Err(); e != nil {
			return nil, false, e
		}
		if e := progress(i, a.item.Name); e != nil {
			return nil, false, e
		}
		v := a.details.Fingerprints[0]
		f := parseMediaFingerprint(v)
		if !f.valid {
			continue
		}
		hashes[i] = f.hash
		parsed[i] = f
		check := func(j int) bool {
			p, ok := visualPair(*a, entries[j], parsed[i:i+1], parsed[j:j+1], opt.Mode)
			if ok {
				keepMediaPair(&pairs, p, opt.Limit)
				total++
			}
			return ok
		}
		sig := anchor{a.item.Animation, v}
		if j, ok := first[sig]; ok && check(j) {
			continue
		}
		first[sig] = i
		for part, mm := range masks {
			field := uint16(f.hash >> (part * 16))
			offset := part << 16
			for _, mask := range mm {
				for k, j := range index[offset+int(field^mask)] {
					if k > 0 && k%4096 == 0 {
						if e := ctx.Err(); e != nil {
							return nil, false, e
						}
					}
					if bits.OnesCount64(hashes[j]^f.hash) > limit || seen[j] == i+1 {
						continue
					}
					seen[j] = i + 1
					check(j)
				}
			}
			slot := offset + int(field)
			index[slot] = append(index[slot], i)
		}
	}
	return mediaPairsForUI(pairs), total > opt.Limit, nil
}
