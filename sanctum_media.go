package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type sanctumMediaFile struct{ path, relative string }

func (w *Sanctum) stageMedia(ctx context.Context, id string, m SanctumManifest, downloads []string) ([]string, map[string]string, error) {
	stage := filepath.Join(w.s.dir, "incoming-media", "sanctum-"+uid())
	okay := false
	defer func() {
		if !okay {
			os.RemoveAll(stage)
		}
	}()
	files := []sanctumMediaFile{}
	for n, p := range downloads {
		f := m.Files[n]
		dir := filepath.Join(stage, fmt.Sprint(n))
		if e := os.MkdirAll(dir, 0700); e != nil {
			return nil, nil, e
		}
		if strings.EqualFold(filepath.Ext(f.Name), ".zip") {
			entries, e := extractSanctumMediaZIP(ctx, p, dir)
			if e != nil {
				return nil, nil, e
			}
			for _, e := range entries {
				relative := e.relative
				if len(downloads) > 1 {
					relative = sanctumFolderName(strings.TrimSuffix(f.Name, filepath.Ext(f.Name))) + "/" + relative
				}
				files = append(files, sanctumMediaFile{e.path, relative})
			}
		} else {
			dest := filepath.Join(dir, f.Name)
			if _, _, e := copyInstallFile(ctx, p, dest, nil); e != nil {
				return nil, nil, e
			}
			files = append(files, sanctumMediaFile{dest, f.Name})
		}
	}
	if len(files) == 0 {
		return nil, nil, errors.New("The media download did not contain supported images or videos")
	}
	// The manifest's file order is authoritative. Within each ZIP, natural page
	// order is used so page 2 precedes page 10, while chapter folders are retained.
	queued := []IncomingFile{}
	paths := map[string]string{}
	ids := []string{}
	for _, v := range files {
		if e := ctx.Err(); e != nil {
			return nil, nil, e
		}
		f, e := w.s.incomingAt(v.path, true)
		if e != nil {
			return nil, nil, e
		}
		f.Source = "Wild Sanctum"
		f.SourceRelease = m.Release
		f.SourceURL = m.Page
		queued = append(queued, f)
		ids = append(ids, f.ID)
		paths[f.ID] = sanctumFolderName(m.Title) + "/" + v.relative
	}
	w.s.inboxMu.Lock()
	defer w.s.inboxMu.Unlock()
	if e := ctx.Err(); e != nil {
		return nil, nil, e
	}
	old := w.s.inboxBook.Items
	w.s.inboxBook.Items = append(append([]IncomingFile{}, old...), queued...)
	if e := w.s.saveInboxLocked(); e != nil {
		w.s.inboxBook.Items = old
		return nil, nil, e
	}
	if w.s.inboxFiles == nil {
		w.s.inboxFiles = map[string]IncomingFile{}
	}
	for _, f := range queued {
		w.s.inboxFiles[f.ID] = f
	}
	okay = true
	return ids, paths, nil
}
func extractSanctumMediaZIP(ctx context.Context, archive, stage string) ([]sanctumMediaFile, error) {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return nil, e
	}
	defer z.Close()
	if len(z.File) > installEntryLimit {
		return nil, errors.New("This media ZIP contains too many entries")
	}
	files := []sanctumMediaFile{}
	seen := map[string]bool{}
	var expanded uint64
	for _, entry := range z.File {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("Linked files are not allowed in media ZIPs")
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() {
			return nil, errors.New("This media ZIP contains a special file")
		}
		rel, e := installEntryPath(entry.Name)
		if e != nil {
			return nil, e
		}
		key := strings.ToLower(rel)
		if seen[key] {
			return nil, errors.New("This media ZIP contains duplicate file paths")
		}
		seen[key] = true
		// Common archive notes/OS metadata are not media and are never opened.
		base := strings.ToLower(filepath.Base(rel))
		ext := strings.ToLower(filepath.Ext(rel))
		if ignoredArchivePath(rel) || base == "thumbs.db" || base == "desktop.ini" || ext == ".txt" || ext == ".md" || ext == ".nfo" {
			continue
		}
		kind := incomingKind(rel)
		if kind != "image" && kind != "video" {
			return nil, fmt.Errorf("Media ZIP contains an unsupported file: %s", rel)
		}
		if entry.UncompressedSize64 > 8<<30 || expanded > uint64(installByteLimit)-entry.UncompressedSize64 {
			return nil, errors.New("This media ZIP expands beyond the supported archive size")
		}
		expanded += entry.UncompressedSize64
		dest, e := safe(stage, rel)
		if e != nil {
			return nil, e
		}
		r, e := entry.Open()
		if e != nil {
			return nil, e
		}
		_, size, e := writeInstallStream(ctx, r, dest, int64(entry.UncompressedSize64), nil)
		r.Close()
		if e != nil {
			return nil, e
		}
		if size != int64(entry.UncompressedSize64) {
			return nil, errors.New("A media ZIP entry did not match its declared size")
		}
		files = append(files, sanctumMediaFile{dest, rel})
	}
	sort.SliceStable(files, func(i, j int) bool {
		return sanctumNaturalKey(files[i].relative) < sanctumNaturalKey(files[j].relative)
	})
	return files, nil
}
func sanctumNaturalKey(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for n := 0; n < len(s); {
		if s[n] >= '0' && s[n] <= '9' {
			end := n
			for end < len(s) && s[end] >= '0' && s[end] <= '9' {
				end++
			}
			digits := strings.TrimLeft(s[n:end], "0")
			b.WriteString(fmt.Sprintf("\x01%08d%s", len(digits), digits))
			n = end
		} else {
			b.WriteByte(s[n])
			n++
		}
	}
	return b.String()
}
