package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReleaseSignatureAndSubstitution(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	blob := append([]byte("ECS1 \x00\x00\x00"), key.X.FillBytes(make([]byte, 32))...)
	public := base64.StdEncoding.EncodeToString(append(blob, key.Y.FillBytes(make([]byte, 32))...))
	m := updateManifest{"1.5.0", 1234, strings.Repeat("a", 64), strings.Repeat("b", 64), ""}
	d := m.digest()
	r, s, _ := ecdsa.Sign(rand.Reader, key, d[:])
	m.Signature = base64.StdEncoding.EncodeToString(append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...))
	if !m.authentic(public) || m.authentic(releaseKey) {
		t.Fatal("signer mismatch")
	}
	for _, edit := range []func(*updateManifest){func(x *updateManifest) { x.Version = "1.5.1" }, func(x *updateManifest) { x.Bytes++ }, func(x *updateManifest) { x.SHA = m.Executable }, func(x *updateManifest) { x.Executable = m.SHA }} {
		bad := m
		edit(&bad)
		if bad.authentic(public) {
			t.Fatal("accepted altered manifest")
		}
	}
}
func TestUpdateInterruptionAndRecovery(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "WILMA.exe")
	put(t, dir, "WILMA.exe", []byte("old"))
	put(t, dir, "WebView2Loader.dll", []byte("loader"))
	put(t, dir, "settings.json", []byte("unchanged"))
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, data := range map[string]string{"WILMA.exe": "new", "WebView2Loader.dll": "loader", "settings.json": "untrusted"} {
		w, _ := z.Create(n)
		w.Write([]byte(data))
	}
	z.Close()
	sha := func(v []byte) string { return fmt.Sprintf("%x", sha256.Sum256(v)) }
	m := updateManifest{"1.5.0", int64(b.Len()), sha(b.Bytes()), sha([]byte("new")), ""}
	if _, err := stageBinary(bytes.NewReader(b.Bytes()[:b.Len()-2]), dir, m); err == nil {
		t.Fatal("accepted partial ZIP")
	}
	file, e := stageBinary(bytes.NewReader(b.Bytes()), dir, m)
	if e != nil {
		t.Fatal(e)
	}
	os.WriteFile(file, []byte("tampered"), 0600)
	if swapVerified(file, target, m.Executable) == nil {
		t.Fatal("substituted staged file")
	}
	if data, _ := os.ReadFile(target); string(data) != "old" {
		t.Fatal("overwrote installed app")
	}
	file, e = stageBinary(bytes.NewReader(b.Bytes()), dir, m)
	if e != nil {
		t.Fatal(e)
	}
	if e = swapVerified(file, target, m.Executable); e != nil {
		t.Fatal(e)
	}
	if data, _ := os.ReadFile(target); string(data) != "new" {
		t.Fatal("update failed")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "settings.json")); string(data) != "unchanged" {
		t.Fatal("touched user data")
	}
	rollback, e := verifiedTemp(dir, strings.NewReader("old"), sha([]byte("old")))
	if e != nil || swapVerified(rollback, target, sha([]byte("old"))) != nil {
		t.Fatal("rollback failed")
	}
}

type updateTransport func(*http.Request) (*http.Response, error)

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpdateServiceResponses(t *testing.T) {
	const signed = `{"version": "1.4.0", "bytes": 62214075, "sha256": "6b10ed64d3549dea8e87f973328db0b5afa597e675a524aab2a5c61702a9540c", "exe_sha256": "77a3eb154aa92a7b012c57323ea5f44f8cff41c893302ceb4c8132904558df27", "signature": "xhdRDm7BtxDJE3p1C9CkzgaWEdbQQy+ZRoNuz+X9uRDhYYufBqkxVnenW2HtRwmTMqw+XyBBIMsxUh+xTemUtg=="}`
	status, payload := 200, signed
	c := &http.Client{Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != updateOrigin+"latest.json" || r.Header.Get("User-Agent") != "WILMA/"+wilmaVersion || r.Header.Get("Accept") != "application/json" || r.Header.Get("Cache-Control") != "no-cache" {
			t.Fatal("wrong update request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})}
	m, err := latestRelease(context.Background(), c)
	if err != nil || m.Version != "1.4.0" || newerManagedVersion(m.Version, wilmaVersion) {
		t.Fatalf("signed prior release: %v", err)
	}
	payload = strings.Replace(signed, "1.4.0", "9.9.9", 1)
	if _, err = latestRelease(context.Background(), c); err == nil {
		t.Fatal("unverified release")
	}
	payload = "internal information"
	for code, part := range map[int]string{503: "temporarily", 403: "denied", 429: "minutes", 404: "no longer", 502: "502"} {
		status = code
		if _, err = latestRelease(context.Background(), c); err == nil || !strings.Contains(err.Error(), part) || strings.Contains(err.Error(), payload) {
			t.Errorf("%d: %v", code, err)
		}
	}
	var n atomic.Int64
	b, e := io.ReadAll(io.TeeReader(strings.NewReader(signed), updateCounter{&n}))
	if e != nil || string(b) != signed || n.Load() != int64(len(signed)) {
		t.Fatal("progress changed stream")
	}
}
