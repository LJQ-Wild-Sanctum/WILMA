//go:build windows

package main

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"os"
)

// Delete the validated handle, never a pathname which could be exchanged after
// validation. Deny concurrent writers/renames for this short final check.
func removeReviewedDeletion(ctx context.Context, st Step, identity os.FileInfo) error {
	path, err := windows.UTF16PtrFromString(st.Dest)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), st.Dest)
	defer f.Close()
	hash, current, err := deletionOpenSnapshot(ctx, st, st.Dest, f, nil)
	if err != nil {
		return err
	}
	if !os.SameFile(current, identity) || hash != st.Hash {
		return errors.New("A staged file changed or was replaced. Remaining files were retained")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	disposition := byte(1)
	return windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &disposition, 1)
}
