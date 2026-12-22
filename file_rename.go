package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type RenameProfile struct {
	ID           string `json:"id,omitempty"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Template     string `json:"template"`
	FolderDepth  int    `json:"folderDepth"`
	IncludeRoot  bool   `json:"includeRoot"`
	KeepOriginal bool   `json:"keepOriginal"`
	Start        int    `json:"start"`
	Digits       int    `json:"digits"`
	Find         string `json:"find"`
	Replace      string `json:"replace"`
	Conflict     string `json:"conflict"`
}

var renameTokens = regexp.MustCompile(`\{([a-zA-Z]+)\}`)
var supportedRenameTokens = map[string]bool{"name": true, "n": true, "folder": true, "folders": true, "creator": true, "category": true, "subcategory": true, "theme": true, "status": true, "project": true, "resolution": true, "band": true, "dimensions": true, "width": true, "height": true, "orientation": true, "duration": true, "type": true, "format": true, "date": true}

func validateRenameProfile(p RenameProfile) error {
	if p.Kind != "media" && p.Kind != "collections" && p.Kind != "scenes" && p.Kind != "poses" {
		return errors.New("Choose Media, Prop Collections, Scenes or Poses")
	}
	if strings.TrimSpace(p.Template) == "" || len(p.Template) > 1000 {
		return errors.New("Enter a filename template up to 1,000 characters")
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 80 {
		return errors.New("Name the renaming template (up to 80 characters)")
	}
	if p.FolderDepth < 0 || p.FolderDepth > 50 || p.Start < 1 || p.Start > 100000000 || p.Digits < 1 || p.Digits > 9 {
		return errors.New("Choose 0–50 folder levels, a positive start number and 1–9 number digits")
	}
	if len(p.Find) > 1000 || len(p.Replace) > 1000 {
		return errors.New("Keep find/replace text under 1,000 characters")
	}
	if p.Conflict != "keepboth" && p.Conflict != "skip" {
		return errors.New("Choose Keep both or Skip for name conflicts")
	}
	for _, m := range renameTokens.FindAllStringSubmatch(p.Template, -1) {
		if !supportedRenameTokens[m[1]] {
			return fmt.Errorf("Unknown naming token {%s}", m[1])
		}
		if p.Kind != "media" && strings.Contains("|resolution|band|dimensions|width|height|orientation|duration|type|format|", "|"+m[1]+"|") {
			return errors.New("Media properties apply only to Media files")
		}
	}
	if p.KeepOriginal && !strings.Contains(p.Template, "{name}") {
		return errors.New("Include {name} to keep the original filename, or untick Keep original name")
	}
	if strings.ContainsAny(renameTokens.ReplaceAllString(p.Template, ""), "{}") {
		return errors.New("Use the supported naming tokens shown in the editor")
	}
	return nil
}

func renameFolderParts(it Item, root string, p RenameProfile) []string {
	parts := []string{}
	if it.Folder != "" {
		parts = strings.Split(it.Folder, "/")
	}
	if it.Kind == "collections" && len(parts) > 0 {
		parts = parts[1:]
	}
	if it.Kind == "scenes" && len(parts) >= 2 {
		parts = parts[2:]
	}
	if it.Kind == "poses" {
		parts = nil
	}
	if p.IncludeRoot {
		parts = append([]string{filepath.Base(root)}, parts...)
	}
	if p.FolderDepth > 0 && len(parts) > p.FolderDepth {
		parts = parts[len(parts)-p.FolderDepth:]
	}
	return parts
}

func resolutionName(w, h int) string {
	switch n := min(w, h); {
	case n >= 4320:
		return "8K"
	case n >= 2160:
		return "4K"
	case n >= 1440:
		return "1440p"
	case n >= 1080:
		return "1080p"
	case n >= 720:
		return "720p"
	case n > 0:
		return "SD"
	}
	return ""
}
func mediaFileType(it Item) string {
	if videoExt(it.Ext) {
		return "Video"
	}
	if it.Animation == "animated" {
		return "Animated image"
	}
	if it.Animation == "still" || !mayAnimate(it.Ext) {
		return "Still image"
	}
	return "Image (animation unknown)"
}

func renameTokenText(v string) string {
	return strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '-'
		}
		return r
	}, v), " .")
}

func proposedRename(it Item, root string, p RenameProfile, index int) (string, error) {
	parts := renameFolderParts(it, root, p)
	name := it.Name
	if p.Find != "" {
		name = strings.ReplaceAll(name, p.Find, p.Replace)
	}
	values := map[string]string{"name": name, "n": fmt.Sprintf("%0*d", p.Digits, p.Start+index), "folders": strings.Join(parts, " - "), "creator": it.Meta.Creator, "category": it.Meta.Category, "subcategory": it.Meta.Subcategory, "theme": it.Meta.Theme, "status": it.Meta.Status, "project": it.Meta.Project, "date": time.UnixMilli(it.Modified).UTC().Format("2006-01-02")}
	if len(parts) > 0 {
		values["folder"] = parts[len(parts)-1]
	}
	if it.Kind == "media" {
		values["resolution"], values["band"], values["orientation"] = resolutionName(it.Width, it.Height), resolutionBand(it.Width, it.Height), mediaOrientation(it.Width, it.Height)
		values["format"], values["type"] = strings.TrimPrefix(strings.ToUpper(it.Ext), "."), mediaFileType(it)
		if it.Width > 0 && it.Height > 0 {
			values["dimensions"] = fmt.Sprintf("%dx%d", it.Width, it.Height)
			values["width"], values["height"] = strconv.Itoa(it.Width), strconv.Itoa(it.Height)
		}
		if it.Duration > 0 {
			values["duration"] = strings.TrimRight(strings.TrimRight(strconv.FormatFloat(it.Duration, 'f', 3, 64), "0"), ".") + "s"
		}
	}
	var missing string
	newName := renameTokens.ReplaceAllStringFunc(p.Template, func(token string) string {
		key := token[1 : len(token)-1]
		v := values[key]
		if strings.TrimSpace(v) == "" {
			missing = key
		}
		if key == "name" {
			return v
		}
		return renameTokenText(v)
	})
	if missing != "" {
		switch missing {
		case "folders", "folder":
			return "", errors.New("No user folder names; include the library folder name or choose another template")
		case "name":
			return "", errors.New("Find/replace removed the original name; change the replacement")
		case "duration":
			if !videoExt(it.Ext) {
				return "", errors.New("Duration is unavailable for this image; remove {duration} from the template")
			}
			return "", errors.New("Duration is not read; use Read media details & previews first")
		case "resolution", "band", "dimensions", "width", "height", "orientation":
			return "", errors.New("Dimensions are not read; use Read media details & previews first")
		default:
			return "", fmt.Errorf("Missing {%s} label; assign it or remove that token", missing)
		}
	}
	if p.Template == "{folders} - {name}" && p.Find == "" && strings.HasPrefix(strings.ToLower(it.Name), strings.ToLower(values["folders"]+" - ")) {
		newName = it.Name
	}
	newName = strings.TrimSpace(newName)
	if len(newName+it.Ext) > 240 {
		return "", errors.New("Filename is too long; choose fewer folder levels or tokens")
	}
	if e := validName(newName); e != nil {
		return "", e
	}
	return newName, nil
}

func (s *Studio) saveRenameProfile(p RenameProfile, remove bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.config.Renamers
	next := append([]RenameProfile{}, old...)
	idx := -1
	for i, v := range next {
		if v.ID == p.ID {
			idx = i
		}
	}
	if remove {
		if idx < 0 {
			return errors.New("Choose a saved renaming template")
		}
		next = append(next[:idx], next[idx+1:]...)
	} else {
		if e := validateRenameProfile(p); e != nil {
			return e
		}
		if idx < 0 {
			if len(next) >= 50 {
				return errors.New("Save up to 50 renaming templates")
			}
			p.ID = uid()
			next = append(next, p)
		} else {
			next[idx] = p
		}
	}
	s.config.Renamers = next
	if e := s.save(); e != nil {
		s.config.Renamers = old
		return e
	}
	return nil
}

func (s *Studio) startRenamePreview(profile RenameProfile, ids []string) (Job, error) {
	if e := validateRenameProfile(profile); e != nil {
		return Job{}, e
	}
	if len(ids) < 1 || len(ids) > 500 {
		return Job{}, errors.New("Select 1 to 500 files to rename")
	}
	ids = append([]string{}, ids...)
	return s.backgroundTask("renamepreview", "Preparing filename suggestions; no files are changed", 3*time.Minute, func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		s.mu.Lock()
		root, at := s.root(profile.Kind), s.scan.At
		items := []Item{}
		for _, id := range ids {
			it, e := s.get(id)
			if e != nil || it.Kind != profile.Kind {
				s.mu.Unlock()
				return nil, errors.New("Select files from one connected section")
			}
			items = append(items, it)
		}
		s.mu.Unlock()
		sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Path) < strings.ToLower(items[j].Path) })
		rows := []map[string]any{}
		names := map[string]string{}
		destinations := map[string]string{}
		choices := map[string]string{}
		moveIDs := []string{}
		for i, it := range items {
			if e := progress(i, len(items), "Preparing "+it.Name); e != nil {
				return nil, e
			}
			name, e := proposedRename(it, root, profile, i)
			row := map[string]any{"id": it.ID, "from": it.Path, "to": it.Path}
			if e != nil {
				row["reason"] = e.Error()
			} else if strings.EqualFold(name, it.Name) {
				row["reason"] = "Already has the proposed name"
			} else {
				names[it.ID] = name
				destinations[it.ID] = it.Folder
				if profile.Conflict == "keepboth" {
					choices[it.ID] = "keepboth"
				}
				moveIDs = append(moveIDs, it.ID)
				row["to"] = filepath.ToSlash(filepath.Join(it.Folder, name+it.Ext))
			}
			rows = append(rows, row)
		}
		if len(moveIDs) == 0 {
			return map[string]any{"noop": true, "rows": rows}, nil
		}
		p, e := s.planNamesOptionsContext(ctx, "rename", moveIDs, "", "", "", names, &MoveOptions{Choices: choices, Destinations: destinations, FastRename: true, SkipConflicts: profile.Conflict == "skip"}, progress)
		if e != nil {
			return nil, e
		}
		for _, row := range rows {
			if row["reason"] != nil {
				continue
			}
			found := false
			for _, st := range p.Steps {
				if st.Source == filepath.Join(root, filepath.FromSlash(row["from"].(string))) {
					rel, _ := filepath.Rel(root, st.Dest)
					row["to"] = filepath.ToSlash(rel)
					found = true
					break
				}
			}
			if !found {
				row["reason"] = "Name conflict: skipped"
				row["to"] = row["from"]
			}
		}
		if p.Status == "noop" {
			return map[string]any{"noop": true, "rows": rows}, nil
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.scan.At != at || s.root(profile.Kind) != root {
			delete(s.plans, p.ID)
			return nil, errors.New("Library changed; prepare this preview again")
		}
		p.Organized, p.Renamed = true, true
		s.plans[p.ID] = p
		return map[string]any{"plan": p, "rows": rows}, nil
	})
}

// Native renames do not copy or delete file bytes. Verify size, nanosecond stamp
// and four bounded content samples instead of reading multi-GB videos twice.
// These records are restricted to same-directory rename operations. Exact
// duplicate detection and ordinary recovery/copy operations use full hashes.
// Explicit permanent deletion has a separate identity and sampled change guard.
func recordedStepHash(ctx context.Context, st Step, path string, progress func(int64) error) (string, error) {
	if st.DeleteCheck {
		return deletionStepHash(ctx, st, path, progress)
	}
	if !st.QuickHash {
		return hashContextProgress(ctx, path, progress)
	}
	if st.SourceRoot != st.DestRoot || filepath.Dir(st.Source) != filepath.Dir(st.Dest) {
		return "", errors.New("Fast verification is restricted to same-folder renames")
	}
	if info, e := os.Lstat(path); e != nil || !info.Mode().IsRegular() {
		return "", errors.New("Renaming links or special files is blocked")
	}
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	before, e := f.Stat()
	if e != nil {
		return "", e
	}
	if !before.Mode().IsRegular() || before.Size() != st.Size || st.Modified != 0 && before.ModTime().UnixNano() != st.Modified {
		return "", errors.New("Renamed file size or timestamp changed")
	}
	h := sha256.New()
	fmt.Fprintf(h, "WILMA rename v1 %d\n", before.Size())
	const block = int64(64 << 10)
	offsets := []int64{0}
	if before.Size() > 4*block {
		offsets = []int64{0, before.Size() / 3, 2 * before.Size() / 3, before.Size() - block}
	}
	var done int64
	for _, off := range offsets {
		if e := ctx.Err(); e != nil {
			return "", e
		}
		n := min(block, before.Size()-off)
		if len(offsets) == 1 {
			n = before.Size()
		}
		fmt.Fprintf(h, "%d:%d\n", off, n)
		if _, e = io.CopyN(h, io.NewSectionReader(f, off, n), n); e != nil {
			return "", e
		}
		done += n
		if progress != nil {
			if e = progress(done); e != nil {
				return "", e
			}
		}
	}
	after, e := os.Stat(path)
	if e != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", errors.New("File changed while checking the rename")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileRecordedStepHash(st Step, path string) (string, error) {
	return recordedStepHash(context.Background(), st, path, nil)
}
