package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const mediaToolsURL = "https://www.gyan.dev/ffmpeg/builds/packages/ffmpeg-9.0.2-essentials_build.zip"
const mediaToolsSHA = "60f467265b1e312373dbcd92200c2618a74850f98d3d078e94296bb3fa2047ba"

func (s *Studio) startMediaTools() (Job, error) {
	if mediaToolsAvailable(s.dir) {
		return s.backgroundTask("mediatools", "Video tools are ready", time.Minute, func(context.Context, func(int, int, string) error) (map[string]any, error) {
			return map[string]any{"ready": true, "committed": true}, nil
		})
	}
	if runtime.GOOS != "windows" {
		return Job{}, errors.New("Install ffmpeg and ffprobe on this system")
	}
	return s.backgroundTask("mediatools", "Downloading optional local video tools", 20*time.Minute, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		tmp, e := os.MkdirTemp(s.dir, "media-tools-setup-")
		if e != nil {
			return nil, e
		}
		defer os.RemoveAll(tmp)
		req, e := http.NewRequestWithContext(ctx, "GET", mediaToolsURL, nil)
		if e != nil {
			return nil, e
		}
		client := &http.Client{Timeout: 18 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			u, _ := url.Parse(mediaToolsURL)
			if r.URL.Scheme != "https" || r.URL.Host != u.Host || len(via) > 3 {
				return errors.New("Unexpected video tools download redirect")
			}
			return nil
		}}
		resp, e := client.Do(req)
		if e != nil {
			return nil, e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("Video tools download returned %d. Try again later", resp.StatusCode)
		}
		if resp.ContentLength > 200<<20 {
			return nil, errors.New("Unexpected video tools download size")
		}
		f, e := os.Create(filepath.Join(tmp, "tools.zip"))
		if e != nil {
			return nil, e
		}
		hash := sha256.New()
		buf := make([]byte, 256<<10)
		var total int64
		last := time.Now()
		for {
			n, er := resp.Body.Read(buf)
			if n > 0 {
				total += int64(n)
				if total > 200<<20 {
					f.Close()
					return nil, errors.New("Video tools download exceeds limit")
				}
				if _, e = f.Write(buf[:n]); e != nil {
					f.Close()
					return nil, e
				}
				hash.Write(buf[:n])
				if time.Since(last) > 150*time.Millisecond {
					last = time.Now()
					if e = progress(int(total>>20), int(max(0, resp.ContentLength)>>20), fmt.Sprintf("Downloading video tools · %.1f MB", float64(total)/(1<<20))); e != nil {
						f.Close()
						return nil, e
					}
				}
			}
			if er == io.EOF {
				break
			}
			if er != nil {
				f.Close()
				return nil, er
			}
		}
		if e = f.Close(); e != nil {
			return nil, e
		}
		if hex.EncodeToString(hash.Sum(nil)) != mediaToolsSHA {
			return nil, errors.New("Video tools verification failed. Nothing was installed")
		}
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		stage := filepath.Join(tmp, "ready")
		if e = extractMediaTools(filepath.Join(tmp, "tools.zip"), stage); e != nil {
			return nil, e
		}
		target := filepath.Join(s.dir, "MediaTools")
		if e = publishMediaTools(stage, target); e != nil {
			return nil, e
		}

		return map[string]any{"ready": true, "committed": true}, nil
	})
}
func extractMediaTools(archive, dest string) error {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return e
	}
	defer z.Close()
	if len(z.File) > 1000 {
		return errors.New("Unexpected tools archive")
	}
	if e = os.MkdirAll(dest, 0700); e != nil {
		return e
	}
	found := map[string]bool{}
	for _, f := range z.File {
		name := filepath.Base(f.Name)
		if name != "ffmpeg.exe" && name != "ffprobe.exe" && name != "LICENSE" && name != "README.txt" {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 || f.FileInfo().IsDir() || f.UncompressedSize64 > 160<<20 || found[name] {
			return errors.New("Invalid video tools entry")
		}
		found[name] = true
		r, e := f.Open()
		if e != nil {
			return e
		}
		out, e := os.OpenFile(filepath.Join(dest, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if e != nil {
			r.Close()
			return e
		}
		_, e = io.Copy(out, io.LimitReader(r, 160<<20+1))
		r.Close()
		ce := out.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
	}
	if !found["ffmpeg.exe"] || !found["ffprobe.exe"] || !found["LICENSE"] || !found["README.txt"] {
		return errors.New("Video tools archive is incomplete")
	}
	return os.WriteFile(filepath.Join(dest, "SOURCE.txt"), []byte(strings.Join([]string{"FFmpeg 9.0.2 essentials build from gyan.dev", mediaToolsURL, "SHA-256: " + mediaToolsSHA, "Upstream: https://ffmpeg.org", "These optional third-party tools are downloaded at your request and run locally. See LICENSE and README.txt for their terms and source information."}, "\n")), 0600)
}

// Repair preserves the previous tool directory rather than deleting unknown files.
func publishMediaTools(stage, target string) error {
	previous := ""
	if info, e := os.Lstat(target); e == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("The video tools path is not a regular folder")
		}
		previous = target + ".previous-" + uid()
		if e = renameDirectoryNoReplace(target, previous); e != nil {
			return errors.New("Video tools are busy. Restart WILMA and try enabling them again")
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if e := renameDirectoryNoReplace(stage, target); e != nil {
		if previous != "" {
			_ = renameDirectoryNoReplace(previous, target)
		}
		return e
	}
	return nil
}
