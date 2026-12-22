//go:build !windows

package main

import "os/exec"

func quietMediaCommand(c *exec.Cmd) {}
