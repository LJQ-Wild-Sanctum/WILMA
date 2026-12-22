package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func collectFixture(t *testing.T, s *Studio, archive, name string) StoredPackage {
	t.Helper()
	f, e := os.Open(archive)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	p, duplicate, e := s.collectPackageStream(context.Background(), f, name, installByteLimit)
	if e != nil || duplicate {
		t.Fatal(p, duplicate, e)
	}
	return p
}
func TestPackageShelfWorksDuringIndexingAndPersists(t *testing.T) {
	s := fixture(t)
	s.scan.Running = true
	original := packageFixture(t, "Queued Hero", "", "mesh")
	before, _ := fileHash(original)
	p := collectFixture(t, s, original, "Hero.wlsave")
	if p.Name != "Queued Hero" || p.Characters != 1 || p.Props != 1 || p.Error != "" {
		t.Fatal(p)
	}
	if _, e := s.startInstallPrepare(nil, "", p.ID); e == nil || !strings.Contains(e.Error(), "indexing") {
		t.Fatal("installation did not clearly block indexing", e)
	}
	if _, e := os.Stat(filepath.Join(s.config.Library, "Collections/Queued Hero.json")); !os.IsNotExist(e) {
		t.Fatal("collection installed content")
	}
	again, e := newStudio(s.dir)
	if e != nil {
		t.Fatal(e)
	}
	book := again.collectedPackages()
	if len(book.Items) != 1 || !book.Items[0].Available || book.Items[0].ID != p.ID {
		t.Fatal(book)
	}
	after, _ := fileHash(original)
	if before != after {
		t.Fatal("Explorer original changed")
	}
	s.scan.Running = false
	j, e := s.startInstallPrepare(nil, "", p.ID)
	if e != nil {
		t.Fatal(e)
	}
	done := waitInstallJob(t, s, j)
	if done.Status != "complete" {
		t.Fatal(done.Error)
	}
	session := done.Result["session"].(*InstallSession)
	if session.Packages[0].StoredID != p.ID {
		t.Fatal("archive identity lost")
	}
	if e = s.discardInstall(session.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(p.Path); e != nil {
		t.Fatal("cancelled review removed collected archive", e)
	}
}
func TestPackageShelfCopiesWithoutConnectionAndDeduplicates(t *testing.T) {
	s, e := newStudio(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	original := packageFixture(t, "Pending Hero", "", "mesh")
	p := collectFixture(t, s, original, "Same.wlsave")
	f, _ := os.Open(original)
	duplicate, reused, e := s.collectPackageStream(context.Background(), f, "Another name.zip", installByteLimit)
	f.Close()
	if e != nil || !reused || duplicate.ID != p.ID || len(s.collectedPackages().Items) != 1 {
		t.Fatal(duplicate, reused, e)
	}
	other := collectFixture(t, s, packageFixture(t, "Another Hero", "", "different"), "Same.wlsave")
	if other.Path == p.Path || !strings.HasSuffix(other.Path, "Same (2).wlsave") {
		t.Fatal("archive filename collision overwrote content", other)
	}
	if _, e = s.startInstallPrepare(nil, "", p.ID); e == nil {
		t.Fatal("installation without game library accepted")
	}
}
func TestPackageShelfReadsManifestBeforeAssetIntegrityCheck(t *testing.T) {
	s := fixture(t)
	archive := packageFixture(t, "Bad CRC", "", "mesh")
	b, _ := os.ReadFile(archive)
	// Corrupt only the asset's declared CRC in the ZIP central directory.
	for i := 0; i+46 < len(b); i++ {
		if bytes.Equal(b[i:i+4], []byte("PK\x01\x02")) {
			n := int(binary.LittleEndian.Uint16(b[i+28:]))
			if i+46+n <= len(b) && string(b[i+46:i+46+n]) == "Bad CRC/Models/mesh.obj" {
				binary.LittleEndian.PutUint32(b[i+16:], 0)
				break
			}
		}
	}
	os.WriteFile(archive, b, 0600)
	p := collectFixture(t, s, archive, "Bad CRC.wlsave")
	if p.Error != "" {
		t.Fatal("asset payloads should be read at install review", p.Error)
	}
	j, e := s.startInstallPrepare(nil, "", p.ID)
	if e != nil {
		t.Fatal(e)
	}
	done := waitInstallJob(t, s, j)
	session := done.Result["session"].(*InstallSession)
	if session.Packages[0].Error == "" {
		t.Fatal("corrupt payload passed installation")
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/Bad CRC.json")); !os.IsNotExist(e) {
		t.Fatal("corrupt package installed")
	}
	if _, e = os.Stat(p.Path); e != nil {
		t.Fatal("failed inspection removed stored download")
	}
}
func TestPackageStorageRelocationAndRemovalProtectOtherFiles(t *testing.T) {
	s := fixture(t)
	original := packageFixture(t, "Moving Hero", "", "mesh")
	p := collectFixture(t, s, original, "Hero.wlsave")
	target := t.TempDir()
	occupied := filepath.Join(target, "Hero.wlsave")
	os.WriteFile(occupied, []byte("other user's archive"), 0600)
	if e := s.setPackageFolder(s.config.Library); e == nil {
		t.Fatal("game library accepted as download storage")
	}
	if e := s.setPackageFolder(target); e != nil {
		t.Fatal(e)
	}
	j, e := s.startPackageMove([]string{p.ID})
	if e != nil {
		t.Fatal(e)
	}
	if done := waitInstallJob(t, s, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	moved := s.collectedPackages().Items[0]
	if !strings.HasSuffix(moved.Path, "Hero (2).wlsave") {
		t.Fatal(moved.Path)
	}
	if _, e = os.Stat(p.Path); !os.IsNotExist(e) {
		t.Fatal("old app copy not moved")
	}
	if b, _ := os.ReadFile(occupied); string(b) != "other user's archive" {
		t.Fatal("existing archive overwritten")
	}
	j, e = s.startPackageRemove([]string{p.ID}, false)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitInstallJob(t, s, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if _, e = os.Stat(moved.Path); e != nil {
		t.Fatal("remove from grid deleted archive")
	}
	if _, e = os.Stat(original); e != nil {
		t.Fatal("Explorer original removed")
	}
	another := collectFixture(t, s, original, "Hero.wlsave")
	j, e = s.startPackageRemove([]string{another.ID}, true)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitInstallJob(t, s, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if _, e = os.Stat(another.Path); !os.IsNotExist(e) {
		t.Fatal("confirmed archive deletion failed")
	}
	if _, e = os.Stat(original); e != nil {
		t.Fatal("original deleted")
	}
}
func TestPackageArchiveChangesBlockRelocationAndDeletion(t *testing.T) {
	s := fixture(t)
	p := collectFixture(t, s, packageFixture(t, "Changed Hero", "", "mesh"), "Changed.wlsave")
	os.WriteFile(p.Path, []byte("replacement owned by someone else"), 0600)
	j, e := s.startPackageRemove([]string{p.ID}, true)
	if e != nil {
		t.Fatal(e)
	}
	done := waitInstallJob(t, s, j)
	if done.Status != "failed" {
		t.Fatal(done)
	}
	if b, _ := os.ReadFile(p.Path); string(b) != "replacement owned by someone else" {
		t.Fatal("changed archive deleted")
	}
	target := t.TempDir()
	s.setPackageFolder(target)
	if _, e = s.startPackageMove([]string{p.ID}); e == nil {
		t.Fatal("changed file accepted")
	}
}
func TestShelfInstallationAndUndoRetainTheArchive(t *testing.T) {
	s := fixture(t)
	p := collectFixture(t, s, packageFixture(t, "Install Hero", "", "mesh"), "Hero.wlsave")
	j, e := s.startInstallPrepare(nil, "", p.ID)
	if e != nil {
		t.Fatal(e)
	}
	session := waitInstallJob(t, s, j).Result["session"].(*InstallSession)
	plan := testInstallPlan(t, s, session, "add")
	s.plans[plan.ID] = plan
	j, e = s.startInstallCommit(plan.ID)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitInstallJob(t, s, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if row := s.collectedPackages().Items[0]; row.InstallRecord != plan.ID || row.InstalledRoot != s.config.Library {
		t.Fatal(row)
	}
	if _, e = os.Stat(p.Path); e != nil {
		t.Fatal("installation deleted archive")
	}
	j, e = s.startInstallUndo(plan.ID)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitInstallJob(t, s, j); done.Status != "complete" {
		t.Fatal(done.Error)
	}
	if row := s.collectedPackages().Items[0]; row.InstallRecord != "" {
		t.Fatal("undo left installed badge", row)
	}
	if _, e = os.Stat(p.Path); e != nil {
		t.Fatal("undo deleted archive")
	}
}

type iconRoundTrip func(*http.Request) (*http.Response, error)

func (f iconRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDiscordIconFetchUsesOnlyInviteAPIAndCDN(t *testing.T) {
	pngData, _ := base64.StdEncoding.DecodeString(sampleThumbnail(t))
	requests := []string{}
	client := &http.Client{Transport: iconRoundTrip(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.URL.String())
		if r.Header.Get("Authorization") != "" {
			t.Fatal("credentials sent")
		}
		b := []byte(`{"guild":{"id":"123456789012345678","icon":"0123456789abcdef0123456789abcdef"}}`)
		if r.URL.Host == "cdn.discordapp.com" {
			b = pngData
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
	})}
	b, e := discordServerIcon(context.Background(), client, "https://discord.gg/ValidCode")
	if e != nil || !bytes.Equal(b, pngData) || len(requests) != 2 || requests[0] != "https://discord.com/api/v10/invites/ValidCode" || requests[1] != "https://cdn.discordapp.com/icons/123456789012345678/0123456789abcdef0123456789abcdef.png?size=128" {
		t.Fatal(requests, e)
	}
	requests = nil
	if _, e = discordServerIcon(context.Background(), client, "https://discord.com/channels/123456789012345678"); e == nil || len(requests) != 0 {
		t.Fatal("channel link made unsupported network request")
	}
	if _, e = discordServerIcon(context.Background(), client, "https://example.com/invite/evil"); e == nil || len(requests) != 0 {
		t.Fatal("arbitrary host contacted")
	}
	client.Transport = iconRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	if _, e = discordServerIcon(context.Background(), client, "https://discord.gg/ValidCode"); e == nil || !strings.Contains(e.Error(), "busy") {
		t.Fatal(e)
	}
}
func TestShortcutCustomIconsPersistAndAutomaticIconsFollowTheURL(t *testing.T) {
	s := fixture(t)
	b, _ := base64.StdEncoding.DecodeString(sampleThumbnail(t))
	icon, e := s.storeShortcutIcon(b)
	if e != nil {
		t.Fatal(e)
	}
	shortcut := DiscordShortcut{Name: "Server", URL: "https://discord.gg/first", Icon: icon, IconSource: "custom"}
	if e = s.setShortcuts(Shortcuts{Discord: []DiscordShortcut{shortcut}}); e != nil {
		t.Fatal(e)
	}
	again, e := newStudio(s.dir)
	if e != nil || again.config.Shortcuts.Discord[0].Icon != icon {
		t.Fatal(e)
	}
	if e = s.validateShortcutIcon("../icon.png"); e == nil {
		t.Fatal("icon traversal accepted")
	}
	s.config.Shortcuts.Discord[0].IconSource = "automatic"
	shortcut.URL = "https://discord.gg/second"
	shortcut.IconSource = "automatic"
	if e = s.setShortcuts(Shortcuts{Discord: []DiscordShortcut{shortcut}}); e != nil {
		t.Fatal(e)
	}
	if s.config.Shortcuts.Discord[0].Icon != "" {
		t.Fatal("old automatic server image kept for new server")
	}
	shortcut.IconSource = "custom"
	if e = s.setShortcuts(Shortcuts{Discord: []DiscordShortcut{shortcut}}); e != nil {
		t.Fatal(e)
	}
	if s.config.Shortcuts.Discord[0].Icon != icon {
		t.Fatal("chosen custom image lost")
	}
}
func TestIconBitmapAlphaAndMaskAreDecoded(t *testing.T) {
	// One red pixel: height includes XOR + AND rows. A legacy all-zero alpha
	// channel must become opaque unless the AND mask marks it transparent.
	b := make([]byte, 48)
	binary.LittleEndian.PutUint32(b, 40)
	binary.LittleEndian.PutUint32(b[4:], 1)
	binary.LittleEndian.PutUint32(b[8:], 2)
	binary.LittleEndian.PutUint16(b[12:], 1)
	binary.LittleEndian.PutUint16(b[14:], 32)
	b[42] = 255
	img, e := decodeIconDIB(b)
	if e != nil {
		t.Fatal(e)
	}
	if c := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA); c.R != 255 || c.A != 255 {
		t.Fatal(c)
	}
	b[44] = 128
	img, e = decodeIconDIB(b)
	if e != nil {
		t.Fatal(e)
	}
	if c := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA); c.A != 0 {
		t.Fatal(c)
	}
	b[43] = 200
	img, e = decodeIconDIB(b)
	if e != nil {
		t.Fatal(e)
	}
	if c := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA); c.A != 200 {
		t.Fatal("32-bit alpha should override AND mask", c)
	}
	for _, data := range [][]byte{nil, b[:39], b[:43], append([]byte{255, 255, 255, 255}, b[4:]...)} {
		if _, e = decodeIconDIB(data); e == nil {
			t.Fatal("invalid bitmap accepted")
		}
	}
	encoded, e := encodeIcon(img)
	if e != nil {
		t.Fatal(e)
	}
	cfg, _, e := image.DecodeConfig(bytes.NewReader(encoded))
	if e != nil || cfg.Width != 128 || cfg.Height != 128 {
		t.Fatal(cfg, e)
	}
}
func TestExtractIconFromWindowsRelease(t *testing.T) {
	exe := os.Getenv("WL_ICON_SAMPLE_EXE")
	if exe == "" {
		t.Skip("set WL_ICON_SAMPLE_EXE to check a built Windows PE")
	}
	b, e := extractExeIcon(exe)
	if e != nil {
		t.Fatal(e)
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || format != "png" || cfg.Width != 128 {
		t.Fatal(cfg, format, e)
	}
}

func TestPackageUploadIsAuthenticatedAndAvailableWhileIndexing(t *testing.T) {
	s := fixture(t)
	origin, server, e := s.serve()
	if e != nil {
		t.Fatal(e)
	}
	defer server.Close()
	// Use the running listener started by serve().
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	response, e := client.Get(origin)
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("packages", "Queued.wlsave")
	archive := packageFixture(t, "HTTP Queue", "", "mesh")
	b, _ := os.ReadFile(archive)
	part.Write(b)
	writer.Close()
	target := strings.Split(origin, "/?")[0] + "/api/packages/upload"
	request, _ := http.NewRequest("POST", target, bytes.NewReader(body.Bytes()))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	// The session cookie alone must not bypass the same-origin check.
	response, e = client.Do(request)
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("missing origin was accepted", response.StatusCode)
	}
	s.mu.Lock()
	s.scan.Running = true
	s.mu.Unlock()
	request, _ = http.NewRequest("POST", target, bytes.NewReader(body.Bytes()))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Origin", strings.Split(origin, "/?")[0])
	response, e = client.Do(request)
	if e != nil {
		t.Fatal(e)
	}
	result, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || len(s.collectedPackages().Items) != 1 {
		t.Fatal(response.StatusCode, string(result))
	}
	if _, e = os.Stat(filepath.Join(s.config.Library, "Collections/HTTP Queue.json")); !os.IsNotExist(e) {
		t.Fatal("collection changed game library")
	}
}
