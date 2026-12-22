//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
)

func removeReviewedDeletion(ctx context.Context, st Step, identity os.FileInfo) error {
	hash, current, err := deletionStepSnapshot(ctx, st, st.Dest, nil)
	if err != nil {
		return err
	}
	if !os.SameFile(current, identity) || hash != st.Hash {
		return errors.New("A staged file changed or was replaced. Remaining files were retained")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Remove(st.Dest)
}
