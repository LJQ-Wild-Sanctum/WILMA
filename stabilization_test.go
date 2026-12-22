package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSavedPackageRechecksActualBytesAndRetainsEditedCopy(t *testing.T) {
	s := fixture(t)
	original := packageFixture(t, "Saved Hero", "", "mesh")
	stored := collectFixture(t, s, original, "Hero.wlsave")
	edited, err := os.ReadFile(stored.Path)
	if err != nil {
		t.Fatal(err)
	}
	edited[len(edited)/2] ^= 1
	if err = os.WriteFile(stored.Path, edited, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.storedPackageSources([]string{stored.ID}); err == nil {
		t.Fatal("same-size changed package was accepted for installation")
	}
	input, err := os.Open(original)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	fresh, reused, err := s.collectPackageStream(context.Background(), input, "Hero.wlsave", installByteLimit)
	if err != nil || reused || fresh.ID == stored.ID || fresh.Path == stored.Path {
		t.Fatal("changed package reused", fresh, reused, err)
	}
	retained, err := os.ReadFile(stored.Path)
	if err != nil || string(retained) != string(edited) {
		t.Fatal("edited saved copy was overwritten", err)
	}
	if _, err = s.storedPackageSources([]string{fresh.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestIdenticalPackageReleasesKeepIndependentCreditsAndFiles(t *testing.T) {
	s := fixture(t)
	original := packageFixture(t, "Shared", "", "mesh")
	collect := func(release, creator string) StoredPackage {
		t.Helper()
		input, err := os.Open(original)
		if err != nil {
			t.Fatal(err)
		}
		defer input.Close()
		stored, _, err := s.collectPackageStream(context.Background(), input, "Same.wlsave", installByteLimit,
			SanctumManifest{Release: release, Creator: creator, Page: "https://beta.wild-sanctum.com/content/" + release + "/"})
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	first := collect("release-a", "Creator A")
	second := collect("release-b", "Creator B")
	if first.Hash != second.Hash || first.ID == second.ID || first.Path == second.Path {
		t.Fatal("release identities were merged")
	}
	if first.Labels.Creator != "Creator A" || second.Labels.Creator != "Creator B" {
		t.Fatal("creator credit changed")
	}
	repeated := collect("release-a", "Creator A")
	if repeated.ID != first.ID {
		t.Fatal("same-release verified repeat did not reuse its own copy")
	}
	if err := os.Remove(second.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storedPackageSources([]string{first.ID}); err != nil {
		t.Fatal("other release removal changed first release", err)
	}
}

func TestForwardDoesNotSendTicketToLegacyOrUnverifiedReceiver(t *testing.T) {
	for _, capabilities := range []string{`{"version":"1.2.2"}`, `{"version":"1.3.1","collections":true}`, `invalid`} {
		t.Run(capabilities, func(t *testing.T) {
			var activations atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer local-test-secret" {
					t.Error("probe missing authentication")
				}
				if req.URL.Path == "/activate" {
					activations.Add(1)
					t.Error("request ticket sent to legacy receiver")
				}
				out.Write([]byte(capabilities))
			}))
			defer server.Close()
			dir := t.TempDir()
			if err := atomicJSON(filepath.Join(dir, "sanctum-endpoint.json"), sanctumEndpoint{URL: server.URL + "/activate", Secret: "local-test-secret"}); err != nil {
				t.Fatal(err)
			}
			if err := forwardSanctum(dir, "wilma://install/collection-test?ticket=private-test-ticket"); err == nil {
				t.Fatal("legacy receiver accepted")
			}
			if activations.Load() != 0 {
				t.Fatal("ticket forwarded before capability validation")
			}
		})
	}
}

func TestChangedPendingSelectionIsNotSilentlyIgnored(t *testing.T) {
	s := fixture(t)
	w, _ := sanctumSite(t, s, "media", "picture.png", []byte("image"))
	first := SanctumRequest{Action: "save", Release: "same-release", Ticket: "selection-a"}
	if err := w.offer(first); err != nil {
		t.Fatal(err)
	}
	if err := w.offer(first); err != nil {
		t.Fatal("repeat click should not duplicate", err)
	}
	first.Ticket = "selection-b"
	if err := w.offer(first); err == nil {
		t.Fatal("different pending selection was silently ignored")
	}
}

func TestManagedInstallStagesRuntimePreservesOldAndBlocksIncompleteCopy(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	exe := filepath.Join(source, "WILMA.exe")
	put(t, source, "WILMA.exe", []byte("new exe"))
	put(t, target, "WILMA.exe", []byte("old exe"))
	if err := installManagedFiles(exe, target); err == nil {
		t.Fatal("missing DLL replaced installed executable")
	}
	old, err := os.ReadFile(filepath.Join(target, "WILMA.exe"))
	if err != nil || string(old) != "old exe" {
		t.Fatal("old app damaged", err)
	}
	put(t, source, "WebView2Loader.dll", []byte("new loader"))
	put(t, target, "WebView2Loader.dll", []byte("old loader"))
	put(t, target, "unrelated-user-file.txt", []byte("keep"))
	if err := installManagedFiles(exe, target); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"WILMA.exe": "new exe", "WILMA.exe.previous": "old exe", "WebView2Loader.dll": "new loader", "WebView2Loader.dll.previous": "old loader", "unrelated-user-file.txt": "keep"} {
		data, err := os.ReadFile(filepath.Join(target, name))
		if err != nil || string(data) != value {
			t.Fatal("managed installation lost file", name, err)
		}
	}
	if installedManagedVersion(target) != wilmaVersion {
		t.Fatal("incorrect installed version receipt")
	}
}

func TestServedSidebarAndStatusUseSameRuntimeVersion(t *testing.T) {
	s := fixture(t)
	address, server, err := s.serve()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	response, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `<small data-wilma-version>`+wilmaVersion+`</small>`) || strings.Contains(string(body), "{{WILMA_VERSION}}") {
		t.Fatal("served sidebar version disagrees")
	}
	response, err = client.Get(strings.Split(address, "/?")[0] + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var status struct {
		Version string `json:"version"`
	}
	if err = json.NewDecoder(response.Body).Decode(&status); err != nil || status.Version != wilmaVersion {
		t.Fatal("runtime status version disagrees", err)
	}
}
