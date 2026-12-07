package intrinsic //nolint:testpackage // Exercise the private branch scheduler without provider I/O.

import (
	"context"
	"testing"
	"testing/synctest"
)

func TestUnionBranchBudgetSharedAcrossQueries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := newUnionBranchBudget(2)
		started := make(chan struct{}, 6)
		release := make(chan struct{})
		finished := make(chan error, 2)
		for range 2 {
			go func() {
				finished <- budget.run(t.Context(), 3, func(context.Context, int) error {
					started <- struct{}{}
					<-release
					return nil
				})
			}()
		}
		synctest.Wait()
		active := len(started)
		close(release)
		for range 2 {
			if err := <-finished; err != nil {
				t.Fatal(err)
			}
		}
		if active != 2 || len(started) != 6 {
			t.Fatalf("started %d branches before release and %d total, want 2 and 6", active, len(started))
		}
	})
}
