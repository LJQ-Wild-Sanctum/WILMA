//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	user32       = windows.NewLazySystemDLL("user32.dll")
	ole32        = windows.NewLazySystemDLL("ole32.dll")
	shell32      = windows.NewLazySystemDLL("shell32.dll")
	comdlg32     = windows.NewLazySystemDLL("comdlg32.dll")
	kernel32     = windows.NewLazySystemDLL("kernel32.dll")
	dialogMu     sync.Mutex
	windowHandle atomic.Uintptr
)

func fatal(e error) {
	title, _ := syscall.UTF16PtrFromString("WILMA")
	msg, _ := syscall.UTF16PtrFromString(e.Error())
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(title)), 0x10)
}

// Each native picker owns a single-threaded COM apartment and its OS thread.
func initDialogThread() (func(), error) {
	runtime.LockOSThread()
	hr, _, _ := ole32.NewProc("CoInitializeEx").Call(0, 2)
	if int32(hr) < 0 {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("Unable to open Windows picker: HRESULT 0x%08X", uint32(hr))
	}
	return func() {
		ole32.NewProc("CoUninitialize").Call()
		runtime.UnlockOSThread()
	}, nil
}

type browseInfo struct {
	Owner       uintptr
	Root        uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	Callback    uintptr
	Param       uintptr
	Image       int32
}

