package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
)

func requireNil(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func present(p string) bool { _, e := os.Stat(p); return e == nil }
func TestAuditCopyUndoChangedSource(t *testing.T) {
	s := inboxFixture(t)
	dir := t.TempDir()
	a := incomingPNG(t, dir, "Art.png", 35, 47)
	hash, e := fileHash(a)
	requireNil(t, e)
	p := previewImport(t, s, importRequestFor(t, s, a))
	done := commitImport(t, s, p)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	b := p.Rows[0].Destination
	bh, _ := fileHash(b)
	if hash != bh {
		t.Fatal("bad fixture")
	}
	incomingPNG(t, dir, "Art.png", 50, 50)
	h2, _ := fileHash(a)
	if h2 == hash {
		t.Fatal("fixture not changed")
	}
	j, e := s.startMediaImportUndo(done.Result["undo"].(string))
	requireNil(t, e)
	u := waitEditorJob(t, s, j)
	t.Log("different source, original import hash verified. Undo:", u.Status, "source exists", present(a), "destination exists", present(b), "error", u.Error)
	if !present(b) {
		t.Error("original image lost when source path reused")
	}
}
func TestAuditMoveInterruption(t *testing.T) {
	s := inboxFixture(t)
	dir := t.TempDir()
	a := incomingPNG(t, dir, "Art.png", 35, 47)
	h, _ := fileHash(a)
	info, _ := os.Stat(a)
	p := Plan{ID: uid(), Action: "mediaimport", Status: "applying", MediaImport: &MediaImportChange{Mode: "move", Root: s.config.Media}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}}
	stage := filepath.Join(s.config.Media, ".wlstudio-incoming-"+p.ID+"-0.part")
	p.Steps = []Step{{Source: a, SourceRoot: dir, Dest: filepath.Join(s.config.Media, "Art.png"), DestRoot: s.config.Media, Hash: h, Size: info.Size(), Modified: info.ModTime().UnixNano(), ImportStage: stage}}
	requireNil(t, s.journal(p))
	requireNil(t, os.Rename(a, stage))
	incomingPNG(t, dir, "Art.png", 50, 50)
	again, e := newStudio(s.dir, true)
	requireNil(t, e)
	h2, _ := fileHash(a)
	t.Log("original staged, replacement created, relaunch status", again.history()[0].Status, "stage exists", present(stage), "original at source", h == h2)
	if !present(stage) && h2 != h {
		t.Error("only surviving staged original removed on restart")
	}
}
func TestAuditFailedBackup(t *testing.T) {
	s := inboxFixture(t)
	a := filepath.Join(s.config.Library, "Collections", "Damaged.json")
	requireNil(t, os.MkdirAll(filepath.Dir(a), 0700))
	requireNil(t, os.WriteFile(a, []byte("{"), 0600))
	s.doScan(s.config)
	for i := 0; i < 3; i++ {
		_, e := s.export([]string{"collections:Collections/Damaged.json"}, true)
		if e == nil {
			t.Fatal("expected parse error")
		}
		t.Log("export", e)
	}
	rows, e := s.backups()
	requireNil(t, e)
	if len(rows) > 0 {
		t.Errorf("%d failed backups left on disk, first %d bytes %s", len(rows), rows[0].Size, rows[0].Error)
	}
}
func TestAuditTwoParsers(t *testing.T) {
	s := inboxFixture(t)
	ctx := context.Background()
	f := "CustomAssets/NewArt/Model.obj"
	asset := filepath.Join(s.config.Library, f)
	a := filepath.Join(s.config.Library, "MySaves/Showroom/Old.json")
	for _, file := range []string{asset, a} {
		requireNil(t, os.MkdirAll(filepath.Dir(file), 0700))
	}
	requireNil(t, os.WriteFile(asset, []byte("v 1 1 1"), 0600))
	var buf bytes.Buffer
	buf.Write([]byte{255, 254})
	binary.Write(&buf, binary.LittleEndian, utf16.Encode([]rune(fmt.Sprintf("{\"model\":%q}", f))))
	requireNil(t, os.WriteFile(a, buf.Bytes(), 0600))
	s.doScan(s.config)
	snap := s.snapshot()
	v, e := wsLinkCache(ctx, snap, func(string) {}, false)
	requireNil(t, e)
	u, e := runAudit(ctx, snap, func(int, int, string) error { return nil })
	requireNil(t, e)
	k := "scenes:MySaves/Showroom/Old.json"
	t.Logf("utf16 workshop=%v skipped=%v, legacy consumers=%v", v.BySave[k], v.Skipped, u["consumers"].(map[string][]string)[strings.ToLower(f)])
	if len(v.BySave[k]) != len(u["consumers"].(map[string][]string)[strings.ToLower(f)]) {
		t.Error("inconsistent results")
	}
}
func TestAuditCacheSameStamp(t *testing.T) {
	s := inboxFixture(t)
	ctx := context.Background()
	a := filepath.Join(s.config.Library, "MySaves/Showroom/Example.json")
	requireNil(t, os.MkdirAll(filepath.Dir(a), 0700))
	k := "scenes:MySaves/Showroom/Example.json"
	for _, v := range []string{"First", "Other"} {
		p := filepath.Join(s.config.Library, "CustomAssets/"+v+"/B.obj")
		requireNil(t, os.MkdirAll(filepath.Dir(p), 0700))
		requireNil(t, os.WriteFile(p, []byte("mesh"), 0600))
	}
	stamp := time.Now().Truncate(time.Second)
	var data wsLinks
	for i, v := range []string{"First", "Other", "Other"} {
		requireNil(t, os.WriteFile(a, []byte(fmt.Sprintf("{\"mesh\":\"%s/B.obj\"}", v)), 0600))
		requireNil(t, os.Chtimes(a, stamp, stamp))
		s.doScan(s.config)
		var e error
		data, e = wsLinkCache(ctx, s.snapshot(), func(string) {}, i == 2)
		requireNil(t, e)
		t.Log("on disk", v, "force", i == 2, "reported", data.BySave[k])
		if !strings.Contains(fmt.Sprint(data.BySave[k]), v) {
			t.Error("stale reference after scan")
		}
	}
}

