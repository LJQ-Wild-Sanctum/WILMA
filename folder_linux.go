//go:build linux && amd64

package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

func renameDirectoryNoReplace(source, dest string) error {
	from, e := syscall.BytePtrFromString(source)
	if e != nil {
		return e
	}
	to, e := syscall.BytePtrFromString(dest)
	if e != nil {
		return e
	}
	// Linux x86-64 renameat2 with RENAME_NOREPLACE. This matches the Windows
	// no-overwrite operation, even if another process creates the destination.
	_, _, errno := syscall.Syscall6(316, ^uintptr(99), uintptr(unsafe.Pointer(from)), ^uintptr(99), uintptr(unsafe.Pointer(to)), 1, 0)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	if errno != 0 {
		return errno
	}
	return nil
}
