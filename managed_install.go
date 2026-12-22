package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type managedInstallReceipt struct {
	Version string `json:"version"`
}

func newerManagedVersion(a, b string) bool {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	if len(left) != 3 || len(right) != 3 {
		return false
	}
	for n := 0; n < 3; n++ {
		x, e := strconv.Atoi(left[n])
		y, f := strconv.Atoi(right[n])
		if e != nil || f != nil {
			return false
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// Stage both runtime files before replacing either. Keep the prior app for
// recovery; game folders and the existing profile are never part of this copy.
func installManagedFiles(executable, destination string) error {
	if err := os.MkdirAll(destination, 0700); err != nil {
		return err
	}
	type replacement struct {
		target, temp, backup string
		hadOld, applied      bool
	}
	files := []replacement{}
	defer func() {
		for _, file := range files {
			os.Remove(file.temp)
		}
	}()
	for _, name := range []string{"WILMA.exe", "WebView2Loader.dll"} {
		source := filepath.Join(filepath.Dir(executable), name)
		if name == "WILMA.exe" {
			source = executable
		}
		info, err := os.Lstat(source)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("Keep WILMA.exe and WebView2Loader.dll together in the extracted folder")
		}
		target := filepath.Join(destination, name)
		backup := target + ".previous"
		for _, path := range []string{target, backup} {
			info, err := os.Lstat(path)
			if err == nil && !info.Mode().IsRegular() {
				return errors.New("The installed WILMA path contains an unexpected link or directory; existing files were retained")
			}
			if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		input, err := os.Open(source)
		if err != nil {
			return err
		}
		temp, err := os.CreateTemp(destination, ".wilma-update-*")
		if err != nil {
			input.Close()
			return err
		}
		file := replacement{target: target, temp: temp.Name(), backup: backup}
		files = append(files, file)
		_, err = io.Copy(temp, input)
		input.Close()
		if err == nil {
			err = temp.Sync()
		}
		if closeErr := temp.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		copied, err := fileHash(file.temp)
		original, originalErr := fileHash(source)
		if err != nil || originalErr != nil || copied != original {
			return errors.New("The WILMA update copy could not be verified; existing files were retained")
		}
	}
	rollback := func(reason error) error {
		for n := len(files) - 1; n >= 0; n-- {
			f := files[n]
			if f.applied {
				if err := os.Remove(f.target); err != nil && !os.IsNotExist(err) {
					return fmt.Errorf("%v; retain %s for recovery: %w", reason, f.backup, err)
				}
			}
			if f.hadOld {
				if err := os.Rename(f.backup, f.target); err != nil {
					return fmt.Errorf("%v; previous app retained at %s: %w", reason, f.backup, err)
				}
			}
		}
		return reason
	}
	for n := range files {
		f := &files[n]
		if _, err := os.Lstat(f.target); err == nil {
			if err = os.Remove(f.backup); err != nil && !os.IsNotExist(err) {
				return rollback(err)
			}
			if err = os.Rename(f.target, f.backup); err != nil {
				return rollback(err)
			}
			f.hadOld = true
		} else if !os.IsNotExist(err) {
			return rollback(err)
		}
		if err := os.Rename(f.temp, f.target); err != nil {
			return rollback(err)
		}
		f.applied = true
	}
	if err := atomicJSON(filepath.Join(destination, "installed-release.json"), managedInstallReceipt{Version: wilmaVersion}); err != nil {
		return rollback(err)
	}
	return nil
}

func installedManagedVersion(destination string) string {
	var receipt managedInstallReceipt
	data, err := os.ReadFile(filepath.Join(destination, "installed-release.json"))
	if err != nil || json.Unmarshal(data, &receipt) != nil {
		return ""
	}
	return receipt.Version
}
