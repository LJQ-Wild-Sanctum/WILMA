package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBetaCDNAllowlistIsExactAndDownloadOnly(t *testing.T) {
	for _, host := range []string{"files-beta.wild-sanctum.com", "files-beta.wild-sanctum.com.attacker.test", "evil.files-beta.wild-sanctum.com", "other.b-cdn.net"} {
		_, err := allowedSanctumURL(sanctumOrigin, "https://"+host+"/object", true)
		if (host == "files-beta.wild-sanctum.com") != (err == nil) {
			t.Fatalf("host %s: %v", host, err)
		}
	}
	if _, err := allowedSanctumURL(sanctumOrigin, "https://files-beta.wild-sanctum.com/manifest", false); err == nil {
		t.Fatal("manifest accepted a CDN host")
	}
	if _, err := allowedSanctumURL(sanctumOrigin, "http://files-beta.wild-sanctum.com/object", true); err == nil {
		t.Fatal("insecure CDN accepted")
	}
}

func TestRefreshingBatchURLPreservesReleaseIntegrity(t *testing.T) {
	var origin string
	changed := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer scoped" {
			t.Error("missing scoped permission")
		}
		file := SanctumFile{ID: "part", Name: "scene.wlsave", Size: 12, SHA256: strings.Repeat("a", 64), URL: origin + "/fresh"}
		if changed {
			file.SHA256 = strings.Repeat("b", 64)
		}
		json.NewEncoder(out).Encode(SanctumManifest{Schema: 1, Release: "release", Kind: "game", Title: "Batch", Version: "hash-v1", Page: origin + "/content", Files: []SanctumFile{file}})
	}))
	defer server.Close()
	origin = server.URL
	file := SanctumFile{ID: "part", Name: "scene.wlsave", Size: 12, SHA256: strings.Repeat("a", 64), URL: origin + "/expired"}
	original := SanctumManifest{Schema: 1, Release: "release", Kind: "game", Title: "Batch", Version: "hash-v1", Page: origin + "/content", Files: []SanctumFile{file}}
	request := SanctumRequest{Action: "install", Release: "release", Ticket: "scoped"}
	fresh, err := refreshSanctumFile(context.Background(), server.Client(), origin, request, original, file)
	if err != nil || fresh.URL != origin+"/fresh" {
		t.Fatal("valid URL refresh failed", err)
	}
	changed = true
	if _, err = refreshSanctumFile(context.Background(), server.Client(), origin, request, original, file); err == nil {
		t.Fatal("changed payload accepted during a batch")
	}
}
