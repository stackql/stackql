package intrinsic

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/stackql/internal/stackql/iqlerror"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/semaphore"
)

type unionBranchKey struct{}

type unionBranchBudget struct {
	limit int
	slots *semaphore.Weighted
}

//nolint:gochecknoglobals // All sessions in the process share the union branch budget.
var unionBudget = newUnionBranchBudget(dto.DefaultUnionConcurrencyLimit)

func newUnionBranchBudget(limit int) *unionBranchBudget {
	return &unionBranchBudget{limit: limit, slots: semaphore.NewWeighted(int64(limit))}
}

// ConfigureUnionConcurrency sets the process-wide branch budget during startup.
func ConfigureUnionConcurrency(limit int) error {
	if limit < 1 {
		return fmt.Errorf("must be a positive integer")
	}
	unionBudget = newUnionBranchBudget(limit)
	return nil
}

func runUnionBranches(ctx context.Context, count int, run func(context.Context, int) error) error {
	if ctx.Value(unionBranchKey{}) != nil {
		// A nested union uses its enclosing branch's slot. Waiting for another
		// slot here could deadlock if all outer branches descend into unions.
		for i := range count {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := run(ctx, i); err != nil {
				return err
			}
		}
		return nil
	}
	return unionBudget.run(ctx, count, run)
}

func (budget *unionBranchBudget) run(ctx context.Context, count int, run func(context.Context, int) error) error {
	group, workCtx := errgroup.WithContext(ctx)
	branchCtx := context.WithValue(workCtx, unionBranchKey{}, true)
	var next atomic.Int64
	for range min(count, budget.limit) {
		group.Go(func() error {
			for {
				i := int(next.Add(1) - 1)
				if i >= count {
					return nil
				}
				if acquireErr := budget.slots.Acquire(workCtx, 1); acquireErr != nil {
					return acquireErr
				}
				runErr := runBranch(branchCtx, i, run)
				budget.slots.Release(1)
				if runErr != nil {
					return runErr
				}
			}
		})
	}
	return group.Wait()
}

// runBranch contains a branch panic to its own error so the worker releases
// its slot and the union fails instead of the process.
func runBranch(ctx context.Context, i int, run func(context.Context, int) error) error {
	var err error
	func() {
		defer iqlerror.RecoverAsError(&err, "union branch")
		err = run(ctx, i)
	}()
	return err
}

type streamingUnionRows struct {
	cancel  context.CancelFunc
	ready   chan omnisdk.Row
	done    chan struct{}
	current omnisdk.Row
	err     error
}

func openStreamingUnion(ctx context.Context, names [][]string, opens []derivedOpener) omnisdk.Rows {
	ctx, cancel := context.WithCancel(ctx)
	result := &streamingUnionRows{cancel: cancel, ready: make(chan omnisdk.Row), done: make(chan struct{})}
	go func() {
		defer close(result.ready)
		defer close(result.done)
		defer cancel()
		defer iqlerror.RecoverAsError(&result.err, "streaming union")
		result.err = runUnionBranches(ctx, len(opens), func(branchCtx context.Context, i int) (err error) {
			rows, err := opens[i](branchCtx, nil)
			if err != nil {
				return err
			}
			defer func() {
				if closeErr := rows.Close(); err == nil {
					err = closeErr
				}
			}()
			for rows.Next() {
				source := rows.Row()
				row := make(omnisdk.Row, len(names[0]))
				for j, name := range names[0] {
					row[name] = source[names[i][j]]
				}
				select {
				case result.ready <- row:
				case <-branchCtx.Done():
					return branchCtx.Err()
				}
			}
			return rows.Err()
		})
	}()
	return result
}

func (r *streamingUnionRows) Next() bool {
	var ok bool
	r.current, ok = <-r.ready
	return ok
}
func (r *streamingUnionRows) Row() omnisdk.Row { return r.current }
func (r *streamingUnionRows) Err() error {
	select {
	case <-r.done:
		return r.err
	default:
		return nil
	}
}
func (r *streamingUnionRows) Close() error {
	r.cancel()
	<-r.done
	return nil
}
