package main

import (
	"os"
	"testing"
	"time"
)

// Disposable local browser inspection, excluded from Windows app builds.
func TestCollectionLocalPreview(t *testing.T) {
	info := os.Getenv("WL_COLLECTION_PREVIEW_INFO")
	if info == "" {
		t.Skip("local rendered UI inspection only")
	}
	s := fixture(t)
	w, _ := collectionSite(t, s)
	url, server, err := s.serve()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if err = w.offer(SanctumRequest{Release: "collection-one", Action: "install", Ticket: "root-secret"}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(info, []byte(url), 0600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		if _, err = os.Stat(info + ".stop"); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("local browser inspection timed out")
}
