package main

import (
	"archive/zip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A fixed endpoint is independent of creator uploads, handoff tickets and deep links.
// The offline signing key stays with the publisher. CNG uses P1363 r||s.
const releaseKey = "RUNTMSAAAAALZXByJ5B4VBWiYwI4BXRGp7Hospz1QUIwdru4ZsVe14ilq+waA2+PUmrMgI2HNUyqACTLzS4WYWsA3CKMOye0"
const updateOrigin = sanctumOrigin + "/wilma/updates/v1/"

var releasePattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

type updateManifest struct {
	Version    string `json:"version"`
	Bytes      int64  `json:"bytes"`
	SHA        string `json:"sha256"`
	Executable string `json:"exe_sha256"`
	Signature  string `json:"signature"`
}

func (m updateManifest) digest() [32]byte {
	return sha256.Sum256([]byte(fmt.Sprintf("WILMA/windows-amd64/v1|%s|%d|%s|%s", m.Version, m.Bytes, m.SHA, m.Executable)))
}
func (m updateManifest) authentic(key string) bool {
	raw, e := base64.StdEncoding.DecodeString(key)
	if e != nil || len(raw) != 72 || string(raw[:8]) != "ECS1 \x00\x00\x00" || !releasePattern.MatchString(m.Version) || m.Bytes <= 0 || m.Bytes > 192<<20 || !shaPattern.MatchString(m.SHA) || !shaPattern.MatchString(m.Executable) {
		return false
	}
	pub := ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(raw[8:40]), Y: new(big.Int).SetBytes(raw[40:])}
	sig, e := base64.StdEncoding.DecodeString(m.Signature)
	if e != nil || len(sig) != 64 || !pub.Curve.IsOnCurve(pub.X, pub.Y) {
		return false
	}
	hash := m.digest()
	return ecdsa.Verify(&pub, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}
func getUpdate(ctx context.Context, client *http.Client, suffix string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", updateOrigin+suffix, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WILMA/"+wilmaVersion)
	req.Header.Set("Cache-Control", "no-cache")
	if suffix == "latest.json" {
		req.Header.Set("Accept", "application/json")
	} else {
		req.Header.Set("Accept-Encoding", "identity")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Could not reach Wild Sanctum. Check your connection.")
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		switch resp.StatusCode {
		case 401, 403:
			return nil, errors.New("Wild Sanctum denied access to the update. Try again later.")
		case 404, 410:
			return nil, errors.New("The release is no longer listed. Check again later.")
		case 429:
			return nil, errors.New("Too many checks. Try again in a few minutes.")
		case 503:
			return nil, errors.New("Updates are temporarily unavailable. Try again shortly.")
		default:
			return nil, fmt.Errorf("Wild Sanctum returned %d. Try again later.", resp.StatusCode)
		}
	}
	return resp.Body, nil
}
func latestRelease(ctx context.Context, client *http.Client) (updateManifest, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var m updateManifest
	body, err := getUpdate(ctx, client, "latest.json")
	if err != nil {
		return m, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, 8193))
	if err != nil || len(raw) > 8192 || json.Unmarshal(raw, &m) != nil || !m.authentic(releaseKey) {
		return m, errors.New("WILMA could not verify the release. Nothing was installed.")
	}
	return m, nil
}

// Only the application binary can change. Loader changes require a manual release.
func stageBinary(in io.Reader, dir string, m updateManifest) (string, error) {
	file, e := os.CreateTemp(dir, "package-*.zip")
	if e != nil {
		return "", e
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	size, e := io.Copy(io.MultiWriter(file, hash), io.LimitReader(in, m.Bytes+1))
	closeErr := file.Close()
	if e != nil || closeErr != nil || size != m.Bytes || fmt.Sprintf("%x", hash.Sum(nil)) != m.SHA {
		return "", errors.New("Incomplete or changed download. Retry the update")
	}
	pkg, e := zip.OpenReader(file.Name())
	if e != nil {
		return "", e
	}
	defer pkg.Close()
	var exe, loader *zip.File
	for _, f := range pkg.File {
		if f.Name != "WILMA.exe" && f.Name != "WebView2Loader.dll" {
			continue
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 > 128<<20 {
			return "", errors.New("Invalid update member")
		}
		if f.Name == "WILMA.exe" && exe == nil {
			exe = f
		} else if f.Name == "WebView2Loader.dll" && loader == nil {
			loader = f
		} else {
			return "", errors.New("Duplicate update member")
		}
	}
	if exe == nil || loader == nil {
		return "", errors.New("Incomplete WILMA package")
	}
	l, e := loader.Open()
	if e != nil {
		return "", e
	}
	defer l.Close()
	hash.Reset()
	if _, e = io.Copy(hash, io.LimitReader(l, 8<<20)); e != nil {
		return "", e
	}
	old, e := fileHash(filepath.Join(dir, "WebView2Loader.dll"))
	if e != nil || loader.UncompressedSize64 >= 8<<20 || old != fmt.Sprintf("%x", hash.Sum(nil)) {
		return "", errors.New("This release needs a new Windows loader. Install the complete ZIP manually")
	}
	src, e := exe.Open()
	if e != nil {
		return "", e
	}
	defer src.Close()
	return verifiedTemp(dir, src, m.Executable)
}
func verifiedTemp(dir string, in io.Reader, digest string) (string, error) {
	f, e := os.CreateTemp(dir, "wilma-stage-*.exe")
	if e != nil {
		return "", e
	}
	_, e = io.Copy(f, io.LimitReader(in, 128<<20+1))
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	got, readErr := fileHash(f.Name())
	if e != nil || ce != nil || readErr != nil || got != digest {
		os.Remove(f.Name())
		return "", errors.New("Could not verify staged application")
	}
	return f.Name(), nil
}
func managedDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "Wild Sanctum", "WILMA") }
func installedApp() bool {
	exe, e := os.Executable()
	return e == nil && runtime.GOOS == "windows" && runtime.GOARCH == "amd64" && os.Getenv("WL_STUDIO_DATA") == "" && filepath.IsAbs(managedDir()) && strings.EqualFold(exe, filepath.Join(managedDir(), "WILMA.exe"))
}

