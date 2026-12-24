package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type workshopReq struct {
	approved                    map[string]string
	Generation                  string
	Verified                    bool
	Pairs                       []wsPair
	Refresh                     bool
	Action, From, To, ID, Token string
	Closed                      bool
	IDs                         []string
	Format                      string
	Limit, Quality              int
}
type wsEntry struct {
	Path string
	Size int64
	Dir  bool
}
type wsPair struct {
	From, To, Signature string
	Bytes               int64
	Files               int
}
type wsChange struct {
	Path, Before, After string
	Count               int
}
type wsPlan struct {
	More                  []wsPair `json:",omitempty"`
	ID, Root, Token, Date string
	Pair                  wsPair
	Changes               []wsChange
	Reasons               []string
	Checked, Refs         int
	Done                  bool
	Recovery              string `json:",omitempty"`
}
type wsProgress func(string)

func wsSum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func wsKey(s string) string { return strings.ToLower(strings.ReplaceAll(s, "\\", "/")) }
func wsName(s string) bool {
	return validName(s) == nil && !strings.HasPrefix(strings.ToLower(s), ".wlstudio")
}
func wsBlock(err error, p string) error {
	if err != nil {
		return err
	}
	return fmt.Errorf("Unsupported link or special file at %s", p)
}
func wsWalk(ctx context.Context, root string, fn func(string, string, os.FileInfo) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		st, e := d.Info()
		if e != nil {
			return e
		}
		if st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || (!st.Mode().IsRegular() && !st.IsDir()) {
			return wsBlock(nil, p)
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return e
		}
		if rel == "." {
			if !st.IsDir() {
				return wsBlock(nil, p)
			}
			return nil
		}
		if validName(d.Name()) != nil {
			return fmt.Errorf("Unsupported filename at %s", p)
		}
		return fn(p, filepath.ToSlash(rel), st)
	})
}
func wsInventory(ctx context.Context, dir string) ([]wsEntry, error) {
	var entries []wsEntry
	err := wsWalk(ctx, dir, func(p, rel string, st os.FileInfo) error {
		n := st.Size()
		if st.IsDir() {
			n = 0
		}
		entries = append(entries, wsEntry{rel, n, st.IsDir()})
		return nil
	})
	return entries, err
}
func wsDigest(ctx context.Context, dir string, list []wsEntry, show wsProgress) (string, error) {
	return wsDigestFiles(ctx, dir, list, show, nil)
}
func wsDigestFiles(ctx context.Context, dir string, list []wsEntry, show wsProgress, collect func(wsEntry, string, os.FileInfo)) (string, error) {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, x := range list {
		enc.Encode(x)
		if x.Dir {
			if collect != nil {
				collect(x, "", nil)
			}
			continue
		}
		show("Checking " + filepath.Base(dir) + " / " + x.Path)
		p, e := safe(dir, x.Path)
		if e != nil {
			return "", e
		}
		var initial os.FileInfo
		if collect != nil {
			initial, e = os.Lstat(p)
			if e != nil || !initial.Mode().IsRegular() || initial.Size() != x.Size {
				return "", errors.New("Backup changed during verification")
			}
		}
		digest, e := hashContext(ctx, p)
		if e != nil {
			return "", e
		}
		enc.Encode(digest)
		if collect != nil {
			collect(x, digest, initial)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func wsDuplicates(ctx context.Context, root string, show wsProgress) ([]wsPair, error) {
	base := filepath.Join(root, "CustomAssets")
	st, e := os.Lstat(base)
	if e != nil || !st.IsDir() || st.Mode()&(os.ModeIrregular|os.ModeSymlink) != 0 {
		return nil, wsBlock(e, base)
	}
	dirs, e := os.ReadDir(base)
	if e != nil {
		return nil, e
	}
	groups := map[string][]string{}
	trees := map[string][]wsEntry{}
	for i, d := range dirs {
		if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return nil, wsBlock(nil, filepath.Join(base, d.Name()))
		}
		if !d.IsDir() || !wsName(d.Name()) {
			continue
		}
		show(fmt.Sprintf("Comparing folder layouts %d / %d · %s", i+1, len(dirs), d.Name()))
		list, e := wsInventory(ctx, filepath.Join(base, d.Name()))
		if e != nil {
			return nil, e
		}
		b, _ := json.Marshal(list)
		key := wsSum(b)
		trees[d.Name()] = list
		groups[key] = append(groups[key], d.Name())
	}
	matches := []wsPair{}
	for _, names := range groups {
		if len(names) < 2 {
			continue
		}
		sort.Slice(names, func(i, j int) bool {
			if len(names[i]) != len(names[j]) {
				return len(names[i]) < len(names[j])
			}
			return names[i] < names[j]
		})
		seen := map[string]string{}
		for _, n := range names {
			list := trees[n]
			var total int64
			files := 0
			for _, it := range list {
				if !it.Dir {
					files++
					total += it.Size
				}
			}
			if total == 0 {
				continue
			}
			key, e := wsDigest(ctx, filepath.Join(base, n), list, show)
			if e != nil {
				return nil, e
			}
			if first := seen[key]; first != "" {
				matches = append(matches, wsPair{n, first, key, total, files})
			} else {
				seen[key] = n
			}
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Bytes > matches[j].Bytes })
	return matches, nil
}

// Preserve the original JSON bytes, including number precision and key order.
// Only complete string values pointing into a verified tree can be changed.
func wsStrings(b []byte, visit func(string, bool) (string, error)) ([]byte, int, error) {
	body := bytes.TrimPrefix(b, []byte{239, 187, 191})
	if !utf8.Valid(body) || !json.Valid(body) {
		return nil, 0, errors.New("Unreadable JSON")
	}
	var out bytes.Buffer
	last, n := 0, 0
	for i := len(b) - len(body); i < len(b); i++ {
		if b[i] != '"' {
			continue
		}
		start := i
		i++
		for i < len(b) && b[i] != '"' {
			if b[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(b) {
			return nil, 0, errors.New("Incomplete string")
		}
		raw := b[start : i+1]
		if !bytes.ContainsAny(raw, "/\\") {
			continue
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, 0, err
		}
		j := i + 1
		for j < len(b) && bytes.IndexByte([]byte(" \n\r\t"), b[j]) >= 0 {
			j++
		}
		replacement, e := visit(v, j < len(b) && b[j] == ':')
		if e != nil {
			return nil, 0, e
		}
		if v == replacement {
			continue
		}
		// A matching filename in free text must never authorise a rewrite.
		if !knownPathValue(b, start) {
			return nil, 0, errors.New("Unrecognised field contains a matching path. Kept the entire save")
		}
		s, _ := json.Marshal(replacement)
		out.Write(b[last:start])
		out.Write(s)
		last = i + 1
		n++
	}
	if n == 0 {
		return b, 0, nil
	}
	out.Write(b[last:])
	if !json.Valid(out.Bytes()[len(b)-len(body):]) {
		return nil, 0, errors.New("Invalid rewrite")
	}
	return out.Bytes(), n, nil
}
func wsRef(v string) (prefix, folder, sub string) {
	norm := strings.ReplaceAll(v, "\\", "/")
	if len(norm) >= 13 && strings.EqualFold(norm[:13], "CustomAssets/") {
		prefix = v[:13]
		norm = norm[13:]
	}
	folder, sub, _ = strings.Cut(norm, "/")
	return
}
func wsRead(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() < 0 || st.Size() > 128<<20 {
		return nil, errors.New("Not a regular file or over 128 MiB")
	}
	b := make([]byte, int(st.Size()))
	if _, e = io.ReadFull(f, b); e != nil {
		return nil, e
	}
	if !sameVersion(path, st) {
		return nil, errors.New("File changed during read")
	}
	return b, nil
}

type wsLinks struct {
	consumers       map[string][]string
	version         string
	BySave          map[string][]string
	Skipped         []string
	Checked, Reused int
	Issues          []AuditIssue
	When            string
}
type linkEntry struct {
	Size, Modified int64
	Refs           []string
	Digest         string
}
type linkStore struct {
	Root    string
	Records map[string]linkEntry
}

func wsLinkCache(ctx context.Context, snap snapshot, show wsProgress, refresh bool) (wsLinks, error) {
	return mapSaveLinks(ctx, snap, show, refresh, true)
}
func mapSaveLinks(ctx context.Context, snap snapshot, show wsProgress, refresh, persist bool) (wsLinks, error) {
	h := sha256.New()
	version := json.NewEncoder(h)
	r := wsLinks{consumers: map[string][]string{}, BySave: map[string][]string{}, Skipped: []string{}, Issues: []AuditIssue{}}
	cache := filepath.Join(snap.dir, "asset-links-v4-"+wsSum([]byte(snap.root))[:24]+".json")
	old := linkStore{}
	if persist && !refresh {
		if st, e := os.Stat(cache); e == nil && st.Size() < 128<<20 {
			if b, e := os.ReadFile(cache); e == nil {
				if json.Unmarshal(b, &old) != nil || old.Root != snap.root {
					old = linkStore{}
				}
			}
		}
	}
	next := linkStore{snap.root, map[string]linkEntry{}}
	assets := map[string]string{}
	total := 0
	for _, x := range snap.items {
		switch x.Kind {
		case "assets":
			assets[wsKey(x.Path)] = x.ID
		case "collections", "scenes", "poses":
			total++
		}
	}
	for _, x := range snap.items {
		if x.Kind != "collections" && x.Kind != "scenes" && x.Kind != "poses" {
			continue
		}
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		r.Checked++
		show(fmt.Sprintf("Saves %d / %d · %d reused · %s", r.Checked, total, r.Reused, x.Path))
		rec, ok := old.Records[x.Path]
		issue := AuditIssue{ID: x.ID, Path: x.Path, Missing: []string{}}
		path, e := safe(snap.root, x.Path)
		var b []byte
		if e == nil {
			b, e = wsRead(path)
		}
		sum := wsSum(b)
		if ok && e == nil && rec.Size == x.Size && rec.Modified == x.Modified && rec.Digest == sum {
			r.Reused++
		} else {
			rec = linkEntry{Size: x.Size, Modified: x.Modified, Digest: sum}
			if e == nil && (bytes.HasPrefix(b, []byte{255, 254}) || bytes.HasPrefix(b, []byte{254, 255})) {
				var decoded any
				decoded, e = decodeSave(b)
				if e == nil {
					b, e = json.Marshal(decoded)
				}
			}
			if e == nil {
				set := map[string]bool{}
				_, _, e = wsStrings(b, func(v string, key bool) (string, error) {
					if key {
						return v, nil
					}
					_, folder, sub := wsRef(v)
					if folder == "" || sub == "" || strings.Contains(v, ":") {
						return v, nil
					}
					k := folder + "/" + sub
					if !set[k] {
						rec.Refs = append(rec.Refs, k)
						set[k] = true
					}
					return v, nil
				})
			}
			if e != nil {
				issue.Error = e.Error()
				r.Skipped = append(r.Skipped, x.Path)
				r.Issues = append(r.Issues, issue)
				continue
			}
		}
		if persist {
			next.Records[x.Path] = rec
		}
		_ = version.Encode([2]string{x.Path, sum})
		issue.References = len(rec.Refs)
		used := map[string]bool{}
		for _, rel := range rec.Refs {
			k := wsKey("CustomAssets/" + rel)
			if id := assets[k]; id != "" {
				if !used[id] {
					r.BySave[x.ID] = append(r.BySave[x.ID], id)
					used[id] = true
					r.consumers[k] = append(r.consumers[k], x.ID)
				}
			} else {
				ext := strings.ToLower(filepath.Ext(rel))
				if supportedDependencyExt(ext) {
					issue.Missing = append(issue.Missing, rel)
				}
			}
		}
		if len(issue.Missing) > 0 {
			r.Issues = append(r.Issues, issue)
		}
	}
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	r.version = fmt.Sprintf("%x", h.Sum(nil))
	if persist && (len(next.Records) != r.Reused || len(old.Records) != len(next.Records)) {
		if e := writeLinkIndex(cache, next); e != nil {
			return r, e
		}
	}
	r.When = time.Now().Format(time.RFC3339)
	return r, nil
}
func wsReview(ctx context.Context, root, from, to string, show wsProgress) (wsPlan, error) {
	return wsMany(ctx, root, []wsPair{{From: from, To: to}}, show, true)
}
func (p wsPlan) pairs() []wsPair { return append([]wsPair{p.Pair}, p.More...) }
func wsMoved(p wsPlan, i int) string {
	name := "Assets"
	if i > 0 {
		name += fmt.Sprint(i)
	}
	return filepath.Join(wsHold(p), name)
}
func (q workshopReq) pairs() []wsPair {
	if len(q.Pairs) > 0 {
		return q.Pairs
	}
	return []wsPair{{From: q.From, To: q.To}}
}
func wsMany(ctx context.Context, root string, pairs []wsPair, show wsProgress, requireRefs bool) (wsPlan, error) {
	plan := wsPlan{Root: root, Changes: []wsChange{}, Reasons: []string{}}
	if len(pairs) < 1 || len(pairs) > 500 {
		return plan, errors.New("Choose 1 to 500 pairs")
	}
	sources := map[string]wsPair{}
	all := map[string]bool{}
	used := map[string]bool{}
	kept := map[string]string{}
	paths := map[string]map[string]bool{}
	for i, raw := range pairs {
		from, to := raw.From, raw.To
		pair := wsPair{From: from, To: to}
		if _, exists := sources[wsKey(to)]; exists || all[wsKey(from)] {
			return plan, errors.New("Overlapping merge. Choose one direction per group")
		}
		all[wsKey(from)] = true
		all[wsKey(to)] = true
		if !wsName(from) || !wsName(to) || strings.EqualFold(from, to) || strings.EqualFold(to, "CustomAssets") || strings.EqualFold(from, "CustomAssets") {
			return plan, errors.New("Choose two different asset folders")
		}
		targets := map[string]bool{}
		for _, name := range []string{from, to} {
			if name == to && kept[to] != "" && kept[to] == pair.Signature && pair.Bytes > 0 {
				continue
			}
			dir, e := safe(root, "CustomAssets/"+name)
			if e != nil {
				return plan, e
			}
			st, e := os.Lstat(filepath.Join(root, "CustomAssets"))
			if e != nil || !st.IsDir() || st.Mode()&(os.ModeIrregular|os.ModeSymlink) != 0 {
				return plan, wsBlock(e, dir)
			}
			list, e := wsInventory(ctx, dir)
			if e != nil {
				return plan, e
			}
			hash, e := wsDigest(ctx, dir, list, show)
			if e != nil {
				return plan, e
			}
			if name == from {
				pair.Signature = hash
				for _, x := range list {
					if !x.Dir {
						pair.Files++
						pair.Bytes += x.Size
						targets[x.Path] = true
					}
				}
			} else if hash != pair.Signature || pair.Bytes == 0 {
				return plan, errors.New("Folder contents differ. Run the exact folder check again")
			}
		}
		kept[to] = pair.Signature
		sources[wsKey(from)] = pair
		paths[wsKey(from)] = targets
		if i == 0 {
			plan.Pair = pair
		} else {
			plan.More = append(plan.More, pair)
		}
	}
	if e := scanMergeConsumers(ctx, &plan, sources, all, used, paths, show, requireRefs); e != nil {
		return plan, e
	}
	b, _ := json.Marshal(plan)
	plan.Token = wsSum(b)
	return plan, nil
}

// Use the same conservative scanner during review, commit and retirement.
// With no targets (retirement), every surviving reference blocks cleanup.
func scanMergeConsumers(ctx context.Context, plan *wsPlan, sources map[string]wsPair, all, used map[string]bool, paths map[string]map[string]bool, show wsProgress, requireRefs bool) error {
	root := plan.Root
	match := wsMatcher(sources)
	block := func(s string) {
		if len(plan.Reasons) < 20 {
			plan.Reasons = append(plan.Reasons, s)
		}
	}

	e := wsWalk(ctx, root, func(p, rel string, st os.FileInfo) error {
		if st.IsDir() {
			if rel == ".wlstudio-recovery" {
				return nil
			}
			if strings.HasPrefix(rel, ".wlstudio") && !strings.Contains(rel, "/") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(rel))
		asset := strings.HasPrefix(wsKey(rel), "customassets/")
		switch ext {
		case ".json", ".mtl", ".obj", ".gltf", ".ini", ".xml", ".txt", ".csv", ".cfg", ".lua":
		case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".tga", ".bmp", ".dds", ".apng", ".wav", ".ogg", ".mp4", ".webm", ".mp3", ".avi", ".m4v", ".mov", ".flac", ".mkv", ".tif", ".tiff", ".hdr", ".exr", ".ico":
			return nil
		case ".fbx", ".glb", ".bin":
			if !asset {
				block("Unverified file · " + rel)
				return nil
			}
		case ".wlsave", ".zip":
			return nil
		default:
			if !asset || all[strings.SplitN(wsKey(rel), "/", 3)[1]] {
				block("Unverified file · " + rel)
			}
			return nil
		}
		show("Checking dependencies · " + rel)
		if ext != ".json" && ext != ".gltf" {
			hit, er := wsMentions(ctx, p, match)
			if er != nil || hit {
				block("Check secondary reference · " + rel)
			}
			return nil
		}
		b, er := wsRead(p)
		if er != nil {
			block("Unreadable · " + rel)
			return nil
		}
		plan.Checked++
		rewriteable := ext == ".json" && !asset && (allowed("scenes", rel) || allowed("collections", rel) || allowed("poses", rel)) && !strings.HasSuffix(wsKey(rel), ".hairfix.json")
		data, n, er := wsStrings(b, func(v string, key bool) (string, error) {
			prefix, folder, sub := wsRef(v)
			k := wsKey(folder)
			pair, ok := sources[k]
			if !ok || sub == "" {
				if match(wsKey(v) + "/") {
					return v, errors.New("Indirect or absolute reference")
				}
				return v, nil
			}
			used[k] = true
			to := pair.To
			targets := paths[k]
			if key || !rewriteable || !targets[sub] || strings.Contains(v, "\uFFFD") {
				return v, errors.New("Unresolved asset path")
			}
			return prefix + to + v[len(prefix)+len(folder):], nil
		})
		if er != nil {
			block(er.Error() + " · " + rel)
			return nil
		}
		if n > 0 {
			plan.Changes = append(plan.Changes, wsChange{rel, wsSum(b), wsSum(data), n})
			plan.Refs += n
		}
		return nil
	})
	if e != nil {
		return e
	}
	if requireRefs {
		for _, pair := range plan.pairs() {
			if !used[wsKey(pair.From)] {
				block("No verified direct references for " + pair.From + ". Leave it in place.")
			}
		}
	}
	return nil
}

// Only check suffixes immediately preceding path separators. The amount
// of work per byte is independent of the number of duplicate folders.
func wsMatcher(sources map[string]wsPair) func(string) bool {
	type node struct {
		next map[byte]*node
		leaf bool
	}
	root := &node{}
	for key := range sources {
		n := root
		for i := len(key) - 1; i >= 0; i-- {
			if n.next == nil {
				n.next = map[byte]*node{}
			}
			if n.next[key[i]] == nil {
				n.next[key[i]] = &node{}
			}
			n = n.next[key[i]]
		}
		n.leaf = true
	}
	return func(s string) bool {
		for i := 0; i < len(s); i++ {
			if s[i] != '/' {
				continue
			}
			n := root
			for j := i - 1; j >= 0; j-- {
				n = n.next[s[j]]
				if n == nil {
					break
				}
				if n.leaf && (j == 0 || strings.ContainsRune("/ \t\n\r\"'=(", rune(s[j-1]))) {
					return true
				}
			}
		}
		return false
	}
}
func wsMentions(ctx context.Context, p string, match func(string) bool) (bool, error) {
	f, e := os.Open(p)
	if e != nil {
		return false, e
	}
	defer f.Close()
	buf := make([]byte, 128<<10)
	tail := ""

	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		n, err := f.Read(buf)
		s := wsKey(tail + string(buf[:n]))
		if match(s) {
			return true, nil
		}
		tail = string(buf[max(0, n-2048):n])
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}

func wsJournal(dir, id string) string { return filepath.Join(dir, "asset-merge-"+id+".json") }
func wsHold(p wsPlan) string          { return filepath.Join(filepath.Dir(p.Root), "WILMA-Recovery-"+p.ID) }
func wsReadPlan(dir, root, id string) (wsPlan, error) {
	var p wsPlan
	if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return p, errors.New("Invalid recovery ID")
	}
	b, e := os.ReadFile(wsJournal(dir, id))
	if e != nil {
		return p, e
	}
	if json.Unmarshal(b, &p) != nil || p.Root != root || p.ID != id || !wsName(p.Pair.From) || !wsName(p.Pair.To) {
		return p, errors.New("Recovery record does not match this library")
	}
	for _, c := range p.Changes {
		if !strings.EqualFold(filepath.Ext(c.Path), ".json") || !(allowed("scenes", c.Path) || allowed("collections", c.Path) || allowed("poses", c.Path)) {
			return p, errors.New("Invalid recovery destination")
		}
	}
	return p, nil
}
func wsList(dir, root string) ([]wsPlan, error) {
	records, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	list := []wsPlan{}
	for _, f := range records {
		if strings.HasPrefix(f.Name(), "asset-merge-") && strings.HasSuffix(f.Name(), ".json") {
			id := strings.TrimSuffix(strings.TrimPrefix(f.Name(), "asset-merge-"), ".json")
			p, e := wsReadPlan(dir, root, id)
			if e == nil {
				p.Changes = nil
				p.Recovery = wsHold(p)
				list = append(list, p)
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Date > list[j].Date })
	return list, nil
}
func wsWrite(path string, b []byte, mode os.FileMode) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e == nil {
		hash, er := fileHash(path)
		if er != nil || hash != wsSum(b) {
			return errors.New("Copy verification failed")
		}
	}
	return e
}
func wsSwap(path, expected string, data []byte) error {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() {
		return wsBlock(e, path)
	}
	tmp := filepath.Join(filepath.Dir(path), ".wlstudio-"+uid()+".tmp")
	if e = wsWrite(tmp, data, st.Mode().Perm()); e != nil {
		return e
	}
	want := wsSum(data)
	staged, e := verifyVersion(tmp, want)
	if e != nil {
		return e
	}
	defer func() {
		if sameVersion(tmp, staged) {
			if now, er := verifyVersion(tmp, want); er == nil && sameVersion(tmp, now) {
				_ = os.Remove(tmp)
			}
		}
	}()
	live, e := verifyVersion(path, expected)
	if e != nil || gameRunning() || !os.SameFile(live, st) || !sameVersion(tmp, staged) || !sameVersion(path, live) {
		return fmt.Errorf("Close Wild Life and confirm the file has not changed · %s", path)
	}
	if e = os.Rename(tmp, path); e != nil {
		return e
	}
	_, e = verifyVersion(path, want)
	return e
}
func wsCheckTree(dir, want string, show wsProgress) error {
	ctx := context.Background()
	list, e := wsInventory(ctx, dir)
	if e != nil {
		return e
	}
	hash, e := wsDigest(ctx, dir, list, show)
	if e != nil {
		return e
	}
	if hash != want {
		return fmt.Errorf("Folder contents changed · %s", dir)
	}
	return nil
}
func wsUndo(dir string, p wsPlan, show wsProgress) error {
	if gameRunning() {
		return errors.New("Close Wild Life before restoring")
	}
	hold := wsHold(p)
	st, e := os.Lstat(hold)
	if e != nil || !st.IsDir() || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return wsBlock(e, hold)
	}
	var moves [][2]string
	for i, pair := range p.pairs() {
		if !wsName(pair.From) || !wsName(pair.To) {
			return errors.New("Invalid folder record")
		}
		moved := wsMoved(p, i)
		live, e := safe(p.Root, "CustomAssets/"+pair.From)
		if e != nil {
			return e
		}
		_, err := os.Lstat(moved)
		if err == nil {
			if _, e = os.Lstat(live); !os.IsNotExist(e) {
				return errors.New("The old folder name is occupied. No files replaced")
			}
			if e = wsCheckTree(moved, pair.Signature, show); e != nil {
				return e
			}
		} else if !os.IsNotExist(err) {
			return err
		} else if e = wsCheckTree(live, pair.Signature, show); e != nil {
			return e
		}
		if err == nil {
			moves = append(moves, [2]string{moved, live})
		}
	}
	var toRestore []int
	for i, c := range p.Changes {
		path, e := safe(p.Root, c.Path)
		if e != nil {
			return e
		}
		h, e := fileHash(path)
		if e != nil {
			return e
		}
		if h == c.Before {
			continue
		}
		if h != c.After {
			return fmt.Errorf("Save edited since consolidation · %s. Restore manually from %s", c.Path, hold)
		}
		src, e := safe(hold, fmt.Sprintf("save-%d.json", i))
		if e != nil {
			return e
		}
		b, e := wsRead(src)
		if e != nil || wsSum(b) != c.Before {
			return fmt.Errorf("Damaged backup · %s", c.Path)
		}
		toRestore = append(toRestore, i)
	}
	record, er := wsReadPlan(dir, p.Root, p.ID)
	if er != nil {
		return er
	}
	var intent wsPlan
	raw, er := wsRead(filepath.Join(hold, "manifest.json"))
	if er != nil || json.Unmarshal(raw, &intent) != nil || intent.ID != p.ID || intent.Root != p.Root || intent.Token != p.Token ||
		!slices.Equal(intent.pairs(), p.pairs()) || !slices.Equal(intent.Changes, p.Changes) ||
		record.Token != p.Token || !slices.Equal(record.pairs(), p.pairs()) || !slices.Equal(record.Changes, p.Changes) {
		return errors.New("Recovery data changed")
	}
	record.Done = false
	if e = atomicJSON(wsJournal(dir, p.ID), record); e != nil {
		return e
	}
	for _, m := range moves {
		if e = renameDirectoryNoReplace(m[0], m[1]); e != nil {
			return e
		}
	}
	for _, i := range toRestore {
		c := p.Changes[i]
		src, e := safe(hold, fmt.Sprintf("save-%d.json", i))
		if e != nil {
			return e
		}
		original, e := wsRead(src)
		if e != nil || wsSum(original) != c.Before {
			return fmt.Errorf("Damaged backup · %s", c.Path)
		}

		show("Restoring " + c.Path)
		path, e := safe(p.Root, c.Path)
		if e != nil {
			return e
		}
		if e = wsSwap(path, c.After, original); e != nil {
			return e
		}
	}
	for _, c := range p.Changes {
		path, er := safe(p.Root, c.Path)
		if er != nil {
			return er
		}
		if _, er = verifyVersion(path, c.Before); er != nil {
			return er
		}
	}
	return renameDirectoryNoReplace(wsJournal(dir, p.ID), wsJournal(dir, p.ID)+".restored")
}
func wsApply(dir string, p wsPlan, show wsProgress) (err error) {
	if e := checkRecoverableConsumers(dir, p); e != nil {
		return e
	}
	prior, err := wsList(dir, p.Root)
	if err != nil {
		return err
	}
	for _, record := range prior {
		if !record.Done {
			return errors.New("Finish interrupted recovery in Merge history before another merge")
		}
	}
	if p.ID == "" || len(p.Reasons) > 0 || p.Refs == 0 || gameRunning() {
		return errors.New("Close Wild Life and resolve all review warnings first")
	}
	var e error
	p.Date = time.Now().UTC().Format(time.RFC3339Nano)
	hold := wsHold(p)
	if e = os.Mkdir(hold, 0700); e != nil {
		return e
	}
	for i, c := range p.Changes {
		path, e := safe(p.Root, c.Path)
		if e != nil {
			return e
		}
		b, e := wsRead(path)
		if e != nil || wsSum(b) != c.Before {
			return fmt.Errorf("Save changed · %s", c.Path)
		}
		if e = wsWrite(filepath.Join(hold, fmt.Sprintf("save-%d.json", i)), b, 0600); e != nil {
			return e
		}
	}
	intent, e := json.MarshalIndent(p, "", "  ")
	if e != nil {
		return e
	}
	if e = wsWrite(filepath.Join(hold, "manifest.json"), intent, 0600); e != nil {
		return e
	}
	if e = wsWrite(wsJournal(dir, p.ID), intent, 0600); e != nil {
		return e
	}
	defer func() {
		if err != nil {
			if re := wsUndo(dir, p, show); re != nil {
				err = fmt.Errorf("%v. Recovery required at %s · %v", err, hold, re)
			} else {
				err = fmt.Errorf("%v. Rolled back", err)
			}
		}
	}()
	// Regenerate one checked change at a time from the verified backup.
	// Its digest must exactly match the version approved in the review.
	redirects := map[string]string{}
	for _, pair := range p.pairs() {
		redirects[wsKey(pair.From)] = pair.To
	}
	for i, c := range p.Changes {
		if gameRunning() {
			return errors.New("Close Wild Life first")
		}
		show("Updating " + c.Path)
		original, e := wsRead(filepath.Join(hold, fmt.Sprintf("save-%d.json", i)))
		if e != nil || wsSum(original) != c.Before {
			return fmt.Errorf("Damaged backup · %s", c.Path)
		}
		changed, n, e := wsStrings(original, func(v string, key bool) (string, error) {
			prefix, folder, sub := wsRef(v)
			if to, ok := redirects[wsKey(folder)]; ok && !key && sub != "" {
				return prefix + to + v[len(prefix)+len(folder):], nil
			}
			return v, nil
		})
		if e != nil || n != c.Count || wsSum(changed) != c.After {
			return fmt.Errorf("Changed since review · %s", c.Path)
		}

		path, e := safe(p.Root, c.Path)
		if e != nil {
			return e
		}
		if e = wsSwap(path, c.Before, changed); e != nil {
			return e
		}
	}
	// A second pass catches references introduced while the saves were being updated.
	post, e := wsMany(context.Background(), p.Root, p.pairs(), show, false)
	if e != nil {
		return e
	}
	if post.Refs != 0 || len(post.Reasons) != 0 || !slices.Equal(post.pairs(), p.pairs()) {
		return errors.New("Dependencies changed while merging")
	}
	for _, c := range p.Changes {
		path, e := safe(p.Root, c.Path)
		if e != nil {
			return e
		}
		if h, er := fileHash(path); er != nil || h != c.After {
			return fmt.Errorf("Changed during merge · %s", c.Path)
		}
	}
	if gameRunning() {
		return errors.New("Wild Life was opened")
	}
	for i, pair := range p.pairs() {
		if gameRunning() {
			return errors.New("Wild Life was opened")
		}
		old, e := safe(p.Root, "CustomAssets/"+pair.From)
		if e != nil {
			return e
		}
		target := wsMoved(p, i)
		if e = renameDirectoryNoReplace(old, target); e != nil {
			return e
		}
		if e = wsCheckTree(target, pair.Signature, show); e != nil {
			return e
		}
	}
	// A keeper may have changed after the post-rewrite dependency pass.
	checked := map[string]bool{}
	for _, pair := range p.pairs() {
		if checked[pair.To] {
			continue
		}
		checked[pair.To] = true
		show("Verifying kept folder · " + pair.To)
		target, er := safe(p.Root, "CustomAssets/"+pair.To)
		if er != nil {
			return er
		}
		if er = wsCheckTree(target, pair.Signature, show); er != nil {
			return er
		}
	}
	p.Done = true
	return atomicJSON(wsJournal(dir, p.ID), p)
}

type wsExport struct {
	Count         int
	Before, After int64
	Folder        string
	Skipped       []string
}

func wsProcess(ctx context.Context, snap snapshot, q workshopReq, show wsProgress, log *resizeRecord) (wsExport, error) {
	r := wsExport{Skipped: []string{}}
	if len(q.IDs) == 0 || len(q.IDs) > 500 {
		return r, errors.New("Select 1 to 500 images per pass")
	}
	byID := make(map[string]*Item, len(q.IDs))
	for _, id := range q.IDs {
		if _, ok := byID[id]; ok {
			return r, errors.New("Duplicate image selection")
		}
		byID[id] = nil
	}
	for i := range snap.items {
		it := &snap.items[i]
		if _, ok := byID[it.ID]; ok {
			byID[it.ID] = it
		}
	}
	dest := filepath.Join(snap.dir, "Optimised copies", "Pass-"+uid()[:10])
	for i, id := range q.IDs {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		x := byID[id]
		if x == nil || (x.Kind != "assets" && x.Kind != "media") {
			return r, errors.New("Refresh the file list")
		}
		show(fmt.Sprintf("Image %d / %d · %s", i+1, len(q.IDs), x.Path))
		path, e := safe(snap.root, x.Path)
		if x.Kind == "media" {
			path, e = safe(snap.media, x.Path)
		}
		if e != nil {
			return r, e
		}
		skip := func(reason string) { r.Skipped = append(r.Skipped, x.Path+" · "+reason) }
		if log != nil && !installedColour.MatchString(x.Name) {
			skip("Uncertain texture role. Export a separate copy instead")
			continue
		}
		if x.Size > maxSource || x.Size <= 0 {
			skip("Over the file limit or empty")
			continue
		}
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() || st.ModTime().UnixMilli() != x.Modified || st.Size() != x.Size {
			skip("Changed since scan")
			continue
		}
		b, e := wsRead(path)
		if e != nil || int64(len(b)) != x.Size {
			skip("Unreadable")
			continue
		}
		if log != nil && q.approved != nil && q.approved[x.ID] != wsSum(b) {
			return r, fmt.Errorf("Texture changed since review · %s", x.Path)
		}
		if q.Limit > 0 && max(x.Width, x.Height) <= q.Limit {
			skip("Already within size")
			continue
		}
		format := q.Format
		if format == "same" {
			if x.Ext == ".png" {
				format = "png"
			} else {
				format = "jpg"
			}
		}
		plan, e := makeVariant(*x, b, variantRequest{Format: format, Limit: q.Limit, Quality: q.Quality})
		if e != nil {
			skip(e.Error())
			continue
		}
		if plan.After >= plan.Before {
			skip("No saving")
			continue
		}
		if log != nil {
			if x.Kind != "assets" || max(plan.Width, plan.Height) <= q.Limit {
				return r, errors.New("Only installed textures above the selected resolution can be resized")
			}
			if e = log.prepare(snap, x.Path, b, plan.data); e != nil {
				return r, e
			}
			r.Count++
			r.Before += int64(plan.Before)
			r.After += int64(plan.After)
			continue
		}
		if r.Folder == "" {
			if e = os.MkdirAll(dest, 0700); e != nil {
				return r, e
			}
			r.Folder = dest
		}
		rel := x.Path
		if format == "jpg" && x.Ext == ".png" {
			rel += ".jpg"
		} else if format == "png" && x.Ext != ".png" {
			rel += ".png"
		}
		to, e := safe(dest, rel)
		if e != nil {
			return r, e
		}
		if e = os.MkdirAll(filepath.Dir(to), 0700); e != nil {
			return r, e
		}
		if e = wsWrite(to, plan.data, 0600); e != nil {
			return r, e
		}
		r.Count++
		r.Before += int64(plan.Before)
		r.After += int64(plan.After)
	}
	return r, nil
}
func (s *Studio) workshopRoutes(mux *http.ServeMux) {
	var mu, worker sync.Mutex
	message := ""
	show := func(v string) { mu.Lock(); message = v; mu.Unlock() }
	mux.HandleFunc("/api/workshop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			if r.URL.Query().Get("history") == "1" {
				s.mu.Lock()
				root := s.config.Library
				s.mu.Unlock()
				v, e := wsList(s.dir, root)
				reply(w, v, e)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			reply(w, message, nil)
			return
		}
		var q workshopReq
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&q) != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		if !worker.TryLock() {
			reply(w, nil, errors.New("A check is already running"))
			return
		}
		defer worker.Unlock()
		if q.Action == "health" || q.Action == "impact" || q.Action == "backups" || q.Action == "map" || q.Action == "folders" || q.Action == "review" {
			if !s.updates.gate.TryRLock() {
				reply(w, nil, errors.New("A file change is in progress"))
				return
			}
			defer s.updates.gate.RUnlock()
		} else {
			if !s.updates.gate.TryLock() {
				reply(w, nil, errors.New("Another operation is in progress. Try again when it finishes"))
				return
			}
			defer s.updates.gate.Unlock()
		}
		show("Checking the library")
		defer show("")
		snap := s.snapshot()
		ctx := r.Context()
		if q.Action == "backups" {
			rows, e := backupList(snap)
			reply(w, rows, e)
			return
		}
		if q.Action == "history" {
			v, e := wsList(s.dir, snap.root)
			reply(w, v, e)
			return
		}
		if snap.root == "" && q.Action != "export" {
			reply(w, nil, errors.New("Connect SandboxSaveGames first"))
			return
		}
		s.mu.Lock()
		stale := s.scan.Running || s.scan.Cancelled || s.config.Library != s.scanLibrary || s.config.Media != s.scanMedia
		busy := s.installBusy || s.scan.Running || s.scan.Cancelled || s.config.Library != s.scanLibrary || s.config.Media != s.scanMedia || len(s.startupRecovery) > 0
		s.mu.Unlock()
		s.jobMu.Lock()
		for _, j := range s.jobs {
			if j.Status == "running" {
				busy = true
			}
		}
		s.jobMu.Unlock()
		if stale && q.Action != "resizeHistory" {
			reply(w, nil, errors.New("Finish refreshing the library first"))
			return
		}
		if busy && q.Action != "health" && q.Action != "resizeHistory" && q.Action != "map" && q.Action != "folders" && q.Action != "review" {
			reply(w, nil, errors.New("Finish outstanding work and refresh the library first"))
			return
		}
		var result any
		var e error
		switch q.Action {
		case "health":
			result, e = s.checkLibrary(ctx, snap, q.Generation, show)
		case "discardBackup":
			result, e = deleteBackup(ctx, snap, q, show)
		case "folders":
			result, e = wsDuplicates(ctx, snap.root, show)
		case "map":
			var links wsLinks
			links, e = wsLinkCache(ctx, snap, show, q.Refresh)
			if e == nil {
				s.rememberLinks(snap, links)
				result = links
			}
		case "impact":
			result, e = reviewTextureImpact(ctx, snap, q, show)
		case "export":
			result, e = wsProcess(ctx, snap, q, show, nil)
		case "resize":
			if q.Generation == "" || q.Generation != snap.at {
				e = errors.New("Selection expired. Review the filtered files again")
				break
			}
			if q.Token == "" {
				e = errors.New("Check the affected saves first")
				break
			}
			var impact textureImpact
			impact, e = reviewTextureImpact(ctx, snap, q, show)
			if e != nil {
				break
			}
			q.approved = impact.protected
			result, e = resizeRun(ctx, snap, q, show)
			s.startScan()
		case "resizeHistory":
			result, e = resizeHistory(snap)
		case "restoreTextures":
			if !q.Closed || gameRunning() {
				e = errors.New("Close Wild Life first")
				break
			}
			var log resizeRecord
			log, e = loadResize(snap, q.ID)
			if e == nil {
				e = log.restore(snap, show)
				s.startScan()
			}
		case "review":
			var plan wsPlan
			plan, e = wsMany(ctx, snap.root, q.pairs(), show, true)
			if e == nil {
				if blocker := checkRecoverableConsumers(s.dir, plan); blocker != nil {
					plan.Reasons = append(plan.Reasons, blocker.Error())
				}
			}
			result = plan
		case "apply", "undo":
			if !q.Closed || gameRunning() {
				reply(w, nil, errors.New("Close Wild Life and confirm first"))
				return
			}
			if q.Action == "apply" {
				var p wsPlan
				p, e = wsMany(ctx, snap.root, q.pairs(), show, true)
				if e == nil && (q.Token != p.Token || len(p.Reasons) > 0) {
					e = errors.New("Review changed. Check dependencies again")
				}
				if e == nil && ctx.Err() == nil {
					p.ID = uid()
					e = wsApply(s.dir, p, show)
					result = wsHold(p)
				} else if e == nil {
					e = ctx.Err()
				}
			} else {
				var p wsPlan
				p, e = wsReadPlan(s.dir, snap.root, q.ID)
				if e == nil {
					e = wsUndo(s.dir, p, show)
				}
			}
			s.startScan()
		default:
			e = errors.New("Unknown workshop action")
		}
		if e != nil {
			s.refreshStartupRecovery()
		}
		reply(w, result, e)
	})
}

