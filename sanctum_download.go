package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const wilmaVersion = "1.4.2"
const sanctumOrigin = "https://beta.wild-sanctum.com"
const manifestByteLimit = 8 << 20

var errSanctumURLExpired = errors.New("The download link expired. Retry to request a fresh link")

var releaseIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$`)
var shaPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type SanctumRequest struct {
	Action     string `json:"action"`
	Release    string `json:"release"`
	Ticket     string `json:"-"`
	BatchID    string `json:"-"`
	BatchIndex int    `json:"-"`
}
type SanctumFile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	URL    string `json:"url"`
}
type SanctumManifest struct {
	Action      string                  `json:"action,omitempty"`
	Schema      int                     `json:"schema"`
	Release     string                  `json:"release"`
	Kind        string                  `json:"kind"`
	Title       string                  `json:"title"`
	Creator     string                  `json:"creator"`
	Version     string                  `json:"version"`
	Page        string                  `json:"page"`
	Files       []SanctumFile           `json:"files"`
	Items       []SanctumCollectionItem `json:"items,omitempty"`
	Notes       []SanctumCollectionNote `json:"notes,omitempty"`
	Unavailable int                     `json:"unavailable,omitempty"`
}

func parseSanctumURI(raw string) (SanctumRequest, error) {
	var q SanctumRequest
	if len(raw) > 4096 {
		return q, errors.New("Wild Sanctum link is too long")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "wilma" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" || (u.Host != "install" && u.Host != "save" && u.Host != "store") {
		return q, errors.New("Use an Install with WILMA or Save with WILMA link from Wild Sanctum")
	}
	q.Action = u.Host
	q.Release = strings.TrimPrefix(u.Path, "/")
	if !releaseIDPattern.MatchString(q.Release) || u.Path != "/"+q.Release {
		return q, errors.New("Invalid Wild Sanctum release ID")
	}
	values, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return q, errors.New("Invalid Wild Sanctum link")
	}
	for k, v := range values {
		if k != "ticket" || len(v) != 1 || len(v[0]) > 3072 || strings.ContainsAny(v[0], "\r\n\x00") {
			return q, errors.New("Unsupported Wild Sanctum link parameter")
		}
		q.Ticket = v[0]
	}
	return q, nil
}
func allowedSanctumURL(origin, raw string, download bool) (*url.URL, error) {
	base, e := url.Parse(origin)
	if e != nil {
		return nil, e
	}
	u, e := url.Parse(raw)
	if e != nil {
		return nil, e
	}
	u = base.ResolveReference(u)
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443" && u.Host != base.Host) {
		return nil, errors.New("The website supplied an unsupported download address")
	}
	h := strings.ToLower(u.Hostname())
	same := strings.EqualFold(u.Host, base.Host)
	cdn := strings.HasSuffix(h, ".backblazeb2.com") || strings.HasSuffix(h, ".r2.cloudflarestorage.com") || h == "downloads.wild-sanctum.com" || h == "media.wild-sanctum.com" || h == "files-beta.wild-sanctum.com"
	if !same && !(download && cdn) {
		return nil, errors.New("Download address is outside Wild Sanctum's supported file hosts")
	}
	return u, nil
}
func publicSanctumIP(ip net.IP) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return false
	}
	v := ip.To4()
	return v == nil || !(v[0] == 100 && v[1] >= 64 && v[1] <= 127)
}
func newSanctumClient(origin string) *http.Client {
	dial := &net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}
	t := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 2}
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		h, p, e := net.SplitHostPort(address)
		if e != nil || p != "443" {
			return nil, errors.New("Unsupported download connection")
		}
		ips, e := net.DefaultResolver.LookupIPAddr(ctx, h)
		if e != nil {
			return nil, e
		}
		if len(ips) == 0 {
			return nil, errors.New("Download host could not be resolved")
		}
		for _, v := range ips {
			if !publicSanctumIP(v.IP) {
				return nil, errors.New("Download host resolved to a local or private network")
			}
		}
		var last error
		for _, v := range ips {
			c, e := dial.DialContext(ctx, network, net.JoinHostPort(v.IP.String(), p))
			if e == nil {
				return c, nil
			}
			last = e
		}
		return nil, last
	}
	return &http.Client{Transport: t, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 {
			return errors.New("Too many download redirects")
		}
		if _, e := allowedSanctumURL(origin, req.URL.String(), true); e != nil {
			return e
		}
		// Scoped site tickets are never forwarded to an object-storage host.
		if len(via) > 0 && req.URL.Host != via[0].URL.Host {
			req.Header.Del("Authorization")
		}
		return nil
	}}
}
func fetchSanctumManifest(ctx context.Context, c *http.Client, origin string, q SanctumRequest) (SanctumManifest, error) {
	var m SanctumManifest
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	u := origin + "/api/wilma/v1/releases/" + q.Release + "/manifest/"
	req, e := http.NewRequestWithContext(ctx, "GET", u, nil)
	if e != nil {
		return m, e
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "WILMA/"+wilmaVersion)
	if q.Ticket != "" {
		req.Header.Set("Authorization", "Bearer "+q.Ticket)
	}
	r, e := c.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return m, ctx.Err()
		}
		return m, errors.New("Could not reach Wild Sanctum. Check your connection, then retry")
	}
	defer r.Body.Close()
	if r.Request == nil {
		return m, errors.New("Wild Sanctum returned an invalid response")
	}
	if _, e = allowedSanctumURL(origin, r.Request.URL.String(), false); e != nil {
		return m, errors.New("Download information must come from Wild Sanctum")
	}
	if r.StatusCode == 404 || r.StatusCode == 501 {
		return m, errors.New("Wild Sanctum has not enabled WILMA installation for this release yet. Use its normal Download button for now")
	}
	if r.StatusCode == 401 || r.StatusCode == 403 || r.StatusCode == 410 {
		return m, errors.New("This download permission is unavailable or expired. Open the content page and choose its WILMA button again")
	}
	if r.StatusCode != 200 {
		return m, fmt.Errorf("Wild Sanctum returned HTTP %d. Try again shortly", r.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, manifestByteLimit+1))
	if e != nil || len(b) > manifestByteLimit {
		if ctx.Err() != nil {
			return m, ctx.Err()
		}
		return m, errors.New("Could not read the download information")
	}
	if e = json.Unmarshal(b, &m); e != nil {
		return m, errors.New("Wild Sanctum supplied unreadable download information")
	}
	if isCollectionRequest(q) && m.Schema != 2 {
		return m, errors.New("This collection requires WILMA 1.3.0 and a current website collection link")
	}
	if m.Schema == 2 {
		return validateSanctumCollection(origin, q, m)
	}
	if m.Schema != 1 || m.Release != q.Release || (m.Kind != "game" && m.Kind != "media") || ((q.Action == "install" || q.Action == "store") && m.Kind != "game") || (m.Action != "" && m.Action != q.Action) || (q.Action == "save" && m.Kind != "media") || strings.TrimSpace(m.Title) == "" || len(m.Title) > 500 || len(m.Creator) > 240 || len(m.Version) > 100 || len(m.Files) == 0 {
		return m, errors.New("This release is not supported by this WILMA version")
	}
	page, e := allowedSanctumURL(origin, m.Page, false)
	if e != nil {
		return m, e
	}
	m.Page = page.String()
	seen := map[string]bool{}
	var total int64
	for n := range m.Files {
		f := &m.Files[n]
		if !releaseIDPattern.MatchString(f.ID) || seen[f.ID] || validName(f.Name) != nil || len(f.Name) > 230 || f.Size <= 0 || f.Size > 1<<40 || !shaPattern.MatchString(f.SHA256) {
			return m, errors.New("The release contains invalid file information")
		}
		seen[f.ID] = true
		if m.Kind == "game" && (!archiveNameValid(f.Name) || f.Size > installByteLimit) {
			return m, errors.New("This is not a supported Wild Life import package")
		}
		if m.Kind == "media" && incomingKind(f.Name) != "image" && incomingKind(f.Name) != "video" && !strings.EqualFold(filepath.Ext(f.Name), ".zip") {
			return m, errors.New("This media release contains an unsupported file type")
		}
		u, e := allowedSanctumURL(origin, f.URL, true)
		if e != nil {
			return m, e
		}
		f.URL = u.String()
		if total > (1<<50)-f.Size {
			return m, errors.New("The download size is too large")
		}
		total += f.Size
	}
	return m, nil
}

// Completed bytes are published only after exact size and SHA-256 checks.
// Partial files are retained for Range retries; a server without Range support
// starts the same file afresh. No game or Media destination is touched here.
func downloadSanctumFile(parent context.Context, c *http.Client, f SanctumFile, cache string, progress func(int64)) (string, error) {
	if e := os.MkdirAll(cache, 0700); e != nil {
		return "", e
	}
	dest := filepath.Join(cache, f.SHA256+".download")
	part := dest + ".part"
	if st, e := os.Lstat(dest); e == nil {
		if !st.Mode().IsRegular() {
			return "", errors.New("Download cache contains an unsupported file")
		}
		if st.Size() == f.Size {
			h, e := fileHashContext(parent, dest, nil)
			if e == nil && h == f.SHA256 {
				if progress != nil {
					progress(f.Size)
				}
				return dest, nil
			}
		}
		if parent.Err() != nil {
			return "", parent.Err()
		}
		if e = os.Remove(dest); e != nil {
			return "", e
		}
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	start := int64(0)
	if st, e := os.Lstat(part); e == nil {
		if !st.Mode().IsRegular() {
			return "", errors.New("Download cache contains an unsupported file")
		}
		if st.Size() <= f.Size {
			start = st.Size()
		} else {
			os.Remove(part)
		}
	}
	if start == f.Size {
		h, e := fileHashContext(ctx, part, nil)
		if e == nil && h == f.SHA256 {
			if e = os.Rename(part, dest); e == nil {
				if progress != nil {
					progress(f.Size)
				}
				return dest, nil
			}
		}
		os.Remove(part)
		start = 0
	}
	req, e := http.NewRequestWithContext(ctx, "GET", f.URL, nil)
	if e != nil {
		return "", e
	}
	req.Header.Set("User-Agent", "WILMA/"+wilmaVersion)
	req.Header.Set("Accept-Encoding", "identity")
	if start > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", start))
	}
	idle := time.AfterFunc(90*time.Second, cancel)
	defer idle.Stop()
	r, e := c.Do(req)
	if e != nil {
		if parent.Err() != nil {
			return "", parent.Err()
		}
		return "", errors.New("The download stopped. Retry to continue the partial download")
	}
	defer r.Body.Close()
	if r.StatusCode == 200 {
		start = 0
	} else if r.StatusCode == 206 {
		var a, b, total int64
		if _, e = fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &total); e != nil || a != start || b < start || b != f.Size-1 || total != f.Size {
			return "", errors.New("The server returned an invalid download range")
		}
	} else if r.StatusCode == 401 || r.StatusCode == 403 || r.StatusCode == 410 {
		return "", errSanctumURLExpired
	} else {
		return "", fmt.Errorf("The file server returned HTTP %d. Retry the download", r.StatusCode)
	}
	if r.ContentLength >= 0 && r.ContentLength != f.Size-start {
		return "", errors.New("The file size returned by the server does not match the release")
	}
	if r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity" {
		return "", errors.New("The server changed the download encoding")
	}
	out, e := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	defer out.Close()
	if e = out.Truncate(start); e != nil {
		return "", e
	}
	if _, e = out.Seek(start, io.SeekStart); e != nil {
		return "", e
	}
	done := start
	if progress != nil {
		progress(done)
	}
	buf := make([]byte, 128*1024)
	for {
		if e = ctx.Err(); e != nil {
			return "", e
		}
		n, er := r.Body.Read(buf)
		if n > 0 {
			idle.Reset(90 * time.Second)
			if done+int64(n) > f.Size {
				out.Close()
				os.Remove(part)
				return "", errors.New("The download exceeded its declared size")
			}
			if _, e = out.Write(buf[:n]); e != nil {
				return "", e
			}
			done += int64(n)
			if progress != nil {
				progress(done)
			}
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			if parent.Err() != nil {
				return "", parent.Err()
			}
			return "", errors.New("The download was interrupted. Retry to continue")
		}
	}
	// Network inactivity must not time out a large local fsync/checksum pass.
	idle.Stop()
	if e = ctx.Err(); e != nil {
		return "", e
	}
	if done != f.Size {
		return "", errors.New("The download ended early. Retry to continue")
	}
	if e = out.Sync(); e != nil {
		return "", e
	}
	if e = out.Close(); e != nil {
		return "", e
	}
	h, e := fileHashContext(ctx, part, nil)
	if e != nil {
		return "", e
	}
	if h != f.SHA256 {
		os.Remove(part)
		return "", errors.New("The download checksum did not match. Retry to download a fresh copy")
	}
	if e = ctx.Err(); e != nil {
		return "", e
	}
	if e = os.Rename(part, dest); e != nil {
		return "", e
	}
	return dest, nil
}
func sanctumManifestKey(m SanctumManifest) string {
	v := append([]SanctumFile{}, m.Files...)
	for n := range v {
		v[n].URL = ""
	}
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return m.Release + ":" + m.Version + ":" + hex.EncodeToString(h[:])
}

func sanctumFolderName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, s)
	s = strings.Trim(s, " .")
	if len(s) > 100 {
		s = s[:100]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	if validName(s) != nil {
		return "Wild Sanctum"
	}
	return s
}

// A batch may outlive its first CDN token. Refresh only from the same trusted
// release, and never mix changed payloads into an in-progress batch.
func refreshSanctumFile(ctx context.Context, c *http.Client, origin string, q SanctumRequest, original SanctumManifest, file SanctumFile) (SanctumFile, error) {
	current, err := fetchSanctumManifest(ctx, c, origin, q)
	if err != nil {
		return SanctumFile{}, err
	}
	if current.Kind != original.Kind || sanctumManifestKey(current) != sanctumManifestKey(original) {
		return SanctumFile{}, errors.New("This release changed during the download. Open its content page and choose the files again")
	}
	for _, candidate := range current.Files {
		if candidate.ID == file.ID {
			return candidate, nil
		}
	}
	return SanctumFile{}, errors.New("The selected file is no longer available")
}
