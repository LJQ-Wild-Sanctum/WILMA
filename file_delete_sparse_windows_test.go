//go:build windows

package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"unsafe"
)

func makeSparseDeletionFixture(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	var returned uint32
	return windows.DeviceIoControl(windows.Handle(f.Fd()), 0x000900c4, nil, 0, nil, 0, &returned, nil)
}
func checkSparseDeletionFixture(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var info struct {
		AllocationSize int64
		EndOfFile      int64
		Links          uint32
		DeletePending  byte
		Directory      byte
	}
	err = windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileStandardInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		return err
	}
	if info.AllocationSize > 8<<20 {
		return fmt.Errorf("sparse fixture allocated %d physical bytes", info.AllocationSize)
	}
	return nil
}
