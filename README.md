# WILMA

**Wild Life Management Assistant** for Windows 10 and 11 x64, by **LJQUJD** at Wild Sanctum.

WILMA helps you organise Wild Life RPG files, install supported creations and manage pictures and videos. You can also use [Wild Sanctum](https://beta.wild-sanctum.com/) with ordinary browser downloads. WILMA and the website connection are optional.

**Current Windows release 1.4.1** · [Release notes](CHANGELOG-1.4.1.md) · [Verify the download](VERIFY.md)

**Source in this tree** is the [1.4.2 development candidate](CHANGELOG-1.4.2.md). It contains a repaired graphic. Expect a different executable hash from the 1.4.1 download.

## Get started

1. Close WILMA after any transfers finish. Extract the entire official Windows ZIP into a new folder. Keep the WebView2 loader next to the executable.
2. Run `WILMA.exe`. The app needs the Microsoft Edge WebView2 Runtime. Normal startup copies the app into `%LOCALAPPDATA%\Wild Sanctum\WILMA`. WILMA keeps your existing profile at `%APPDATA%\WildLifeContentStudio`.
3. Connect the game folder for game imports, or choose a separate media folder for artwork and videos. Check your destinations before installing.
4. To open requests from Wild Sanctum, choose **Start here → Enable website links**. You can leave automatic installation of new files off and review requests. **Save for later** downloads files to the Content Pile. It uses bandwidth and disk space.

To disconnect, choose **Options → Disable website links** or run `WILMA.exe --unregister-website`. To remove the app, disconnect first, close it and remove its runtime directory and shortcuts. Keep the profile, saved content and recovery files until you have backed up anything you want to retain.

## Updates and trust

The installed manager checks for updates at startup and every 12 hours. Click the version status to check manually. You choose when to update. The updater verifies signed release information and checks the package and executable against their expected hashes. A changed Windows loader requires a full manual installation.

The 1.4.1 executable has no embedded Windows publisher signature. [Verification instructions](VERIFY.md) explain what you can check. [Security and privacy](SECURITY.md) describes the files, network connections and reporting process.

## Build from source

See [BUILD.md](BUILD.md) for Go and Windows requirements, offline dependency checks and the test workflow. [WEBSITE_INTEGRATION.md](WEBSITE_INTEGRATION.md) records the website handoff protocol.

## Permissions

The [MIT license](LICENSE) covers the project code. See [ASSETS.md](ASSETS.md) for artwork and tutorials, and [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt) for third-party components. Wild Sanctum is an independent community project.
