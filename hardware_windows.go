//go:build windows

package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"runtime"
	"syscall"
	"unsafe"
)

type memoryStatusEx struct {
	Length        uint32
	Load          uint32
	TotalPhys     uint64
	AvailPhys     uint64
	TotalPage     uint64
	AvailPage     uint64
	TotalVirtual  uint64
	AvailVirtual  uint64
	AvailExtended uint64
}
type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorID              uint32
	DeviceID              uint32
	SubSysID              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	LUID                  uint64
	Flags                 uint32
}

func pcRegistryString(path, name string) string {
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return ""
	}
	n, e := windows.UTF16PtrFromString(name)
	if e != nil {
		return ""
	}
	var key windows.Handle
	if windows.RegOpenKeyEx(windows.HKEY_LOCAL_MACHINE, p, 0, windows.KEY_READ, &key) != nil {
		return ""
	}
	defer windows.RegCloseKey(key)
	var kind uint32
	buf := make([]uint16, 2048)
	size := uint32(len(buf) * 2)
	if windows.RegQueryValueEx(key, n, nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &size) != nil || kind != windows.REG_SZ {
		return ""
	}
	return windows.UTF16ToString(buf)
}
func pcPhysicalCores(k *windows.LazyDLL) int {
	p := k.NewProc("GetLogicalProcessorInformationEx")
	if p.Find() != nil {
		return 0
	}
	var size uint32
	p.Call(0, 0, uintptr(unsafe.Pointer(&size)))
	if size < 8 || size > 4<<20 {
		return 0
	}
	buf := make([]byte, size)
	ok, _, _ := p.Call(0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return 0
	}
	count := 0
	for off := uint32(0); off+8 <= size; {
		relation := *(*uint32)(unsafe.Pointer(&buf[off]))
		n := *(*uint32)(unsafe.Pointer(&buf[off+4]))
		if n < 8 || n > size-off {
			return 0
		}
		if relation == 0 {
			count++
		}
		off += n
	}
	return count
}
func pcGPUs() ([]PCGPU, error) {
	out := []PCGPU{}
	dll := windows.NewLazySystemDLL("dxgi.dll")
	create := dll.NewProc("CreateDXGIFactory1")
	if e := create.Find(); e != nil {
		return out, e
	}
	iid := windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory unsafe.Pointer
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 || factory == nil {
		return out, fmt.Errorf("DXGI factory: %x", hr)
	}
	fv := *(**[32]uintptr)(factory)
	defer syscall.SyscallN(fv[2], uintptr(factory))
	for i := 0; i < 16; i++ {
		var adapter unsafe.Pointer
		hr, _, _ := syscall.SyscallN(fv[12], uintptr(factory), uintptr(i), uintptr(unsafe.Pointer(&adapter)))
		if uint32(hr) == 0x887a0002 {
			break
		}
		if int32(hr) < 0 || adapter == nil {
			break
		}
		av := *(**[16]uintptr)(adapter)
		var d dxgiAdapterDesc1
		hr, _, _ = syscall.SyscallN(av[10], uintptr(adapter), uintptr(unsafe.Pointer(&d)))
		syscall.SyscallN(av[2], uintptr(adapter))
		if int32(hr) < 0 || d.Flags&2 != 0 {
			continue
		}
		out = append(out, PCGPU{ID: fmt.Sprintf("gpu-%d", i), Name: windows.UTF16ToString(d.Description[:]), Dedicated: uint64(d.DedicatedVideoMemory), Shared: uint64(d.SharedSystemMemory), MemoryKnown: true})
	}
	return out, nil
}
func readPCHardware() PCHardware {
	h := PCHardware{Supported: true, Threads: runtime.NumCPU(), GPUs: []PCGPU{}, Notes: []string{}}
	h.CPU = pcRegistryString(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
	v := windows.RtlGetVersion()
	name := "Windows"
	if v.MajorVersion == 10 {
		if v.BuildNumber >= 22000 {
			name = "Windows 11"
		} else {
			name = "Windows 10"
		}
	}
	h.OS = fmt.Sprintf("%s (%d.%d, build %d)", name, v.MajorVersion, v.MinorVersion, v.BuildNumber)
	k := windows.NewLazySystemDLL("kernel32.dll")
	m := memoryStatusEx{}
	m.Length = uint32(unsafe.Sizeof(m))
	p := k.NewProc("GlobalMemoryStatusEx")
	if p.Find() == nil {
		ok, _, _ := p.Call(uintptr(unsafe.Pointer(&m)))
		if ok != 0 {
			h.RAM = m.TotalPhys
			h.AvailableRAM = m.AvailPhys
		}
	}
	h.Cores = pcPhysicalCores(k)
	metrics := windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")
	if metrics.Find() == nil {
		w, _, _ := metrics.Call(0)
		ht, _, _ := metrics.Call(1)
		h.ScreenWidth = int(w)
		h.ScreenHeight = int(ht)
	}
	var e error
	h.GPUs, e = pcGPUs()
	if e != nil {
		h.Notes = append(h.Notes, "Windows could not provide graphics adapter details. Check Task Manager for the GPU name and dedicated memory.")
	}
	return h
}
