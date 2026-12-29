package vault

import (
	"context"
	"time"

	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/vaultbundle"
)

// Rederive runs change, which rewrites values a work's own text decides, and
// keeps the work in step with every target it was in step with. Without this
// the new values would read as an edit made here, go up from every device and
// turn into a conflict with a real edit made on another one.
func Rederive(ctx context.Context, st *store.Store, home, projectID string, now time.Time, change func() error) error {
	linked, err := linkedTargets(ctx, st, projectID)
	if err != nil {
		return err
	}
	if len(linked) == 0 {
		return change()
	}
	selection, err := getSelection(ctx, st.DB())
	if err != nil {
		return err
	}
	hash := func() (string, error) {
		bundle, err := vaultbundle.Export(ctx, st.DB(), home, projectID, now, selection.Omit)
		if err != nil {
			return "", err
		}
		return bundle.Manifest.ContentHash(), nil
	}
	before, err := hash()
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	inStep := map[string]Link{}
	for target, link := range linked {
		if link.LastHash == before {
			inStep[target] = link
		}
	}
	if len(inStep) == 0 {
		return nil
	}
	after, err := hash()
	if err != nil {
		return err
	}
	for target, link := range inStep {
		link.LastHash = after
		if err := putLink(ctx, st.DB(), target, link); err != nil {
			return err
		}
	}
	return nil
}

func linkedTargets(ctx context.Context, st *store.Store, projectID string) (map[string]Link, error) {
	out := map[string]Link{}
	for _, target := range []string{TargetWorks, TargetFolder, TargetGit} {
		link, ok, err := getLink(ctx, st.DB(), target, projectID)
		if err != nil {
			return nil, err
		}
		if ok {
			out[target] = link
		}
	}
	return out, nil
}
