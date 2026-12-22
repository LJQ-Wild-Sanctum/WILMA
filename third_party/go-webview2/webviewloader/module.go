package webviewloader

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	nativeOnce sync.Once
	nativeDLL  *windows.DLL
	nativeErr  error
)

// nativeLoader uses the ordinary Windows loader. It never maps executable
// code itself or searches the current working directory for the SDK DLL.
func nativeLoader() (*windows.DLL, error) {
	nativeOnce.Do(func() {
		executable, err := os.Executable()
		if err != nil {
			nativeErr = err
			return
		}
		executable, err = filepath.Abs(executable)
		if err != nil {
			nativeErr = err
			return
		}
		path := filepath.Join(filepath.Dir(executable), "WebView2Loader.dll")
		handle, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
		if err != nil {
			nativeErr = fmt.Errorf("Unable to load %s: %w. Extract the whole ZIP and keep WebView2Loader.dll beside WL-Content-Studio.exe", path, err)
			return
		}
		nativeDLL = &windows.DLL{Name: path, Handle: handle}
	})
	return nativeDLL, nativeErr
}

func nativeProc(name string) (*windows.Proc, error) {
	dll, err := nativeLoader()
	if err != nil {
		return nil, err
	}
	return dll.FindProc(name)
}

// CompareBrowserVersions returns -1, 0, or 1 for the two supplied versions.
func CompareBrowserVersions(v1, v2 string) (int, error) {
	p1, err := windows.UTF16PtrFromString(v1)
	if err != nil {
		return 0, err
	}
	p2, err := windows.UTF16PtrFromString(v2)
	if err != nil {
		return 0, err
	}
	proc, err := nativeProc("CompareBrowserVersions")
	if err != nil {
		return 0, err
	}
	var result int32
	hr, _, _ := proc.Call(uintptr(unsafe.Pointer(p1)), uintptr(unsafe.Pointer(p2)), uintptr(unsafe.Pointer(&result)))
	if int32(hr) < 0 {
		return 0, fmt.Errorf("CompareBrowserVersions returned HRESULT 0x%08X", uint32(hr))
	}
	return int(result), nil
}

// GetInstalledVersion returns an empty string if the runtime is absent.
func GetInstalledVersion() (string, error) {
	proc, err := nativeProc("GetAvailableCoreWebView2BrowserVersionString")
	if err != nil {
		return "", err
	}
	var result *uint16
	hr, _, _ := proc.Call(0, uintptr(unsafe.Pointer(&result)))
	defer windows.CoTaskMemFree(unsafe.Pointer(result))
	if int32(hr) < 0 {
		if uint32(hr)&0xFFFF == uint32(windows.ERROR_FILE_NOT_FOUND) {
			return "", nil
		}
		return "", fmt.Errorf("GetAvailableCoreWebView2BrowserVersionString returned HRESULT 0x%08X", uint32(hr))
	}
	return windows.UTF16PtrToString(result), nil
}

// CreateCoreWebView2EnvironmentWithOptions calls the Microsoft SDK export.
func CreateCoreWebView2EnvironmentWithOptions(browserExecutableFolder, userDataFolder *uint16, environmentOptions, environmentCompletedHandle uintptr) (uintptr, error) {
	proc, err := nativeProc("CreateCoreWebView2EnvironmentWithOptions")
	if err != nil {
		return 0, err
	}
	hr, _, _ := proc.Call(uintptr(unsafe.Pointer(browserExecutableFolder)), uintptr(unsafe.Pointer(userDataFolder)), environmentOptions, environmentCompletedHandle)
	return hr, nil
}
