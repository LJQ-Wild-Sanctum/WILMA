package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Run the old executable from a separate file. A single rename replaces the
// installed binary, so even a power cut leaves a complete app at the shortcut.
func launchReplacement(staged string, m updateManifest) error {
	dir := managedDir()
	exe := filepath.Join(dir, "WILMA.exe")
	digest, e := fileHash(exe)
	if e != nil {
		return e
	}
	input, e := os.Open(exe)
	if e != nil {
		return e
	}
	defer input.Close()
	helper, e := verifiedTemp(dir, input, digest)
	if e != nil {
		return e
	}
	worker := filepath.Join(dir, "WILMA-recovery.exe")
	if e = os.Rename(helper, worker); e != nil {
		os.Remove(helper)
		return e
	}
	manifest, _ := json.Marshal(m)
	cmd := exec.Command(worker, "--finish-update", strconv.Itoa(os.Getpid()), filepath.Base(staged), string(manifest))
	cmd.Dir = dir
	return cmd.Start()
}
func finishUpdate(args []string) error {
	dir := managedDir()
	exe, e := os.Executable()
	if e != nil || len(args) != 4 || !filepath.IsAbs(dir) || !strings.EqualFold(exe, filepath.Join(dir, "WILMA-recovery.exe")) || os.Getenv("WL_STUDIO_DATA") != "" {
		return errors.New("Open WILMA from its usual shortcut")
	}
	var m updateManifest
	if json.Unmarshal([]byte(args[3]), &m) != nil || !m.authentic(releaseKey) || !newerManagedVersion(m.Version, wilmaVersion) || !strings.HasPrefix(args[2], "wilma-stage-") || strings.ContainsAny(args[2], "/\\:") || !strings.HasSuffix(args[2], ".exe") {
		return errors.New("Invalid update receipt")
	}
	pid, e := strconv.Atoi(args[1])
	if e != nil || pid <= 0 {
		return errors.New("Invalid restart")
	}
	if parent, e := os.FindProcess(pid); e == nil {
		done := make(chan struct{})
		go func() { parent.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			return errors.New("WILMA is still open. Close it before trying again")
		}
	}
	base, e := os.UserConfigDir()
	if e != nil {
		return e
	}
	profile := filepath.Join(base, "WildLifeContentStudio")
	release, e := acquireInstance(profile)
	if e != nil {
		return e
	}
	target := filepath.Join(dir, "WILMA.exe")
	staged := filepath.Join(dir, args[2])
	old, e := fileHash(exe)
	current, ce := fileHash(target)
	if e != nil || ce != nil || old != current {
		release()
		return errors.New("WILMA changed during restart. Reopen it and check again")
	}
	if e = swapVerified(staged, target, m.Executable); e != nil {
		release()
		return fmt.Errorf("The current installed app is unchanged. Reopen it to retry: %w", e)
	}
	release()
	child := exec.Command(target)
	child.Dir = dir
	if e = child.Start(); e == nil {
		done := make(chan struct{})
		go func() { child.Wait(); close(done) }()
		tick := time.NewTicker(300 * time.Millisecond)
		defer tick.Stop()
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
	watch:
		for {
			select {
			case <-done:
				break watch
			case <-tick.C:
				if installedManagedVersion(dir) == m.Version {
					return nil
				}
			case <-timer.C:
				return nil // Never interrupt a slow launch.
			}
		}
		if installedManagedVersion(dir) == m.Version {
			return nil
		}
	}
	// No ready signal and the new process failed to open. Restore only our own replacement.
	release, e = acquireInstance(profile)
	if e != nil {
		return e
	}
	defer release()
	current, e = fileHash(target)
	if e != nil || current != m.Executable {
		return errors.New("The application changed. Reopen the installed version")
	}
	input, e := os.Open(exe)
	if e != nil {
		return e
	}
	defer input.Close()
	rollback, e := verifiedTemp(dir, input, old)
	if e != nil {
		return e
	}
	if e = swapVerified(rollback, target, old); e != nil {
		return e
	}
	if e = atomicJSON(filepath.Join(dir, "installed-release.json"), managedInstallReceipt{Version: wilmaVersion}); e != nil {
		return e
	}
	return errors.New("The new app could not start. The previous WILMA version was restored. Reopen your shortcut")
}
func swapVerified(staged, target, expected string) error {
	info, err := os.Lstat(staged)
	if err != nil || !info.Mode().IsRegular() || filepath.Dir(staged) != filepath.Dir(target) {
		return errors.New("Invalid staged update")
	}
	got, err := fileHash(staged)
	if err != nil || got != expected {
		return errors.New("The staged update changed")
	}
	return os.Rename(staged, target)
}