type holdWriter struct {
	header           http.Header
	sending, release chan struct{}
	once             sync.Once
}

func (w *holdWriter) Header() http.Header { return w.header }
func (w *holdWriter) WriteHeader(i int)   {}
func (w *holdWriter) Write(b []byte) (int, error) {
	w.once.Do(func() { close(w.sending); <-w.release })
	return len(b), nil
}
func TestAuditSlowStatus(t *testing.T) {
	s := inboxFixture(t)
	url, srv, e := s.serve()
	requireNil(t, e)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar, Timeout: 3 * time.Second}
	resp, e := cl.Get(url)
	requireNil(t, e)
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	url = resp.Request.URL.Scheme + "://" + resp.Request.URL.Host
	req, _ := http.NewRequest("GET", url+"/api/status", nil)
	for _, c := range jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	w := &holdWriter{header: http.Header{}, sending: make(chan struct{}), release: make(chan struct{})}
	go srv.Handler.ServeHTTP(w, req)
	<-w.sending
	go func() { time.Sleep(600 * time.Millisecond); close(w.release) }()
	tic := time.Now()
	res, e := cl.Get(url + "/api/progress")
	requireNil(t, e)
	d := time.Since(tic)
	res.Body.Close()
	t.Log("progress delay with status writer held for 600 ms:", d)
	if d > time.Millisecond*500 {
		t.Error("progress blocked by response writer")
	}
}
func TestAuditProfileDamage(t *testing.T) {
	for _, name := range []string{"settings.json", "image-index-cache.json", "inbox.json", "ui-settings.json"} {
		dir := t.TempDir()
		requireNil(t, os.WriteFile(filepath.Join(dir, name), []byte("{"), 0600))
		_, e := newStudio(dir, true)
		t.Log(name, "startup error", e)
	}
}
func TestAuditJournalCost(t *testing.T) {
	if testing.Short() {
		t.Skip("Optional Test 4 journal benchmark")
	}
	for _, n := range []int{100, 500, 1000} {
		s := inboxFixture(t)
		p := Plan{ID: uid(), Action: "mediaimport", Status: "applying", MediaImport: &MediaImportChange{Mode: "copy", Root: s.config.Media}, MetaAfter: map[string]Meta{}, MetaBefore: map[string]Meta{}}
		var total int64
		encode := func() { b, e := json.MarshalIndent(p, "", "  "); requireNil(t, e); total += int64(len(b)) }
		start := time.Now()
		encode()
		for i := 0; i < n; i++ {
			st := Step{Source: fmt.Sprintf("/source/Art%04d.jpg", i), SourceRoot: "/source", Dest: fmt.Sprintf("/media/Imported/Art%04d.jpg", i), DestRoot: "/media", Size: 100000, Modified: 1765000000000000000, ImportStage: fmt.Sprintf("/media/Imported/.wlstudio-incoming-%s-%d.part", p.ID, i)}
			p.Steps = append(p.Steps, st)
			encode()
			st.ImportPrepared = true
			st.Hash = strings.Repeat("a", 64)
			p.Steps[i] = st
			id := fmt.Sprintf("media:Imported/Art%04d.jpg", i)
			p.Items = append(p.Items, id)
			p.MetaAfter["/media|"+id] = Meta{Creator: "Test Creator", Tags: "Example"}
			encode()
		}
		p.Status = "complete"
		encode()
		t.Log("simulated import rows", n, "journal JSON bytes", total, "encoding only", time.Since(start))
	}
}
