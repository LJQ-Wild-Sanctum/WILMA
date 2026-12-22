# Build WILMA for Windows x64

The source includes Go dependencies, the modified WebView2 wrapper and Windows resource objects. Building an executable does not create a signed update package. This candidate uses Go 1.27.5, matching CI.

## Build in Windows PowerShell

From the repository root, with Go 1.27.5 on PATH, run

```powershell
New-Item -ItemType Directory -Force build | Out-Null
$env:CGO_ENABLED = '0'
go build -mod=vendor -buildvcs=false -trimpath -ldflags='-H windowsgui -s -w' -o build/WILMA.exe .
if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
$env:WL_QA_WINDOWS_EXE = (Resolve-Path build/WILMA.exe).Path
go test -mod=vendor -count=1 ./...
if ($LASTEXITCODE -ne 0) { throw 'Tests failed' }
Get-FileHash -Algorithm SHA256 -LiteralPath '.\build\WILMA.exe'
```

## Run with an isolated profile

Install Microsoft Edge WebView2 Runtime if needed. WILMA also needs the x64 WebView2Loader.dll beside the EXE. The optional helper uses Python 3.11 or newer and the [verified 1.4.1 ZIP](VERIFY.md). It checks the complete archive and the loader, copies its license and optionally supplies offline tutorials. It never uses the old EXE.

```powershell
py -3 tools/prepare_runtime.py "$HOME\Downloads\WILMA-1.4.1-Windows.zip" --tutorials
if ($LASTEXITCODE -ne 0) { throw 'Runtime preparation failed' }
$env:WL_STUDIO_DATA = Join-Path $PWD 'build\isolated-profile'
.\build\WILMA.exe
```

Omit `--tutorials` for the loader and its license alone. A development profile skips managed installation and automatic self-update. Use disposable test files and leave website registration off for isolated tests. Close this PowerShell window when finished.

## Maintainers

The Linux job runs the race-checked Go suite, source checks and a Windows cross-build. The Windows job tests its own native build. Check both jobs before packaging. The resource source files are `winres.json`, `assets/studio.manifest` and `assets/wilma.ico`. The two bundled COFF resource objects contain the same version metadata. Use go-winres v0.3.3 when regenerating them. Test the final Windows ZIP as a separate step, including the loader, security notices, offline tutorials and recovery flow. Keep signing credentials outside the repository.
