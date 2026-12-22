//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func launchManagedWILMA(profile string, args []string) (bool, error) {
	// Explicit developer/test profiles remain portable and never modify a user's installation.
	if os.Getenv("WL_STUDIO_DATA") != "" {
		return false, nil
	}
	executable, err := os.Executable()
	if err != nil {
		return false, err
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" || !filepath.IsAbs(local) {
		return false, errors.New("Windows did not provide a local application folder")
	}
	destination := filepath.Join(local, "Wild Sanctum", "WILMA")
	target := filepath.Join(destination, "WILMA.exe")
	if strings.EqualFold(filepath.Clean(executable), filepath.Clean(target)) {
		return false, nil
	}
	if sourceInfo, err := os.Stat(executable); err == nil {
		if targetInfo, err := os.Stat(target); err == nil && os.SameFile(sourceInfo, targetInfo) {
			return false, nil
		}
	}
	release, err := acquireInstance(profile)
	if err != nil {
		raw := ""
		if len(args) == 2 && args[0] == "--website" {
			raw = args[1]
		}
		if err = forwardSanctum(profile, raw); err != nil {
			return false, err
		}
		return true, nil
	}
	released := false
	defer func() {
		if !released {
			release()
		}
	}()
	previous := installedManagedVersion(destination)
	if !newerManagedVersion(previous, wilmaVersion) {
		// Retain offline tutorials when included. Never remove an existing tutorial.
		tutorials := filepath.Join(filepath.Dir(executable), "Tutorials")
		if info, statErr := os.Lstat(tutorials); statErr == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return false, errors.New("The Tutorials folder is not a regular folder")
			}
			if err = copyManagedTutorials(tutorials, filepath.Join(destination, "Tutorials")); err != nil {
				return false, err
			}
		} else if !os.IsNotExist(statErr) {
			return false, statErr
		}
		if err = installManagedFiles(executable, destination); err != nil {
			return false, fmt.Errorf("Could not finish installing WILMA. Finish any active work and close all WILMA windows, then open the extracted app again: %w", err)
		}
	}
	if err = repairManagedShortcuts(target, previous == ""); err != nil {
		// Shortcuts are optional. A policy-restricted shell must not block the app.
		log.Printf("WILMA shortcut repair needs attention: %v", err)
	}
	// Let the new process acquire the profile itself. No two writers are opened.
	release()
	released = true
	cmd := exec.Command(target, args...)
	cmd.Dir = destination
	if err = cmd.Start(); err != nil {
		return false, err
	}
	return true, nil
}

func copyManagedTutorials(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("Tutorial links are not copied")
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		if !entry.Type().IsRegular() {
			return errors.New("Only regular tutorial files are copied")
		}
		if info, err := os.Lstat(target); err == nil {
			if !info.Mode().IsRegular() {
				return errors.New("Unexpected tutorial destination; existing files were retained")
			}
			return nil // Keep existing local tutorials, including user additions.
		} else if !os.IsNotExist(err) {
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		defer input.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, input)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(target)
		}
		return err
	})
}

func repairManagedShortcuts(target string, firstInstall bool) error {
	// Only touch WILMA-named shortcuts owned by this app. A removed shortcut stays removed.
	escaped := strings.ReplaceAll(target, "'", "''")
	create := "$false"
	if firstInstall {
		create = "$true"
	}
	script := `$ErrorActionPreference='Stop'; $s=New-Object -ComObject WScript.Shell; $target='` + escaped + `'; foreach($where in @('Programs','Desktop')) { $path=Join-Path ([Environment]::GetFolderPath($where)) 'WILMA.lnk'; $exists=Test-Path -LiteralPath $path; if(-not $exists -and (-not ` + create + ` -or $where -ne 'Programs')) {continue}; $link=$s.CreateShortcut($path); if($exists -and [IO.Path]::GetFileName($link.TargetPath) -ine 'WILMA.exe') {continue}; $link.TargetPath=$target; $link.WorkingDirectory=[IO.Path]::GetDirectoryName($target); $link.Description='WILMA by Wild Sanctum'; $link.Save() }`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	quietMediaCommand(cmd)
	if err := cmd.Run(); err != nil {
		return errors.New("WILMA was installed, but Windows could not repair its shortcut. Open WILMA from your local Wild Sanctum/WILMA folder")
	}
	return nil
}