// Unknown fields, escaped keys and array entries stay read-only. This narrow
// list covers only direct references. Do not infer a role from a filename.
func knownPathValue(data []byte, start int) bool {
	pre := bytes.TrimRight(data[:start], " \n\t\r")
	if len(pre) == 0 || pre[len(pre)-1] != ':' {
		return false
	}
	pre = bytes.TrimRight(pre[:len(pre)-1], " \n\t\r")
	if len(pre) < 2 || pre[len(pre)-1] != '"' {
		return false
	}
	pre = pre[:len(pre)-1]
	k := bytes.LastIndexByte(pre, '"')
	if k < 0 || k > 0 && pre[k-1] == '\\' {
		return false
	}
	switch strings.ToLower(string(pre[k+1:])) {
	case "meshpath", "texturepath", "modelpath", "mesh", "texture", "model", "albedopath", "normalmappath", "diffusepath":
		return true
	}
	return false
}

func checkRecoverableConsumers(dir string, p wsPlan) error {
	// A trashed save can later be restored under its old asset paths. A
	// historical install or merge can also restore a different dependency graph.
	s := Studio{dir: dir}
	for _, record := range s.history() {
		if record.Status != "complete" {
			continue
		}
		for _, st := range record.Steps {
			if st.SourceRoot != p.Root && st.DestRoot != p.Root {
				continue
			}
			if record.Action == "trash" || record.Action == "foldertrash" || record.Install != nil && record.Install.Updated > 0 {
				return errors.New("Recovery contains files from this library. Keep both asset folders until the recoverable saves have been checked")
			}
		}
	}
	return nil
}
