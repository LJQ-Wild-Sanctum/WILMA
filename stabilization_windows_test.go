//go:build windows

package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"golang.org/x/sys/windows"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestPackagedWindowsRuntime(t *testing.T) {
	path := os.Getenv("WL_QA_WINDOWS_EXE")
	if path == "" {
		t.Skip("packaged Windows executable not supplied")
	}
	cmd := exec.Command(path)
	cmd.Env = append(os.Environ(), "WL_STUDIO_DATA="+filepath.Join(t.TempDir(), "runtime-profile"), "WL_STUDIO_HEADLESS=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	result := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		if scanner.Scan() {
			result <- scanner.Text()
		} else {
			result <- ""
		}
	}()
	var address string
	select {
	case address = <-result:
	case <-time.After(20 * time.Second):
		t.Fatal("packaged app did not start")
	}
	if !strings.HasPrefix(address, "http://127.0.0.1:") {
		t.Fatal("packaged app did not return a local address", address)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	response, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `<small data-wilma-version>`+wilmaVersion+`</small>`) {
		t.Fatal("packaged running sidebar has incorrect version")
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
		t.Fatal("packaged running version mismatch", err)
	}
}
func TestShortAndLongProfileNamesShareOneWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Long Profile Directory")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buffer := make([]uint16, 32768)
	n, err := windows.GetShortPathName(pointer, &buffer[0], uint32(len(buffer)))
	if err != nil {
		t.Fatal(err)
	}
	alias := windows.UTF16ToString(buffer[:n])
	first, err := canonicalWindowsProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := canonicalWindowsProfile(alias)
	if err != nil || !strings.EqualFold(first, second) {
		t.Fatal("profile alias produced another identity", first, second, err)
	}
	release, err := acquireInstance(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	duplicate, err := acquireInstance(alias)
	if err == nil {
		duplicate()
		t.Fatal("alias acquired a second profile writer")
	}
}

func TestLegacyShortPathMutexBlocksNewLongPathWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Legacy Long Profile Directory")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	value, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buffer := make([]uint16, 32768)
	n, err := windows.GetShortPathName(value, &buffer[0], uint32(len(buffer)))
	if err != nil || n == 0 || n >= uint32(len(buffer)) {
		t.Fatal("could not obtain legacy spelling", err)
	}
	alias := windows.UTF16ToString(buffer[:n])
	// This is the exact 1.2.x mutex algorithm, with no canonicalization.
	hash := sha256.Sum256([]byte(strings.ToLower(alias)))
	name, err := syscall.UTF16PtrFromString("Local\\WLContentStudio-" + hex.EncodeToString(hash[:]))
	if err != nil {
		t.Fatal(err)
	}
	handle, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 || err == syscall.ERROR_ALREADY_EXISTS {
		t.Fatal("legacy fixture mutex was not newly created", err)
	}
	defer kernel32.NewProc("CloseHandle").Call(handle)
	release, err := acquireInstance(path)
	if err == nil {
		release()
		t.Fatal("a legacy alias owner allowed another profile writer")
	}
}
