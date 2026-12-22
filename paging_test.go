package main

import (
	"context"
	"fmt"
	"testing"
)

func TestDownloadsPagingHasNoOneThousandCardCap(t *testing.T) {
	s := inboxFixture(t)
	folder := t.TempDir()
	for n := 0; n < 1505; n++ {
		incomingPNG(t, folder, fmt.Sprintf("Page %04d.png", n), 1, 1)
	}
	if err := s.setInboxFolder(folder, false); err != nil {
		t.Fatal(err)
	}
	first, err := s.inboxList(context.Background(), "downloads", "", "", 0, 1200)
	if err != nil || len(first.Items) != 1200 || first.Limit != 1200 || first.Matched != 1505 {
		t.Fatal("requested page was reduced", len(first.Items), first.Limit, first.Matched, err)
	}
	last, err := s.inboxList(context.Background(), "downloads", "", "", 1200, 1200)
	if err != nil || len(last.Items) != 305 {
		t.Fatal("last page was incomplete", len(last.Items), err)
	}
	seen := map[string]bool{}
	for _, item := range append(first.Items, last.Items...) {
		if seen[item.ID] {
			t.Fatal("file appeared on both pages", item.Path)
		}
		seen[item.ID] = true
	}
	if len(seen) != 1505 {
		t.Fatal("files were omitted")
	}
	all, err := s.inboxList(context.Background(), "downloads", "", "", 0, 1000000)
	if err != nil || len(all.Items) != 1505 || all.Limit != 1000000 {
		t.Fatal("large page request was capped", len(all.Items), all.Limit, err)
	}
	// Even an enormous direct API value must not overflow slice arithmetic.
	end, err := s.inboxList(context.Background(), "downloads", "", "", 1200, int(^uint(0)>>1))
	if err != nil || len(end.Items) != 305 {
		t.Fatal("large page arithmetic failed", len(end.Items), err)
	}
}
