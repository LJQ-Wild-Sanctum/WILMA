package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// A check is descriptive only. Reuse the same direct-link reader and byte
// comparison as the dedicated tools. Do not retain any write approvals.
type libraryHealth struct {
	Generation    string
	Links         wsLinks
	Pairs         []wsPair
	FolderWarning string
}

// A folder change or rescan invalidates both halves of a report. A failure
// to inspect one folder must never turn into "no duplicates found".
func (s *Studio) checkLibrary(ctx context.Context, snap snapshot, generation string, show wsProgress) (libraryHealth, error) {
	validate := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if generation == "" || snap.at != generation || snap.root == "" ||
			s.scan.Running || s.scan.Cancelled || s.scan.At != snap.at ||
			snap.root != s.config.Library || snap.media != s.config.Media ||
			s.scanLibrary != snap.root || s.scanMedia != snap.media {
			return errors.New("Library changed. Refresh and check it again")
		}
		return nil
	}
	if e := validate(); e != nil {
		return libraryHealth{}, e
	}
	if st, e := os.Lstat(snap.root); e != nil || !st.IsDir() || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return libraryHealth{}, errors.New("Cannot read the game folder. Reconnect it and refresh")
	}
	show("Checking saves")
	links, e := wsLinkCache(ctx, snap, show, false)
	if e != nil {
		return libraryHealth{}, e
	}
	if e = validate(); e != nil {
		return libraryHealth{}, e
	}
	result := libraryHealth{Generation: generation, Links: links, Pairs: []wsPair{}}
	show("Comparing asset folders")
	_, e = os.Lstat(filepath.Join(snap.root, "CustomAssets"))
	if os.IsNotExist(e) {
		for _, x := range snap.items {
			if x.Kind == "assets" {
				return libraryHealth{}, errors.New("The asset folder has moved. Refresh the library first")
			}
		}
	} else {
		pairs, err := wsDuplicates(ctx, snap.root, show)
		if err != nil {
			result.Pairs = nil
			result.FolderWarning = err.Error()
		} else {
			result.Pairs = pairs
		}
	}
	if e := validate(); e != nil {
		return libraryHealth{}, e
	}
	s.rememberLinks(snap, links)
	return result, nil
}
