# Verify WILMA 2.0.0

Run these commands in PowerShell in the folder containing the download, then in the extracted folder for the executable.

    Get-FileHash -Algorithm SHA256 .\WILMA-2.0.0-Windows.zip
    Get-FileHash -Algorithm SHA256 .\WILMA.exe

| File | Expected SHA-256 |
| --- | --- |
| WILMA-2.0.0-Windows.zip | `68a0359ef085cf223b23092c402e0137dd73b7e30748db71cb07b9b9cb865979` |
| WILMA.exe | `d7be4c5023d91b273e0104673e7aeeb9071278d088925aca51fd1641871b8d6e` |

Stop on any mismatch. The hash identifies the bytes. This build has no Windows publisher signature. Keep Windows protections enabled. Only use the complete package from an official source. Older versions can still check their signed release channel.
