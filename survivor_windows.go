//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
)

// Keep a read lock on the surviving file until the exact verified destination
// handle has been marked for deletion. Deny new writers, renames and unlinks.
func removeWithSurvivor(remove, keep, want string) error {
	open := func(path string, access uint32) (*os.File, error) {
		p, e := windows.UTF16PtrFromString(path)
		if e != nil {
			return nil, e
		}
		h, e := windows.CreateFile(p, windows.GENERIC_READ|access, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if e != nil {
			return nil, fmt.Errorf("Cannot lock %s for verification: %w", path, e)
		}
		return os.NewFile(uintptr(h), path), nil
	}
	survivor, e := open(keep, 0)
	if e != nil {
		return e
	}
	defer survivor.Close()
	target, e := open(remove, windows.DELETE)
	if e != nil {
		return e
	}
	defer target.Close()
	for _, f := range []*os.File{target, survivor} {
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("Cannot verify a link or special file · %s", f.Name())
		}
		h := sha256.New()
		if _, err = io.Copy(h, f); err != nil || hex.EncodeToString(h.Sum(nil)) != want {
			return fmt.Errorf("Content changed · %s. Both files retained", f.Name())
		}
	}
	flag := byte(1)
	return windows.SetFileInformationByHandle(windows.Handle(target.Fd()), windows.FileDispositionInfo, &flag, 1)
}
