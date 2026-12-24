# Verify WILMA 2.0.0

Run these commands in PowerShell in the folder containing the download, then in the extracted folder for the executable.

    Get-FileHash -Algorithm SHA256 .\WILMA-2.0.0-Windows.zip
    Get-FileHash -Algorithm SHA256 .\WILMA.exe

| File | Expected SHA-256 |
| --- | --- |
| WILMA-2.0.0-Windows.zip | `2a8c6a2c094939fb4b00ee3e68bb1c83f6230739a252b9d2f9166f0154b34a61` |
| WILMA.exe | `e31b79f1d763b9f9537e144fdd6bb4533720dba9df305377170546f451660305` |

Stop on any mismatch. The hash identifies the bytes. This build has no Windows publisher signature. Keep Windows protections enabled. Only use the complete package from an official source. Older versions can still check their signed release channel.
