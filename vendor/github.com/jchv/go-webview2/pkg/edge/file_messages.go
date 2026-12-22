//go:build windows

package edge

import (
	"encoding/json"
	"errors"
	"github.com/jchv/go-webview2/internal/w32"
	"golang.org/x/sys/windows"
	"net/url"
	"strings"
	"unsafe"
)

// Stable WebView2 interfaces introduced in SDK 1.0.1774.30. Vtable layout and
// GUIDs follow Microsoft's WebMessageObjects specification.
type fileMessageArgsVtbl struct {
	iCoreWebView2WebMessageReceivedEventArgsVtbl
	AdditionalObjects ComProc
}
type fileMessageArgs struct{ vtbl *fileMessageArgsVtbl }
type fileObjectCollectionVtbl struct {
	_IUnknownVtbl
	Count        ComProc
	ValueAtIndex ComProc
}
type fileObjectCollection struct{ vtbl *fileObjectCollectionVtbl }
type nativeFileVtbl struct {
	_IUnknownVtbl
	Path ComProc
}
type nativeFile struct{ vtbl *nativeFileVtbl }
type fileUnknown struct{ vtbl *_IUnknownVtbl }

var fileMessageArgsIID = windows.GUID{Data1: 0x50a798ac, Data2: 0x40fa, Data3: 0x4634, Data4: [8]byte{0x8f, 0xb7, 0x94, 0x19, 0xe5, 0xe8, 0xa3, 0xf8}}
var nativeFileIID = windows.GUID{Data1: 0xf2c19559, Data2: 0x6bc1, Data3: 0x4583, Data4: [8]byte{0xa7, 0x57, 0x90, 0x02, 0x1b, 0xe9, 0xaf, 0xec}}

func filePathsFromMessage(args *iCoreWebView2WebMessageReceivedEventArgs) ([]string, error) {
	var extended *fileMessageArgs
	hr, _, _ := args.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&fileMessageArgsIID)), uintptr(unsafe.Pointer(&extended)))
	if int32(hr) < 0 || extended == nil {
		return nil, errors.New("Update Microsoft WebView2 Runtime to queue files without copying")
	}
	defer extended.vtbl.Release.Call(uintptr(unsafe.Pointer(extended)))
	var collection *fileObjectCollection
	hr, _, _ = extended.vtbl.AdditionalObjects.Call(uintptr(unsafe.Pointer(extended)), uintptr(unsafe.Pointer(&collection)))
	if int32(hr) < 0 || collection == nil {
		return nil, errors.New("No Explorer files were provided")
	}
	defer collection.vtbl.Release.Call(uintptr(unsafe.Pointer(collection)))
	var count uint32
	hr, _, _ = collection.vtbl.Count.Call(uintptr(unsafe.Pointer(collection)), uintptr(unsafe.Pointer(&count)))
	if int32(hr) < 0 || count == 0 || count > 500 {
		return nil, errors.New("Choose 1 to 500 files")
	}
	paths := make([]string, 0, count)
	for i := uint32(0); i < count; i++ {
		var object *fileUnknown
		hr, _, _ = collection.vtbl.ValueAtIndex.Call(uintptr(unsafe.Pointer(collection)), uintptr(i), uintptr(unsafe.Pointer(&object)))
		if int32(hr) < 0 || object == nil {
			return nil, errors.New("Unable to read a dropped file")
		}
		var file *nativeFile
		hr, _, _ = object.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(object)), uintptr(unsafe.Pointer(&nativeFileIID)), uintptr(unsafe.Pointer(&file)))
		object.vtbl.Release.Call(uintptr(unsafe.Pointer(object)))
		if int32(hr) < 0 || file == nil {
			return nil, errors.New("Drop files from Explorer; folders and virtual files are not supported")
		}
		var path *uint16
		hr, _, _ = file.vtbl.Path.Call(uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(&path)))
		file.vtbl.Release.Call(uintptr(unsafe.Pointer(file)))
		if int32(hr) < 0 || path == nil {
			return nil, errors.New("Unable to find this file on disk")
		}
		value := w32.Utf16PtrToString(path)
		windows.CoTaskMemFree(unsafe.Pointer(path))
		if value == "" {
			return nil, errors.New("This virtual file has no local path")
		}
		paths = append(paths, value)
	}
	return paths, nil
}
func (e *Chromium) handleFileMessage(sender *ICoreWebView2, args *iCoreWebView2WebMessageReceivedEventArgs, message string) bool {
	if !strings.HasPrefix(message, "wilma-intake:") {
		return false
	}
	if e.FileMessageOrigin == "" || len(message) > 100 {
		return true
	}
	var source *uint16
	hr, _, _ := args.vtbl.GetSource.Call(uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&source)))
	if int32(hr) < 0 || source == nil {
		return true
	}
	location := w32.Utf16PtrToString(source)
	windows.CoTaskMemFree(unsafe.Pointer(source))
	u, err := url.Parse(location)
	if err != nil || u.Scheme+"://"+u.Host != e.FileMessageOrigin {
		return true
	}
	paths, err := filePathsFromMessage(args)
	response := map[string]interface{}{"wilmaFilePaths": message, "paths": paths}
	if err != nil {
		response["error"] = err.Error()
	}
	b, _ := json.Marshal(response)
	text, _ := windows.UTF16PtrFromString(string(b))
	sender.vtbl.PostWebMessageAsJSON.Call(uintptr(unsafe.Pointer(sender)), uintptr(unsafe.Pointer(text)))
	return true
}
