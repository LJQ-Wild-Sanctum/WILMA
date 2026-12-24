package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestViewPrefsAreProfileScopedAndAllowlisted(t *testing.T) {
	dir := t.TempDir()
	request := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		w := httptest.NewRecorder()
		s := &Studio{dir: dir}
		s.viewPrefs(w, httptest.NewRequest(method, "/api/view-prefs", strings.NewReader(body)))
		return w
	}
	for _, v := range []string{
		`{"wl-intake-added-view":"cards"}`,
		`{"wl-intake-added-density":"large"}`,
		`{"wl-intake-downloads-size":"all"}`,
		`{"wl-intake-added-size":"123456789"}`,
		`{"wl-folder-size":"small"}`,
	} {
		if w := request(v); w.Code != 200 {
			t.Fatalf("%s: %s", v, w.Body.String())
		}
	}
	for _, v := range []string{
		`{"wl-job":"anything"}`, `{"wl-intake-added-size":"0"}`, `{"wl-intake-added-size":"-1"}`,
		`{"wl-folder-size":"any"}`, `{"wl-intake-downloads-size":"9007199254740992"}`,
		`{"wl-folder-size":"large","wl-intake-added-size":"100"}`,
	} {
		if w := request(v); w.Code != 400 {
			t.Fatalf("unexpected success %s", v)
		}
	}
	var values map[string]string
	if w := request(""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &values) != nil || len(values) != 5 || values["wl-intake-added-size"] != "123456789" || values["wl-folder-size"] != "small" || values["wl-intake-downloads-size"] != "all" {
		t.Fatalf("preferences did not survive restart: %s", w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); !os.IsNotExist(err) {
		t.Fatal("view preferences changed game settings")
	}
}
