# WILMA website handoff protocol

This describes the browser handoff used by WILMA. Server deployment is separate.

## WILMA 2.0

Go to Settings → Preferences to enable links. The active copy registers its own path for the current Windows user. Disable it in Options before moving the folder. Automatic installation is off until selected. The profile lives in `%APPDATA%\WILMA-2`. Old profiles remain separate.

## Browser handoff

- Game import: `wilma://install/<release-id>`
- Media save: `wilma://save/<release-id>`
- Optional permission: append `?ticket=<URL-encoded-scoped-ticket>`.
- IDs are 1-96 ASCII letters, digits, underscore or hyphen, beginning with a letter/digit. No URLs, filenames, local paths, commands or other query parameters belong in the link.
- Registration is per Windows user: `"<absolute WILMA.exe>" --website "%1"`. The user enables it in WILMA. The website must use a real click and explain the browser's Open WILMA prompt.
- Keep ordinary Download available. If WILMA does not open, show Get WILMA and Try again. Do not silently repeat protocol launches or claim detection is certain.
- Do not probe/poll WILMA's localhost services from the website. They are authenticated app/instance channels with no website CORS access. Progress and completion are shown inside WILMA.

The app has a fixed trusted site: `https://beta.wild-sanctum.com`. A production-origin change requires a deliberate client update. There is no arbitrary `site` or `download-url` URI argument.

## Release manifest

WILMA requests:

```http
GET /api/wilma/v1/releases/<release-id>/manifest/
Accept: application/json
User-Agent: WILMA/1.3.0
Authorization: Bearer <optional-scoped-ticket>
```

Public downloads must work without website registration. If existing download policy needs a short permission, issue a release-scoped ticket after the site's normal access/age checks. Never put a browser session, account password or broad API credential in the link. WILMA holds this ticket only in memory and does not send it to object storage.

Example response (substitute real size, SHA-256, URL and identifiers):

```json
{
  "schema": 1,
  "release": "release-123",
  "kind": "game",
  "title": "A quiet place",
  "creator": "Creator name",
  "version": "1.0",
  "page": "https://beta.wild-sanctum.com/content/release-123/",
  "files": [
    {
      "id": "file-123",
      "name": "A quiet place.wlsave",
      "size": 421777,
      "sha256": "64-lowercase-hex-digits-from-the-actual-stored-file",
      "url": "https://downloads.wild-sanctum.com/signed-object-url"
    }
  ]
}
```

`kind` must match the URI: `game` for install, `media` for save. Manifest responses must remain on the trusted site, return schema 1 and fit within 8 MiB. File IDs must be unique; filenames must be valid Windows basenames. File order is authoritative, especially for loose comic pages. Supply only eligible artifacts, not every attachment from a mixed-content post.

Use a new version/file hash when a release changes. Stable release/file IDs and content hashes enable safe receipt reuse. Signed URL changes alone do not count as a new installation.

## Download delivery

- HTTPS, valid system-trusted certificates, port 443. Only the site itself and supported storage hosts: `*.backblazeb2.com`, `*.r2.cloudflarestorage.com`, `downloads.wild-sanctum.com`, `media.wild-sanctum.com`, `files-beta.wild-sanctum.com`.
- URLs may be pre-signed. Object downloads do not receive the scoped manifest ticket. Private/loopback/link-local destinations and arbitrary redirect hosts are rejected. At most four redirects are accepted.
- Serve exact immutable bytes and correct Content-Length. Do not gzip/re-encode the artifact. SHA-256 and exact length are required before collection or destination writes.
- Range support is recommended: a resumed request uses `Range: bytes=<offset>-`; return exact Content-Range and remaining size. If Range is unsupported, returning the entire file with HTTP 200 safely restarts it.
- Expired permissions/URLs should return 401, 403 or 410. Retrying fetches a fresh manifest/download URL. A 404 or 501 manifest endpoint explains that ordinary Download should be used.
- Large transfers have an inactivity guard and cancellation, not a short total-time deadline. Provide signed URL lifetimes suitable for large files and resumed requests.

## Eligibility and destinations

**Game** uses WILMA's existing supported `.wlsave`/`.zip` import engine. It does not install arbitrary mods, executables or PAKs. The same package format/size/integrity restrictions as manual installation apply. The connected game root is authoritative. New content may auto-install after opt-in; differing existing files require an explicit backed-up update. A running game blocks installation until closed.

**Media** accepts supported images/videos and media ZIPs. A Media destination is enough; game setup is not required. ZIP chapter paths are kept, page names use natural order, and loose manifest file order is retained as Media order metadata. Text notes and common OS metadata are ignored, never opened. Unsafe paths, links, case-insensitive duplicate entries and executable payloads are rejected. Media filename conflicts require review and keep both copies. Original game package/archive bytes are not rewritten.

Normal manual downloads and WILMA's Downloads inbox remain usable independently. Lucky's WLMM is outside this update.

## Release gates still to do

1. Add the manifest endpoint, eligibility and browser handoff/fallback UI to the actual beta website.
2. Test an eligible public release while signed out, including the site's ordinary access/age preference flow.
3. Test a real signed CDN download, expiry/refresh, interrupted Range retry, game update and Media/comic release.
4. Smoke-test this final WILMA Windows build: first enable, browser prompt, already-running app, compact/full transitions, game-running check, Show in WILMA/Media, undo and app relocation/reconnect.
5. Keep the existing manual Download button and install help available during beta testing.

## Save game content for later (1.3.0)

`wilma://store/RELEASE?ticket=SIGNED_TICKET` accepts the same game-file selection as install. The manifest declares `action: store`, bound to the signed permission; the client rejects an action mismatch. The download is checked and collected in the Content Pile with its source attribution. It does not prepare an installation, require a game folder, modify game saves, or offer installation undo. Show Content Pile opens the existing Install content area. A maximum 3,072-character ticket and 4,096-character URI allow the website's bounded 128-file selections.


## Collection contract (schema 2)

One `wilma://install/collection-UUID?ticket=...` or `wilma://store/collection-UUID?ticket=...` opens a native collection review. The same trusted manifest endpoint returns schema 2 with title, same-origin page, ordered items, manual/mirror notes and an unavailable-entry count. Each item contains a signed child release permission, action, kind, title and exact byte count. Child requests are validated against the existing schema 1 contract. Only native confirmation queues them. Nested collections, duplicate child actions, mismatched actions, invalid tickets, oversized manifests and off-site page addresses are rejected. Up to 1,000 website entries / 2,000 destination tasks are supported, with explicit rejection above that limit.

Bearer tickets are never serialized to public app state or saved history. Queue tickets are memory-only. Cancellation affects this collection's pending/current work; completed entries and unrelated requests remain. Partial results show failure rather than collection-wide success.
