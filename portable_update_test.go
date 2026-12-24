package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRC3PublicChecks(t *testing.T) {
	for v, want := range map[string]bool{"1.4.2": false, "1.99.99": false, "2.0.0": false, "2.0.1": true, "2.3.0-rc": false, "2.0.4/": false} {
		if eligiblePublic(v) != want {
			t.Fatalf("incorrect update for %s", v)
		}
	}
	d := t.TempDir()
	m := updateManifest{Version: "2.0.1", SHA: fmt.Sprintf("%x", sha256.Sum256([]byte("abcd"))), Bytes: 4}
	for _, bad := range []string{"abc", "abcde", "wxyz"} {
		if _, e := verifiedDownload(d, m, strings.NewReader(bad)); e == nil {
			t.Fatal("accepted corrupt update")
		}
	}
	if files, _ := os.ReadDir(filepath.Join(d, "Updates")); len(files) != 0 {
		t.Fatal("failed download retained")
	}
	p, e := verifiedDownload(d, m, strings.NewReader("abcd"))
	if e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(p); e != nil || string(b) != "abcd" {
		t.Fatal("wrong package")
	}
}
