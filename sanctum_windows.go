//go:build windows

package main

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const sanctumRegistryKey = `Software\Classes\wilma`

var sanctumAdvapi = windows.NewLazySystemDLL("advapi32.dll")

func sanctumCommand() (string, error) {
	p, e := os.Executable()
	if e != nil {
		return "", e
	}
	if strings.ContainsAny(p, "\"\r\n") {
		return "", errors.New("Move the WILMA folder to a normal Windows path")
	}
	return `"` + p + `" --website "%1"`, nil
}
func sanctumSetRegistry(path, name, value string) error {
	sub, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	n, e := windows.UTF16PtrFromString(name)
	if e != nil {
		return e
	}
	v, e := windows.UTF16FromString(value)
	if e != nil {
		return e
	}
	var h windows.Handle
	code, _, _ := sanctumAdvapi.NewProc("RegCreateKeyExW").Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(sub)), 0, 0, 0, windows.KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&h)), 0)
	runtime.KeepAlive(sub)
	if code != 0 {
		return syscall.Errno(code)
	}
	defer windows.RegCloseKey(h)
	code, _, _ = sanctumAdvapi.NewProc("RegSetValueExW").Call(uintptr(h), uintptr(unsafe.Pointer(n)), 0, windows.REG_SZ, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	runtime.KeepAlive(n)
	runtime.KeepAlive(v)
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
func registerSanctumProtocol() error {
	cmd, e := sanctumCommand()
	if e != nil {
		return e
	}
	if e = sanctumSetRegistry(sanctumRegistryKey, "", "WILMA website installation"); e != nil {
		return e
	}
	if e = sanctumSetRegistry(sanctumRegistryKey, "URL Protocol", ""); e != nil {
		return e
	}
	return sanctumSetRegistry(sanctumRegistryKey+`\shell\open\command`, "", cmd)
}
func sanctumRegisteredCommand() string {
	sub, _ := windows.UTF16PtrFromString(sanctumRegistryKey + `\shell\open\command`)
	var h windows.Handle
	if windows.RegOpenKeyEx(windows.HKEY_CURRENT_USER, sub, 0, windows.KEY_QUERY_VALUE, &h) != nil {
		return ""
	}
	defer windows.RegCloseKey(h)
	var kind, n uint32
	if windows.RegQueryValueEx(h, nil, nil, &kind, nil, &n) != nil || kind != windows.REG_SZ || n == 0 || n > 65536 {
		return ""
	}
	buf := make([]uint16, (n+1)/2)
	if windows.RegQueryValueEx(h, nil, nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf)
}
func sanctumProtocolRegistered() bool {
	want, err := sanctumCommand()
	return err == nil && sanctumRegisteredCommand() == want
}
func repairSanctumRegistration(enabled bool) error {
	if !enabled || sanctumProtocolRegistered() {
		return nil
	}
	previous := sanctumRegisteredCommand()
	if previous != "" && !ownedSanctumCommand(previous) {
		return errors.New("Another application owns wilma links. Use Reconnect website links to choose this WILMA")
	}
	return registerSanctumProtocol()
}
func ownedSanctumCommand(command string) bool {
	lower := strings.ToLower(command)
	return strings.HasPrefix(lower, `"`) && strings.HasSuffix(lower, `\wilma.exe" --website "%1"`)
}

func unregisterSanctumProtocol() error {
	if !ownedSanctumCommand(sanctumRegisteredCommand()) {
		return nil
	}
	for _, suffix := range []string{`\shell\open\command`, `\shell\open`, `\shell`, ""} {
		sub, _ := windows.UTF16PtrFromString(sanctumRegistryKey + suffix)
		code, _, _ := sanctumAdvapi.NewProc("RegDeleteKeyW").Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(sub)))
		if code != 0 && code != 2 {
			return syscall.Errno(code)
		}
	}
	return nil
}

var sanctumWindowMu sync.Mutex
var sanctumQuickHook func()
var sanctumFullHook func(string)
var sanctumQuickRequested atomic.Bool

func showSanctumQuick() {
	sanctumQuickRequested.Store(true)
	sanctumWindowMu.Lock()
	f := sanctumQuickHook
	sanctumWindowMu.Unlock()
	if f != nil {
		f()
	}
}
func showSanctumFull(id string) {
	sanctumWindowMu.Lock()
	f := sanctumFullHook
	sanctumWindowMu.Unlock()
	if f != nil {
		f(id)
	}
}
