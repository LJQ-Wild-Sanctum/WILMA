# WILMA 1.3.1 - Windows file safety and website downloads

- Permanent Delete captures the identity of the actual file handle used during preview. Windows checks and removes the same staged handle while excluding concurrent writers/replacements. The complete selection is checked before staging.
- Saved Content Pile packages are hashed again before reuse or installation. An altered copy is retained and a valid new download gets a separate file.
- Identical packages from different website releases retain separate saved files and creator/release credits. This deliberately favors independent update/removal over cross-release disk deduplication.
- First normal Windows launch installs the runtime into `%LOCALAPPDATA%\Wild Sanctum\WILMA`. The profile remains `%APPDATA%\WildLifeContentStudio`. A prior executable/loader is retained for recovery.
- Previously enabled WILMA-owned website links and existing WILMA shortcuts are repaired. Disabled links and removed shortcuts stay disabled/removed.
- A running receiver must prove its version and collection/selection capabilities before it receives a website ticket. An incompatible old copy is never forcibly killed; finish its work and close it once before upgrading.
- The displayed version comes from the running backend. A different pending selection is reported instead of silently ignored.

This is a manual download-and-open update, not a complete self-updater. The companion website update fixes collection file choices, optional-guide notes and guest return paths. Native validation and remaining owner acceptance are recorded separately.
