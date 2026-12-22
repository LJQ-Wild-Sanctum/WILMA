# Check the Windows download

These checks apply to the **1.4.1 Windows x64 release**. They do not identify a future 1.4.2 build.

In PowerShell, open the folder containing the downloaded ZIP and run

```powershell
Get-FileHash -Algorithm SHA256 -LiteralPath '.\WILMA-1.4.1-Windows.zip'
```

| File | Expected SHA-256 |
|---|---|
| WILMA-1.4.1-Windows.zip | `19269ba18b21ddfb24cf3383c222478870f12422ca55988cc34c43c3a6a37c67` |
| WILMA.exe | `35bbad768b9ad7c33322f2db66ad61ebbbf30daeba4cd944d4ed45a8b88f2a71` |
| WebView2Loader.dll | `3426dcc55fdfb8b5e7ac623cf33b4ccf283fbf68a0c5a65bddfdb4d749a8abee` |

After extracting the ZIP, you can repeat the command in the extracted folder with the other filenames. Letter case does not matter. If a value differs, check the version and stop before running the file.

The 1.4.1 Windows build and the executable in the packaged 1.4.1 release were compared byte for byte. The other files in the release ZIP include the loader, tutorials, notices and documentation. A matching hash identifies the bytes. It cannot certify the behaviour of the app or any community content.

The updater checks the signed manifest using a public key compiled into WILMA. The website update signature and a Windows publisher certificate are separate. WILMA 1.4.1 has no embedded Authenticode signature. Do not disable Defender or ignore a security alert to complete installation.