func pickFolder() (string, error) {
	dialogMu.Lock()
	defer dialogMu.Unlock()
	done, err := initDialogThread()
	if err != nil {
		return "", err
	}
	defer done()
	title, _ := windows.UTF16PtrFromString("Choose your Wild Life content root or artwork folder")
	var displayName [260]uint16
	info := browseInfo{Owner: windowHandle.Load(), DisplayName: &displayName[0], Title: title, Flags: 0x0251}
	pidl, _, _ := shell32.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	if pidl == 0 {
		return "", nil
	}
	defer ole32.NewProc("CoTaskMemFree").Call(pidl)
	path := make([]uint16, 32768)
	ok, _, _ := shell32.NewProc("SHGetPathFromIDListEx").Call(pidl, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	runtime.KeepAlive(path)
	if ok == 0 {
		return "", errors.New("Choose a filesystem folder, such as a drive folder or network share")
	}
	return windows.UTF16ToString(path), nil
}
func reveal(p string) error {
	explorer := filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")
	cmd := exec.Command(explorer, p)
	if i, e := os.Stat(p); e == nil && !i.IsDir() {
		cmd = exec.Command(explorer, "/select,", p)
	}
	return cmd.Start()
}
func gameRunning() bool {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return true
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	err = windows.Process32First(snapshot, &entry)
	for err == nil {
		name := strings.ToLower(windows.UTF16ToString(entry.ExeFile[:]))
		if name == "wildlife.exe" || name == "wildlifec.exe" || name == "wildlife-win64-shipping.exe" || name == "wildlifec-win64-shipping.exe" {
			return true
		}
		err = windows.Process32Next(snapshot, &entry)
	}
	return err != windows.ERROR_NO_MORE_FILES
}
func runWindow(url, dir string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	version, e := webviewloader.GetInstalledVersion()
	if e != nil {
		fatal(e)
		return
	}
	if version == "" {
		fatal(errors.New("Microsoft WebView2 Runtime is missing. Install it from https://developer.microsoft.com/microsoft-edge/webview2/ and reopen WILMA."))
		return
	}

	quick := strings.Contains(url, "view=quick") || sanctumQuickRequested.Swap(false)
	if quick && !strings.Contains(url, "view=quick") {
		url += "&view=quick"
	}
	metrics := user32.NewProc("GetSystemMetrics")
	screenW, _, _ := metrics.Call(0)
	screenH, _, _ := metrics.Call(1)
	dpi := uintptr(96)
	dpiProc := user32.NewProc("GetDpiForSystem")
	if dpiProc.Find() == nil {
		if value, _, _ := dpiProc.Call(); value > 0 {
			dpi = value
		}
	}
	preferredW, preferredH, minW, minH := desktopSize(uint(screenW), uint(screenH), uint(dpi))
	width, height := preferredW, preferredH
	if quick {
		width, height = min(width, 540), min(height, 860)
	}
	w := webview.NewWithOptions(webview.WebViewOptions{FileMessageOrigin: strings.Split(url, "/?")[0], Debug: false, AutoFocus: true, DataPath: filepath.Join(dir, "webview"), WindowOptions: webview.WindowOptions{Title: "WILMA 2.0.0 | Wild Sanctum", Width: width, Height: height, Center: true, IconId: 1}})
	if w == nil {
		fatal(errors.New("Microsoft WebView2 Runtime is required. Install it from https://developer.microsoft.com/microsoft-edge/webview2/ and reopen the app."))
		return
	}
	defer w.Destroy()
	// The private build must never write the managed public receipt.
	windowHandle.Store(uintptr(w.Window()))
	defer windowHandle.Store(0)
	if quick {
		w.SetSize(460, 620, webview.HintMin)
	} else {
		w.SetSize(int(minW), int(minH), webview.HintMin)
	}
	w.Bind("closeStudio", func() { w.Terminate() })
	origin := strings.Split(url, "/?")[0]
	returnFull := !quick
	full := func(id string) {
		w.Dispatch(func() {
			quick = false
			w.SetSize(int(minW), int(minH), webview.HintMin)
			w.SetSize(int(preferredW), int(preferredH), webview.HintNone)
			target := origin + "/"
			if releaseIDPattern.MatchString(id) {
				target += "#sanctum=" + id
			}
			w.Navigate(target)
		})
	}
	compact := func() {
		w.Dispatch(func() {
			if !quick {
				returnFull = true
				quick = true
				w.SetSize(460, 620, webview.HintMin)
				w.SetSize(540, 860, webview.HintNone)
				w.Navigate(origin + "/quick-install.html")
			}
			h := windowHandle.Load()
			user32.NewProc("ShowWindow").Call(h, 9)
			user32.NewProc("SetForegroundWindow").Call(h)
		})
	}
	sanctumWindowMu.Lock()
	sanctumQuickHook = compact
	sanctumFullHook = full
	sanctumWindowMu.Unlock()
	defer func() {
		sanctumWindowMu.Lock()
		sanctumQuickHook = nil
		sanctumFullHook = nil
		sanctumWindowMu.Unlock()
	}()
	w.Bind("showQuickInstall", compact)
	w.Bind("showFullManager", full)
	w.Bind("finishQuickInstall", func() {
		w.Dispatch(func() {
			if returnFull {
				full("")
			} else {
				w.Terminate()
			}
		})
	})

	w.Navigate(url)
	w.Run()
}

// Field layout follows the x64 OPENFILENAMEW structure in commdlg.h.
type openFileName struct {
	Size             uint32
	Owner            uintptr
	Instance         uintptr
	Filter           *uint16
	CustomFilter     *uint16
	MaxCustomFilter  uint32
	FilterIndex      uint32
	File             *uint16
	MaxFile          uint32
	FileTitle        *uint16
	MaxFileTitle     uint32
	InitialDir       *uint16
	Title            *uint16
	Flags            uint32
	FileOffset       uint16
	FileExtension    uint16
	DefaultExtension *uint16
	CustomData       uintptr
	Hook             uintptr
	TemplateName     *uint16
	Reserved         uintptr
	ReservedWord     uint32
	FlagsEx          uint32
}

func pickPackage() (string, error) {
	return pickSingleFile("ZIP packages (*.zip)\x00*.zip\x00\x00", "Choose a WILMA backup", "zip")
}
func pickCompanion() (string, error) {
	return pickSingleFile("Windows apps (*.exe)\x00*.exe\x00\x00", "Choose the game or application EXE", "exe")
}
func pickSingleFile(filterText, titleText, extensionText string) (string, error) {
	dialogMu.Lock()
	defer dialogMu.Unlock()
	done, err := initDialogThread()
	if err != nil {
		return "", err
	}
	defer done()
	path := make([]uint16, 32768)
	filter := utf16.Encode([]rune(filterText))
	title, _ := windows.UTF16PtrFromString(titleText)
	extension, _ := windows.UTF16PtrFromString(extensionText)
	info := openFileName{Owner: windowHandle.Load(), Filter: &filter[0], FilterIndex: 1, File: &path[0], MaxFile: uint32(len(path)), Title: title, DefaultExtension: extension, Flags: 0x0208180C}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := comdlg32.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	runtime.KeepAlive(filter)
	runtime.KeepAlive(path)
	if ok == 0 {
		code, _, _ := comdlg32.NewProc("CommDlgExtendedError").Call()
		if code != 0 {
			return "", fmt.Errorf("Unable to open Windows picker: code 0x%X", code)
		}
		return "", nil
	}
	return windows.UTF16ToString(path), nil
}

func acquireInstance(dir string) (func(), error) {
	canonical, err := canonicalWindowsProfile(dir)
	if err != nil {
		return nil, err
	}
	// Keep the legacy raw-path mutex as well as canonical and known 8.3 names.
	// Changing only the key would allow a 1.2.x process to keep a second writer.
	paths := []string{dir, canonical}
	if value, err := windows.UTF16PtrFromString(canonical); err == nil {
		buffer := make([]uint16, 32768)
		if n, err := windows.GetShortPathName(value, &buffer[0], uint32(len(buffer))); err == nil && n > 0 && n < uint32(len(buffer)) {
			paths = append(paths, windows.UTF16ToString(buffer[:n]))
		}
	}
	handles := []uintptr{}
	closeAll := func() {
		for _, handle := range handles {
			kernel32.NewProc("CloseHandle").Call(handle)
		}
	}
	seen := map[string]bool{}
	for _, path := range paths {
		key := strings.ToLower(path)
		if seen[key] {
			continue
		}
		seen[key] = true
		h := sha256.Sum256([]byte(key))
		name, _ := syscall.UTF16PtrFromString("Local\\WLContentStudio-" + hex.EncodeToString(h[:]))
		handle, _, e := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(name)))
		if handle == 0 {
			closeAll()
			return nil, e
		}
		if e == syscall.ERROR_ALREADY_EXISTS {
			kernel32.NewProc("CloseHandle").Call(handle)
			closeAll()
			return nil, errors.New("WILMA is already running. Finish its active work and close the old window, then open the current version. Keep the existing profile and recovery folders intact")
		}
		handles = append(handles, handle)
	}
	return closeAll, nil
}

