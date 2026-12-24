# Reproduce the Windows x64 executable

Use Go 1.27.5 with the committed vendor directory, local WebView2 changes and both .syso files. Run from a fresh checkout. The reference build uses Linux amd64.

    export CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off
    GOOS=windows GOARCH=amd64 go build -mod=vendor -buildvcs=false -trimpath -ldflags="-H windowsgui -s -w" -o WILMA.exe .
    sha256sum WILMA.exe

Expected SHA-256

    e31b79f1d763b9f9537e144fdd6bb4533720dba9df305377170546f451660305

The official Windows package includes the x64 WebView2Loader.dll, licence notices and two offline tutorial videos separately. Use the DLL beside WILMA.exe. The executable alone is insufficient. The source archive includes a Distribution directory for offline assembly. The GitHub tree omits the prebuilt DLL and videos. Read VERIFY.md for the complete ZIP checksum.

For tests use a disposable profile with no real game data. Run `go test -mod=vendor -count=1 ./...` and `go vet -mod=vendor ./...`. See QA/first.py for the browser checks. Set CHROMIUM_EXE and run with a Linux build and the web directory as arguments.
