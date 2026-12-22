//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func fatal(e error) { fmt.Println(e) }
func pickFolder() (string, error) {
	return "", errors.New("Folder picker is available in the Windows build. Paste a path here")
}
func reveal(p string) error     { return exec.Command("xdg-open", p).Start() }
func gameRunning() bool         { return false }
func runWindow(url, dir string) { fmt.Println(url); select {} }

func pickPackage() (string, error) {
	return "", errors.New("WL content file picker available on Windows")
}

func acquireInstance(dir string) (func(), error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(dir, "instance.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return func() { f.Close() }, nil
}

func pickCompanion() (string, error) { return "", errors.New("Choose the EXE in the Windows build") }
func openExternalURL(u string) error {
	return errors.New("Discord shortcuts open in the Windows build")
}
func launchCompanion(p string) error { return errors.New("Companion apps launch in the Windows build") }
