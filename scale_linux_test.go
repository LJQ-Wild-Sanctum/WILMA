package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestProductShape(t *testing.T) {
	for _, kb := range []int{4, 64} {
		t.Run(fmt.Sprint(kb), func(t *testing.T) {
			base := t.TempDir()
			dir := base + "/Profile"
			root := base + "/Game"
			media := base + "/Media"
			s, e := newStudio(dir, true)
			requireNil(t, e)
			s.config.Library = root
			s.config.Media = media
			put := func(path string, data []byte) {
				requireNil(t, os.MkdirAll(filepath.Dir(path), 0700))
				requireNil(t, os.WriteFile(path, data, 0600))
			}
			tree := func() string {
				hash := sha256.New()
				requireNil(t, filepath.Walk(root, func(p string, i os.FileInfo, e error) error {
					requireNil(t, e)
					if !i.IsDir() {
						hash.Write([]byte(p))
						f, e := os.Open(p)
						requireNil(t, e)
						_, e = io.Copy(hash, f)
						f.Close()
						requireNil(t, e)
					}
					return nil
				}))
				return fmt.Sprintf("%x", hash.Sum(nil))
			}
			var buf bytes.Buffer
			requireNil(t, png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 20, 20))))
			for i := 0; i < 168; i++ {
				put(fmt.Sprintf("%s/M%d.png", media, i), buf.Bytes())
			}
			for i := 0; i < 2383; i++ {
				id := i
				if i >= 2107 {
					id = i - 2107
				}
				model := make([]byte, 1024)
				binary.BigEndian.PutUint32(model, uint32(id))
				put(fmt.Sprintf("%s/CustomAssets/Kit%04d/skin.dds", root, i), model)
			}
			for i := 0; i < 8996; i++ {
				folder := "Collections"
				if i >= 6528 {
					folder = "MySaves/Showroom"
				}
				if i >= 8823 {
					folder = "CustomPoses"
				}
				id := i % 2107
				if i < 276 {
					id = i + 2107
				}
				data := fmt.Sprintf("{\"texture\":\"CustomAssets/Kit%04d/skin.dds\",\"padding\":\"", id)
				data += strings.Repeat("x", kb*1024-len(data)-2) + "\"}"
				put(fmt.Sprintf("%s/%s/ext%d.json", root, folder, i), []byte(data))
			}
			before := tree()
			ctx := context.Background()
			show := func(string) {}
			tic := time.Now()
			stats := func() {
				var ru syscall.Rusage
				syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
				t.Logf("%dKiB peak %.2f MiB", kb, float64(ru.Maxrss)/1024)
			}
			note := func(key string, n int) {
				t.Logf("%d KiB %s %d %.3f s", kb, key, n, time.Since(tic).Seconds())
				tic = time.Now()
			}
			s.doScan(s.config)
			note("indexed", len(s.scan.Items))
			snap := s.snapshot()
			pairs, e := wsDuplicates(ctx, root, show)
			requireNil(t, e)
			if len(pairs) != 276 {
				t.Fatal(len(pairs))
			}
			note("folders", len(pairs))
			for _, label := range []string{"map", "cached"} {
				v, e := wsLinkCache(ctx, snap, show, false)
				requireNil(t, e)
				if len(v.BySave) != 8996 || len(v.Issues) > 0 {
					t.Fatal("map", len(v.BySave))
				}
				note(label, v.Reused)
			}
			p, e := wsMany(ctx, root, pairs, show, true)
			requireNil(t, e)
			if p.Checked != 8996 || len(p.Changes) != 276 || len(p.Reasons) > 0 {
				t.Fatal(p.Checked, len(p.Changes), p.Reasons)
			}
			note("review", p.Checked)
			q, e := wsMany(ctx, root, pairs, show, true)
			requireNil(t, e)
			if q.Token != p.Token {
				t.Fatal("changed review")
			}
			q.ID = uid()
			requireNil(t, wsApply(dir, q, show))
			note("revalidate+apply", len(q.Changes))
			v, e := wsReadPlan(dir, root, q.ID)
			requireNil(t, e)
			requireNil(t, wsUndo(dir, v, show))
			note("undo", len(v.Changes))
			if tree() != before {
				t.Fatal("tree mismatch")
			}
			t.Log("exact path and byte digest verified after undo")
			stats()
		})
	}
}
