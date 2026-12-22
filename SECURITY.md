# Security and privacy

## Report a problem privately

Send a private message to [LJQUJD on Patreon](https://www.patreon.com/cw/ljqujd) with the app version, a summary and steps to reproduce the issue. For a problem with a download, include the public listing link and filename. Avoid posting private reports in public issues.

Remove personal paths, website handoff tickets, temporary download URLs and credentials. Do not attach private saves or suspect executable files.

## What WILMA does on your computer

- A normal launch installs a local runtime and keeps a separate user profile. The profile includes preferences, history, file indexes and recovery information. WILMA can read and modify files in locations you connect. Back up important saves before bulk edits.
- Website links register a per-user Windows handler for `wilma://`. You can disable this in Options. The website can still be used with a browser.
- Website downloads request release information from Wild Sanctum and may fetch files from approved delivery providers. WILMA verifies the expected size and SHA-256. Interrupted downloads can retain partial data locally.
- The installed app contacts Wild Sanctum to check for updates. Other features can contact external services, including Discord for server icons and the FFmpeg provider when you request video tools. Online guides and videos link to their respective hosts.
- Update checks and content file checks serve different purposes. A verified app update does not establish that a specific community download is safe.

For package hashes and Windows signing status, see [VERIFY.md](VERIFY.md).
