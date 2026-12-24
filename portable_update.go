package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A public final release can supersede an RC with the same base version.
// The portable app never replaces either installation or runs a download.
func eligiblePublic(v string) bool {
	base, _, private := strings.Cut(wilmaVersion, "-")
	return releasePattern.MatchString(v) && (newerManagedVersion(v, base) || private && v == base)
}

func verifiedDownload(root string, m updateManifest, src io.Reader) (string, error) {
	if !eligiblePublic(m.Version) || m.Bytes <= 0 || m.Bytes > 192<<20 {
		return "", errors.New("No eligible update")
	}
	dir := filepath.Join(root, "Updates")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if st, e := os.Lstat(dir); e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("Choose a local update folder")
	}
	work, e := os.MkdirTemp(dir, m.Version+"-")
	if e != nil {
		return "", e
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(work)
		}
	}()
	part := filepath.Join(work, "download.part")
	out, e := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(out, hash), io.LimitReader(src, m.Bytes+1))
	closeErr := out.Close()
	if e != nil || closeErr != nil || n != m.Bytes || fmt.Sprintf("%x", hash.Sum(nil)) != m.SHA {
		return "", errors.New("The download was incomplete or changed. Please retry")
	}
	dest := filepath.Join(work, "WILMA-"+m.Version+".zip")
	if e = os.Rename(part, dest); e != nil {
		return "", e
	}
	ok = true
	return dest, nil
}

type publicAgent struct{ http.RoundTripper }

func (a publicAgent) RoundTrip(r *http.Request) (*http.Response, error) {
	request := r.Clone(r.Context())
	request.Header.Set("User-Agent", "WILMA")
	return a.RoundTripper.RoundTrip(request)
}
func (s *Studio) portableRelease(w http.ResponseWriter, r *http.Request) {
	if !s.updates.downloading.TryLock() {
		reply(w, nil, errors.New("An update check is already running"))
		return
	}
	defer s.updates.downloading.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	client := newSanctumClient(sanctumOrigin)
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = publicAgent{transport}
	defer func() { client.Transport = transport; client.CloseIdleConnections() }()
	m, err := latestRelease(ctx, client)
	if err != nil {
		reply(w, nil, err)
		return
	}
	requested := r.URL.Query().Get("version")
	if requested == "" {
		reply(w, map[string]any{"version": m.Version, "available": eligiblePublic(m.Version), "bytes": m.Bytes}, nil)
		return
	}
	if !eligiblePublic(m.Version) || m.Version != requested {
		reply(w, nil, errors.New("The public release changed. Check again"))
		return
	}
	body, err := getUpdate(ctx, client, m.Version+".zip")
	if err != nil {
		reply(w, nil, err)
		return
	}
	defer body.Close()
	path, err := verifiedDownload(s.dir, m, body)
	reply(w, map[string]string{"path": path}, err)
}