type updateGuard struct {
	gate        sync.RWMutex
	pending     atomic.Bool
	downloading sync.Mutex
	received    atomic.Int64
	total       atomic.Int64
}

type updateCounter struct{ n *atomic.Int64 }

func (c updateCounter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return len(p), nil
}

func (s *Studio) updateIdle() bool {
	s.mu.Lock()
	busy := s.installBusy || s.scan.Running || len(s.startupRecovery) > 0
	s.mu.Unlock()
	if busy {
		return false
	}
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	for _, j := range s.jobs {
		if j.Status == "running" {
			return false
		}
	}
	return true
}
func (s *Studio) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		if !installedApp() {
			reply(w, map[string]bool{"portable": true}, nil)
			return
		}
		client := newSanctumClient(sanctumOrigin)
		defer client.CloseIdleConnections()
		m, e := latestRelease(r.Context(), client)
		reply(w, map[string]any{"version": m.Version, "available": newerManagedVersion(m.Version, wilmaVersion)}, e)
	})
	mux.HandleFunc("GET /api/update/progress", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]int64{"total": s.updates.total.Load(), "received": s.updates.received.Load()}, nil)
	})
	mux.HandleFunc("POST /api/update", func(w http.ResponseWriter, r *http.Request) {
		if !installedApp() || !s.updates.downloading.TryLock() {
			reply(w, nil, errors.New("Open the installed Windows app and finish any current update"))
			return
		}
		defer s.updates.downloading.Unlock()
		if !s.updateIdle() {
			reply(w, nil, errors.New("Finish active work or recovery before restarting"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
		defer cancel()
		client := newSanctumClient(sanctumOrigin)
		defer client.CloseIdleConnections()
		m, e := latestRelease(ctx, client)
		if e != nil {
			reply(w, nil, e)
			return
		}
		if !newerManagedVersion(m.Version, wilmaVersion) || r.URL.Query().Get("version") != m.Version {
			reply(w, nil, errors.New("Release changed or unavailable. Check again"))
			return
		}
		body, e := getUpdate(ctx, client, m.Version+".zip")
		if e != nil {
			reply(w, nil, e)
			return
		}
		defer body.Close()
		s.updates.received.Store(0)
		s.updates.total.Store(m.Bytes)
		defer s.updates.total.Store(0)
		staged, e := stageBinary(io.TeeReader(body, updateCounter{&s.updates.received}), managedDir(), m)
		if e != nil {
			reply(w, nil, e)
			return
		}
		defer func() {
			if !s.updates.pending.Load() {
				os.Remove(staged)
			}
		}()
		s.updates.gate.Lock()
		defer s.updates.gate.Unlock()
		if s.sanctum != nil {
			a := s.sanctum
			a.mu.Lock()
			busy := len(a.queue) > 0 || a.current != nil && !sanctumFinalPhase(a.current.Phase) || a.batch != nil && (a.batch.State == "running" || a.batch.State == "review" || a.batch.State == "loading")
			a.mu.Unlock()
			if busy {
				reply(w, nil, errors.New("Finish your website downloads first"))
				return
			}
		}
		if !s.updateIdle() || ctx.Err() != nil {
			reply(w, nil, errors.New("Finish active work or recovery before restarting"))
			return
		}
		if e = launchReplacement(staged, m); e != nil {
			reply(w, nil, e)
			return
		}
		s.updates.pending.Store(true)
		reply(w, map[string]bool{"restart": true}, nil)
	})
}
