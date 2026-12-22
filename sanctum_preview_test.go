package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Optional local inspection harness. It uses only temporary libraries and the
// real app UI/installer, and is never compiled into a Windows release.
func TestSanctumLocalPreview(t *testing.T) {
	if os.Getenv("WL_QA_PREVIEW") != "1" {
		t.Skip("local visual inspection only")
	}
	s := fixture(t)
	image := incomingPNG(t, t.TempDir(), "preview.png", 160, 100)
	pngBytes, _ := os.ReadFile(image)
	put(t, s.config.Library, "Collections/Characters/Hero.PNG", pngBytes)
	put(t, s.config.Library, "MySaves/Showroom/Projects/Checkpoint.png", pngBytes)
	put(t, s.config.Media, "Example artwork.png", pngBytes)
	s.doScan(s.config)
	b, _ := os.ReadFile(packageFixture(t, "Website Preview", "", "preview mesh"))
	w, _ := sanctumSite(t, s, "game", "Preview.wlsave", b)
	if e := w.setPreferences(SanctumPreferences{Enabled: true, Quick: false}); e != nil {
		t.Fatal(e)
	}
	requestSanctum(t, w, "game")
	appURL, app, e := s.serve()
	if e != nil {
		t.Fatal(e)
	}
	defer app.Close()
	base, _ := url.Parse(appURL)
	appToken := base.RawQuery
	appSession := base.Query().Get("token")
	base.RawQuery = ""
	proxy := httputil.NewSingleHostReverseProxy(base)
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		r.Host = base.Host
		if strings.HasPrefix(r.Header.Get("Origin"), "http://127.0.0.1:") {
			r.Header.Set("Origin", base.Scheme+"://"+base.Host)
		}
		if r.URL.Path == "/" && r.URL.RawQuery == "" {
			cookie, err := r.Cookie("wl-session")
			if err != nil || cookie.Value != appSession {
				r.URL.RawQuery = appToken
			}
		}
	}
	port := os.Getenv("WL_QA_PREVIEW_PORT")
	if port == "" {
		port = "4173"
	}
	listener, e := net.Listen("tcp", "127.0.0.1:"+port)
	if e != nil {
		t.Fatal(e)
	}
	server := &http.Server{Handler: proxy, ReadHeaderTimeout: 5 * time.Second}
	defer server.Close()
	entry := "http://127.0.0.1:" + port + strings.TrimPrefix(appURL, base.Scheme+"://"+base.Host)
	infoPath := os.Getenv("WL_QA_PREVIEW_INFO")
	if infoPath == "" {
		infoPath = filepath.Join(os.TempDir(), "wilma-preview-url.txt")
	}
	if e = os.WriteFile(infoPath, []byte(entry), 0600); e != nil {
		t.Fatal(e)
	}
	fmt.Println("WILMA local preview:", entry)
	go server.Serve(listener)
	select {}
}
