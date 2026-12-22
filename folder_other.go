//go:build !windows && (!linux || !amd64)

package main

import "errors"

func renameDirectoryNoReplace(source, dest string) error {
	return errors.New("Folder rename requires the Windows build")
}
