package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (w *Sanctum) startReceiver() error {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return e
	}
	w.endpoint = sanctumEndpoint{"http://" + ln.Addr().String() + "/activate", uid()}
	w.ipc = &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Host != ln.Addr().String() || r.Method != "POST" || (r.URL.Path != "/activate" && r.URL.Path != "/capabilities") || r.Header.Get("Origin") != "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+w.endpoint.Secret)) != 1 {
			http.Error(out, "Not authorised", 403)
			return
		}
		if r.URL.Path == "/capabilities" {
			out.Header().Set("Content-Type", "application/json")
			json.NewEncoder(out).Encode(map[string]any{"version": wilmaVersion, "collections": true, "exactSelections": true})
			return
		}
		var q struct {
			URI string `json:"uri"`
		}
		d := json.NewDecoder(http.MaxBytesReader(out, r.Body, 4096))
		d.DisallowUnknownFields()
		if e := d.Decode(&q); e != nil {
			http.Error(out, "Invalid activation", 400)
			return
		}
		if q.URI == "" {
			showSanctumFull("")
			out.Write([]byte("Ready"))
			return
		}
		req, e := parseSanctumURI(q.URI)
		if e == nil {
			e = w.offer(req)
		}
		if e != nil {
			http.Error(out, e.Error(), 400)
			return
		}
		showSanctumQuick()
		out.Write([]byte("Accepted"))
	})}
	if e = atomicJSON(filepath.Join(w.s.dir, "sanctum-endpoint.json"), w.endpoint); e != nil {
		ln.Close()
		return e
	}
	go w.ipc.Serve(ln)
	return nil
}
func forwardSanctum(dir, raw string) error {
	var ep sanctumEndpoint
	for n := 0; n < 40; n++ {
		b, e := os.ReadFile(filepath.Join(dir, "sanctum-endpoint.json"))
		if e == nil && json.Unmarshal(b, &ep) == nil && ep.Secret != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	u, e := url.Parse(ep.URL)
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "/activate" || u.User != nil {
		return errors.New("Close the older WILMA copy, then open this version once to enable website links")
	}
	b, _ := json.Marshal(map[string]string{"uri": raw})
	req, e := http.NewRequest("POST", ep.URL, strings.NewReader(string(b)))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+ep.Secret)
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Verify the live receiver before sending a ticket to it. Old endpoint files
	// alone are not capability evidence, and old copies cannot safely be killed.
	probe, e := http.NewRequest("POST", strings.TrimSuffix(ep.URL, "/activate")+"/capabilities", nil)
	if e != nil {
		return e
	}
	probe.Header.Set("Authorization", "Bearer "+ep.Secret)
	reply, e := c.Do(probe)
	if e != nil {
		return errors.New("The running WILMA copy did not respond. Finish its work, close it and reopen the new WILMA")
	}
	var capabilities struct {
		Version         string `json:"version"`
		Collections     bool   `json:"collections"`
		ExactSelections bool   `json:"exactSelections"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(reply.Body, 4096)).Decode(&capabilities)
	reply.Body.Close()
	if reply.StatusCode != 200 || decodeErr != nil || (capabilities.Version != wilmaVersion && !newerManagedVersion(capabilities.Version, wilmaVersion)) || !capabilities.Collections || !capabilities.ExactSelections {
		return errors.New("An older or incompatible WILMA copy is still running. Finish or cancel its active work, close its window, then open the new WILMA once. No download was sent to the old copy")
	}
	r, e := c.Do(req)
	if e != nil {
		return errors.New("The running WILMA copy did not respond. Close it and open this version again")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 1024))
		return fmt.Errorf("WILMA could not accept this request: %s", strings.TrimSpace(string(data)))
	}
	return nil
}
func (w *Sanctum) routes(mux *http.ServeMux) {
	mux.HandleFunc("/api/sanctum/state", func(out http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(out, "GET required", 405)
			return
		}
		reply(out, w.snapshot(), nil)
	})
	mux.HandleFunc("/api/sanctum/action", func(out http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(out, "POST required", 405)
			return
		}
		var q struct {
			Action  string `json:"action"`
			ID      string `json:"id"`
			Path    string `json:"path"`
			Quick   bool   `json:"quick"`
			Enabled bool   `json:"enabled"`
			MediaID string `json:"mediaID"`
		}
		if e := json.NewDecoder(http.MaxBytesReader(out, r.Body, 8192)).Decode(&q); e != nil {
			reply(out, nil, e)
			return
		}
		var e error
		w.mu.Lock()
		id := ""
		if w.current != nil {
			id = w.current.ID
		}
		p := w.prefs
		active := w.current != nil && sanctumActivePhase(w.current.Phase)
		w.mu.Unlock()
		if active && q.Action != "cancel" && q.Action != "collection-cancel" && q.Action != "open-page" && q.Action != "open-site" && q.Action != "quick" && q.Action != "full" {
			reply(out, nil, errors.New("Finish or cancel the current website installation first"))
			return
		}
		switch q.Action {
		case "collection-confirm":
			e = w.confirmCollection()
		case "collection-cancel":
			e = w.cancelCollection()
		case "enable":
			e = registerSanctumProtocol()
			if e == nil {
				p.Enabled = true
				p.Quick = q.Quick
				e = w.setPreferences(p)
			}
		case "preferences":
			p.Enabled = q.Enabled
			p.Quick = q.Quick
			p.MediaID = q.MediaID
			e = w.setPreferences(p)
		case "disable":
			e = unregisterSanctumProtocol()
			if e == nil {
				p.Enabled = false
				e = w.setPreferences(p)
			}
		case "connect-game", "connect-media":
			if e = w.s.mutationAllowed("connect"); e != nil {
				break
			}
			w.s.cancelScan()
			path := q.Path
			if path == "" {
				path, e = pickFolder()
			}
			if e != nil {
				break
			}
			if path == "" {
				reply(out, map[string]bool{"ok": true, "cancelled": true}, nil)
				return
			}
			kind := "library"
			if q.Action == "connect-media" {
				kind = "media"
			}
			e = w.s.connect(kind, path)
			if e == nil && kind == "media" {
				w.s.mu.Lock()
				for _, l := range w.s.config.MediaLibraries {
					if l.Path == w.s.config.Media {
						p.MediaID = l.ID
					}
				}
				w.s.mu.Unlock()
				e = w.setPreferences(p)
			}
		case "install":
			e = w.commit(id)
		case "update":
			w.mu.Lock()
			valid := w.current != nil && w.current.Phase == "update-review"
			w.mu.Unlock()
			if !valid {
				e = errors.New("Choose an update that is ready to review")
			} else {
				e = w.planGame(id, true, true)
			}
		case "retry":
			e = w.retry()
		case "cancel":
			w.mu.Lock()
			worker := ""
			if w.current != nil {
				w.current.cancelWanted = true
				worker = w.current.worker
			}
			phase := ""
			if w.current != nil {
				phase = w.current.Phase
			}
			w.mu.Unlock()
			if worker != "" && sanctumActivePhase(phase) {
				_, e = w.s.getJob(worker, true)
			} else if id != "" {
				w.failPhase(id, "cancelled", "Installation cancelled. Your existing content is unchanged.")
			}
		case "undo":
			e = w.undoCurrent()
		case "history":
			e = w.selectHistory(q.ID)
		case "reveal":
			w.mu.Lock()
			path := ""
			if w.current != nil && len(w.current.Paths) > 0 {
				path = w.current.Paths[0]
			}
			w.mu.Unlock()
			if path == "" {
				e = errors.New("There is no installed file to show yet")
			} else {
				e = reveal(path)
			}
		case "open-page":
			w.mu.Lock()
			page := ""
			if w.current != nil {
				page = w.current.Page
			}
			w.mu.Unlock()
			if page == "" {
				page = w.origin
			}
			e = openExternalURL(page)
		case "open-site":
			e = openExternalURL(w.origin)
		case "quick":
			showSanctumQuick()
		case "full":
			showSanctumFull(q.ID)
		default:
			e = errors.New("Unknown website action")
		}
		reply(out, map[string]bool{"ok": e == nil}, e)
	})
}