func openExternalURL(u string) error {
	operation, _ := windows.UTF16PtrFromString("open")
	target, e := windows.UTF16PtrFromString(u)
	if e != nil {
		return e
	}
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(windowHandle.Load(), uintptr(unsafe.Pointer(operation)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	runtime.KeepAlive(target)
	runtime.KeepAlive(operation)
	if r <= 32 {
		return fmt.Errorf("Windows could not open this link (code %d)", r)
	}
	return nil
}
func launchCompanion(p string) error {
	operation, _ := windows.UTF16PtrFromString("open")
	target, e := windows.UTF16PtrFromString(p)
	if e != nil {
		return e
	}
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(p))
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(windowHandle.Load(), uintptr(unsafe.Pointer(operation)), uintptr(unsafe.Pointer(target)), 0, uintptr(unsafe.Pointer(dir)), 1)
	runtime.KeepAlive(target)
	runtime.KeepAlive(operation)
	runtime.KeepAlive(dir)
	if r <= 32 {
		return fmt.Errorf("Windows could not launch this app (code %d)", r)
	}
	return nil
}

// A short 8.3 name, junction or relative spelling must not create another writer.
func canonicalWindowsProfile(dir string) (string, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(absolute, 0700); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	source, err := windows.UTF16PtrFromString(resolved)
	if err != nil {
		return "", err
	}
	buffer := make([]uint16, 32768)
	n, err := windows.GetLongPathName(source, &buffer[0], uint32(len(buffer)))
	if err != nil {
		return "", err
	}
	if n == 0 || n >= uint32(len(buffer)) {
		return "", errors.New("Windows profile path could not be normalized")
	}
	normalized := windows.UTF16ToString(buffer[:n])
	if strings.HasPrefix(normalized, `\\?\UNC\`) {
		normalized = `\\` + strings.TrimPrefix(normalized, `\\?\UNC\`)
	} else {
		normalized = strings.TrimPrefix(normalized, `\\?\`)
	}
	return filepath.Clean(normalized), nil
}
