package engineapp

import (
	"context"
	"fmt"
	"os"

	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/store"
)

// recountLinkedNames puts right the counts stored before linked names were
// counted. Once done it finds nothing to change. A work that fails is left for
// the next start.
func recountLinkedNames(ctx context.Context, st *store.Store, home string, clock func() int64, projects *project.Repo) {
	ids, err := projects.StaleLinkedNameWorks(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "linked name recount: %v\n", err)
		return
	}
	for _, id := range ids {
		if err := rederiveWork(ctx, st, home, id, clock(), func() error {
			return projects.RecountLinkedNames(ctx, id)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "linked name recount: %v\n", err)
		}
	}
}
