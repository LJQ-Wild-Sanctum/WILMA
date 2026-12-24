package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadsPageAllAndCustom(t *testing.T) {
	s := inboxFixture(t)
	dir := t.TempDir()
	for i := 0; i < 561; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("Batch-%03d.zip", i)), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.setInboxFolder(dir, false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ offset, limit, want int }{{0, 0, 561}, {0, 520, 520}, {520, 520, 41}, {0, 10000000, 561}, {560, 0, 1}, {561, 520, 0}} {
		b, err := s.inboxList(context.Background(), "downloads", "all", "", c.offset, c.limit)
		if err != nil || len(b.Items) != c.want || b.Matched != 561 {
			t.Fatalf("offset %d limit %d: %d / %d, %v", c.offset, c.limit, len(b.Items), b.Matched, err)
		}
	}
}
