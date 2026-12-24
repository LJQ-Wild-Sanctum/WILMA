# Local WebView2 loader change

Based on github.com/jchv/go-webview2 at 56598839c808 (2026-02-05).
The original MIT license remains in LICENSE.

WL Content Studio 0.1.1 replaces the upstream in-memory DLL loader with
Windows LoadLibraryExW. It loads WebView2Loader.dll only from the executable's
directory, with dependency lookup restricted to that directory and System32.
There is no embedded DLL, reflective PE loader, or go-winloader dependency.
The official Microsoft x64 SDK loader is distributed as an ordinary DLL next
to the executable. Missing DLLs produce an actionable startup error.

The main module uses a local replace directive, so go mod vendor preserves
this change. Run go build -mod=vendor from Source to reproduce the application.

## Private RC 1

The application only writes text to the clipboard on request. The wrapper denies automatic programmatic clipboard reads. The loader's missing-file message uses WILMA.exe. These changes are also present in the vendored copy.
