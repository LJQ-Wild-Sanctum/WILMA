package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var inboxThumbSlots = make(chan struct{}, 2)

func (s *Studio) inboxRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/inbox", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit == 0 && r.URL.Query().Get("limit") != "all" {
			limit = 120
		}
		out, e := s.inboxList(r.Context(), r.URL.Query().Get("view"), r.URL.Query().Get("type"), r.URL.Query().Get("q"), offset, limit)
		reply(w, out, e)
	})
	mux.HandleFunc("/api/inbox/file", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		f, e := s.resolveIncoming(r.URL.Query().Get("id"))
		if e != nil || f.Kind == "package" {
			http.NotFound(w, r)
			return
		}
		file, e := os.Open(f.Path)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, e := file.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() != f.Size || info.ModTime().UnixNano() != f.Stamp {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, f.Name, info.ModTime(), file)
	})
	mux.HandleFunc("/api/inbox/thumb", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		f, e := s.resolveIncoming(r.URL.Query().Get("id"))
		if e != nil || f.Kind == "package" {
			http.NotFound(w, r)
			return
		}
		key := mediaRootKey(fmt.Sprintf("%s|%d|%d", f.Path, f.Size, f.Stamp))
		dir := filepath.Join(s.dir, "incoming-previews")
		target := filepath.Join(dir, key+".jpg")
		serve := func() bool {
			if st, e := os.Lstat(target); e == nil && st.Mode().IsRegular() && st.Size() < 5<<20 {
				w.Header().Set("Content-Type", "image/jpeg")
				http.ServeFile(w, r, target)
				return true
			}
			return false
		}
		if serve() {
			return
		}
		select {
		case inboxThumbSlots <- struct{}{}:
			defer func() { <-inboxThumbSlots }()
		case <-r.Context().Done():
			return
		}
		if serve() {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		if e = os.MkdirAll(dir, 0700); e != nil {
			http.NotFound(w, r)
			return
		}
		var im image.Image
		if f.Kind == "video" {
			if r.URL.Query().Get("video") != "1" {
				http.NotFound(w, r)
				return
			}
			b, e := sampleMedia(ctx, s.dir, f.Path, 0)
			if e != nil {
				http.Error(w, "Enable video tools to create a video preview", 415)
				return
			}
			im, _, e = image.Decode(strings.NewReader(string(b)))
			if e != nil {
				http.NotFound(w, r)
				return
			}
		} else {
			file, e := os.Open(f.Path)
			if e != nil {
				http.NotFound(w, r)
				return
			}
			defer file.Close()
			cfg, _, e := image.DecodeConfig(io.LimitReader(file, 1<<20))
			if e != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 40000000 || f.Size > 64<<20 {
				http.Error(w, "Preview unavailable for this image", 415)
				return
			}
			if _, e = file.Seek(0, 0); e != nil {
				http.NotFound(w, r)
				return
			}
			im, _, e = image.Decode(io.LimitReader(file, 64<<20))
			if e != nil {
				http.NotFound(w, r)
				return
			}
		}
		if ctx.Err() != nil || unchangedIncoming(f) != nil {
			http.NotFound(w, r)
			return
		}
		b := im.Bounds()
		width, height := b.Dx(), b.Dy()
		scale := min(1.0, 480.0/float64(max(width, height)))
		nw, nh := max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
		out := image.NewRGBA(image.Rect(0, 0, nw, nh))
		for y := 0; y < nh; y++ {
			for x := 0; x < nw; x++ {
				out.Set(x, y, im.At(b.Min.X+x*width/nw, b.Min.Y+y*height/nh))
			}
		}
		tmp, e := os.CreateTemp(dir, "preview-*.tmp")
		if e != nil {
			http.NotFound(w, r)
			return
		}
		name := tmp.Name()
		defer os.Remove(name)
		e = jpeg.Encode(tmp, out, &jpeg.Options{Quality: 84})
		tmp.Close()
		if e == nil {
			e = os.Rename(name, target)
		}
		if e != nil || !serve() {
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/api/inbox/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		reader, e := r.MultipartReader()
		if e != nil {
			reply(w, nil, e)
			return
		}
		ids := []string{}
		for {
			part, er := reader.NextPart()
			if er == io.EOF {
				break
			}
			if er != nil {
				reply(w, nil, er)
				return
			}
			name := part.FileName()
			if part.FormName() != "media" || validName(name) != nil || (incomingKind(name) != "image" && incomingKind(name) != "video") {
				part.Close()
				reply(w, nil, errors.New("Choose supported images or videos"))
				return
			}
			dir := filepath.Join(s.dir, "incoming-media", uid())
			if er = os.MkdirAll(dir, 0700); er != nil {
				part.Close()
				reply(w, nil, er)
				return
			}
			p := filepath.Join(dir, name)
			_, _, er = writeInstallStream(r.Context(), part, p, 0, nil)
			part.Close()
			if er != nil {
				os.RemoveAll(dir)
				reply(w, nil, er)
				return
			}
			f, er := s.queueIncoming(p, true)
			if er != nil {
				os.RemoveAll(dir)
				reply(w, nil, er)
				return
			}
			ids = append(ids, f.ID)
		}
		if len(ids) == 0 {
			reply(w, nil, errors.New("Choose at least one media file"))
			return
		}
		reply(w, map[string]any{"ids": ids, "uploaded": true}, nil)
	})
}
func (s *Studio) startIncomingPaths(paths []string) (Job, error) {
	if len(paths) == 0 {
		return Job{}, errors.New("Add at least one incoming file")
	}
	return s.backgroundTask("inboxadd", "Collecting packages and queuing media", 0, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		ids, packages, warnings := []string{}, []string{}, []string{}
		for i, path := range paths {
			if e := progress(i, len(paths), "Adding "+filepath.Base(path)); e != nil {
				return nil, e
			}
			f, e := s.incomingAt(path, false)
			if e != nil {
				warnings = append(warnings, filepath.Base(path)+": "+e.Error())
				continue
			}
			if f.Kind == "package" {
				file, e := os.Open(f.Path)
				if e != nil {
					warnings = append(warnings, e.Error())
					continue
				}
				p, _, e := s.collectPackageStream(ctx, file, f.Name, installByteLimit)
				file.Close()
				if e != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					warnings = append(warnings, f.Name+": "+e.Error())
					continue
				}
				packages = append(packages, p.ID)
			} else {
				f, e = s.queueIncoming(path, false)
				if e != nil {
					warnings = append(warnings, e.Error())
					continue
				}
				ids = append(ids, f.ID)
			}
		}
		return map[string]any{"ids": ids, "packages": packages, "warnings": warnings}, nil
	})
}
func (s *Studio) startInboxCollect(ids []string) (Job, error) {
	if len(ids) == 0 {
		return Job{}, errors.New("Choose at least one WL content file")
	}
	files := []IncomingFile{}
	for _, id := range ids {
		f, e := s.resolveIncoming(id)
		if e != nil {
			return Job{}, e
		}
		if f.Kind != "package" {
			return Job{}, errors.New("Choose WL content files to collect")
		}
		files = append(files, f)
	}
	return s.backgroundTask("inboxadd", "Checking archives before collecting supported WL content", 0, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		packages, warnings := []string{}, []string{}
		unsupported := map[string]string{}
		for i, f := range files {
			if e := progress(i, len(files), "Checking WL content in "+f.Name); e != nil {
				return nil, e
			}
			if e := unchangedIncoming(f); e != nil {
				return nil, e
			}
			archive, e := readPackageManifest(ctx, PackageSource{Path: f.Path, Name: f.Name})
			if e != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				unsupported[f.Name] = e.Error()
				warnings = append(warnings, f.Name+": "+e.Error())
				continue
			}
			archive.Reader.Close()
			if e = progress(i, len(files), "Collecting supported package "+f.Name); e != nil {
				return nil, e
			}
			file, e := os.Open(f.Path)
			if e != nil {
				return nil, e
			}
			p, _, e := s.collectPackageStream(ctx, file, f.Name, installByteLimit)
			file.Close()
			if e != nil {
				return nil, e
			}
			packages = append(packages, p.ID)
		}
		return map[string]any{"ids": []string{}, "packages": packages, "warnings": warnings, "unsupported": unsupported}, nil
	})
}
