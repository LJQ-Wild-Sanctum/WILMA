//go:build !windows

package main

func readPCHardware() PCHardware {
	return PCHardware{GPUs: []PCGPU{}, Notes: []string{"Open the Windows version of WILMA to check this PC."}}
}
