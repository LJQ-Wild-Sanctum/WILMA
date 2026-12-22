# WILMA 1.2.0 - 11 December 2026

- Added the main-app Wild Sanctum installation/save client, compact view and same-instance website handoff.
- Added resumable HTTPS transfers with exact-size and SHA-256 verification; temporary site tickets are never saved in history.
- Reused normal installation, update backups, Media import and undo engines. Repeated downloads verify installed files before reusing a receipt.
- Added Media-only setup and comic ZIP folder/page handling. Fixed first-use Media import before an initial library scan.
- Kept the original profile and saved game connection authoritative. Unavailable saved destinations receive an actionable message.
- Reworked Start here and removed redundant page headers. Moved the library tools and folder buttons beside their controls.
- Compacted incoming-content and Media tabs. Merged the Images/Videos filter into Media; selected actions appear when relevant.
- Added website source labels and combined installation history.

Website deployment and a final Windows smoke test remain separate release checks. No live website changes were made by this update.
