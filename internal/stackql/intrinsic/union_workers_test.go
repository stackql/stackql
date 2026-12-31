package intrinsic //nolint:testpackage // Exercise the private branch scheduler without provider I/O.

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/stackql/stackql/internal/stackql/iqlerror"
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

func TestUnionBranchPanicFailsQueryAndReleasesSlot(t *testing.T) {
	budget := newUnionBranchBudget(1)
	err := budget.run(t.Context(), 2, func(_ context.Context, i int) error {
		if i == 0 {
			panic("branch failure")
		}
		return nil
	})
	if !errors.Is(err, iqlerror.ErrInternal) {
		t.Fatalf("err = %v, want the contained internal error", err)
	}
	if err = budget.run(t.Context(), 1, func(context.Context, int) error { return nil }); err != nil {
		t.Fatalf("next union failed, so the panicking branch kept its slot: %v", err)
	}
}
