package main

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func TestStillIndexEquivalent(t *testing.T) {
	r := rand.New(rand.NewSource(334))
	var v []mediaVersionCandidate
	for i := 0; i < 720; i++ {
		h := r.Uint64()
		if i%2 == 1 {
			h = parseMediaFingerprint(v[i-1].details.Fingerprints[0]).hash
			for b := 0; b < i%24; b++ {
				h ^= uint64(1) << r.Intn(64)
			}
		}
		v = append(v, mediaVersionCandidate{Item{ID: fmt.Sprintf("i%04d", i), Ext: ".png"}, MediaDetails{Fingerprints: []string{fmt.Sprintf("%016x:5080af", h)}}})
	}
	v[333].details = v[2].details
	for _, mode := range []string{"strict", "balanced", "broad"} {
		opts := mediaMatchOptions{mode, 200}
		progress := func(int, string) error { return nil }
		a, trunc, e := findMediaVersionsWithOptions(context.Background(), v, opts, progress)
		b, other, er := matchStillImages(context.Background(), v, opts, progress)
		if e != nil || er != nil || !reflect.DeepEqual(a, b) || trunc != other {
			t.Fatalf("%s: %d != %d, %v %v", mode, len(a), len(b), e, er)
		}
	}
}
