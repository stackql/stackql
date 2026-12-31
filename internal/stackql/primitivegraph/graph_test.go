package primitivegraph_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"gonum.org/v1/gonum/graph/simple"

	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/primitive"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
)

// fakePrimitive outputs its name and the messages of the inputs it had been
// given by the time it ran, eg "b[a[]]", so output reveals execution order.
type fakePrimitive struct {
	primitive.IPrimitive // nil: any method not overridden here is not expected

	name     string
	err      error
	writes   bool
	txnID    int
	alias    string
	incident map[int64]string // must be non-nil for a node with dependencies
}

func (p *fakePrimitive) IsReadOnly() bool { return !p.writes }
func (p *fakePrimitive) SetTxnID(id int)  { p.txnID = id }

func (p *fakePrimitive) SetInputAlias(alias string, id int64) error {
	p.alias = fmt.Sprintf("%s=%d", alias, id)
	return p.err
}

func (p *fakePrimitive) IncidentData(fromID int64, input internaldto.ExecutorOutput) error {
	p.incident[fromID] = input.GetMessages()[0]
	return nil
}

func (p *fakePrimitive) Execute(primitive.IPrimitiveCtx) internaldto.ExecutorOutput {
	message := fmt.Sprintf("%s%v", p.name, slices.Sorted(maps.Values(p.incident)))
	return internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{message}), p.err)
}

func TestExecuteFollowsDependencies(t *testing.T) {
	for _, limit := range []int{-1, 1} {
		// A graph that never completes fails here as a synctest deadlock.
		synctest.Test(t, func(t *testing.T) {
			holder := primitivegraph.NewPrimitiveGraphHolder(limit)
			nodes := map[string]primitivegraph.PrimitiveNode{}
			// Creation order opposes dependency order, so IDs cannot supply the ordering.
			for _, name := range []string{"e", "d", "c", "b", "a"} {
				nodes[name] = holder.CreatePrimitiveNode(&fakePrimitive{name: name, incident: map[int64]string{}})
			}
			for _, edge := range []string{"ab", "ac", "bd", "cd", "de"} {
				holder.NewDependency(nodes[edge[:1]], nodes[edge[1:]], 1.0)
			}
			graph := holder.GetPrimitiveGraph()
			require.NoError(t, graph.Optimise())
			for range 2 { // cached plans are executed repeatedly
				output := graph.Execute(nil)
				require.NoError(t, output.GetError())
				require.Equal(t, []string{"e[d[b[a[]] c[a[]]]]"}, output.GetMessages())
			}
		})
	}
}

func TestUpstreamErrorSurfaces(t *testing.T) {
	graph := primitivegraph.NewPrimitiveGraphHolder(-1).GetPrimitiveGraph()
	failing := &fakePrimitive{err: errors.New("b failed"), incident: map[int64]string{}}
	c := graph.CreatePrimitiveNode(&fakePrimitive{name: "c", incident: map[int64]string{}})
	b := graph.CreatePrimitiveNode(failing)
	a := graph.CreatePrimitiveNode(&fakePrimitive{name: "a"})
	graph.NewDependency(a, b, 1.0)
	graph.NewDependency(b, c, 1.0)
	require.NoError(t, graph.Optimise())
	// The final node succeeds, so the error cannot come from its output.
	require.ErrorIs(t, graph.Execute(nil).GetError(), failing.err)
	require.Equal(t, map[int64]string{a.ID(): "a[]"}, failing.incident)
}

func TestCycleIsRejected(t *testing.T) {
	graph := primitivegraph.NewPrimitiveGraphHolder(-1).GetPrimitiveGraph()
	a, b := graph.CreatePrimitiveNode(&fakePrimitive{}), graph.CreatePrimitiveNode(&fakePrimitive{})
	graph.NewDependency(a, b, 1.0)
	require.NoError(t, graph.Optimise())
	graph.NewDependency(b, a, 1.0)
	require.Error(t, graph.Optimise())
	_, err := graph.Sort()
	require.Error(t, err)
}

func TestForeignNodeIsRejected(t *testing.T) {
	graph := primitivegraph.NewPrimitiveGraphHolder(-1).GetPrimitiveGraph()
	graph.AddNode(simple.Node(0))
	require.True(t, graph.IsReadOnly(), "only primitive nodes can write")
	require.NoError(t, graph.Optimise())
	require.ErrorContains(t, graph.Execute(nil).GetError(), "unknown execution primitive type")
}

func TestGraphWideProperties(t *testing.T) {
	holder := primitivegraph.NewPrimitiveGraphHolder(-1)
	reader, writer := &fakePrimitive{}, &fakePrimitive{writes: true}
	holder.CreatePrimitiveNode(reader)
	require.True(t, holder.GetPrimitiveGraph().IsReadOnly())
	holder.CreatePrimitiveNode(writer)
	require.False(t, holder.GetPrimitiveGraph().IsReadOnly())
	require.Equal(t, 2, holder.GetPrimitiveGraph().Size())
	holder.SetTxnID(7)
	require.Equal(t, []int{7, 7}, []int{reader.txnID, writer.txnID})
	holder.SetContainsIndirect(true)
	require.True(t, holder.ContainsIndirect())
	require.False(t, holder.ContainsUserManagedRelation())
	holder.SetContainsUserManagedRelation(true)
	require.True(t, holder.ContainsUserManagedRelation())
	require.Error(t, holder.GetPrimitiveGraph().SetExecutor(nil))
	require.Same(t, holder.GetPrimitiveGraph().WithDebugName("a"), holder.GetPrimitiveGraph().WithDebugName("b"))
	require.NoError(t, holder.Blank())
	require.Zero(t, holder.GetPrimitiveGraph().Nodes().Len())
	require.False(t, holder.ContainsIndirect())
}

func TestExecutorOutputRegister(t *testing.T) {
	holder := primitivegraph.NewPrimitiveGraphHolder(-1)
	output := internaldto.NewEmptyExecutorOutput()
	_, err := holder.GetRequest("select")
	require.NoError(t, err)
	require.NoError(t, holder.SetExecutorOutput("select", output))
	got, ok := holder.GetExecutorOutput("select")
	require.True(t, ok)
	require.Same(t, output, got)
}

func TestPrimitiveNode(t *testing.T) {
	pr := &fakePrimitive{err: errors.New("alias failed")}
	node := primitivegraph.NewPrimitiveGraphHolder(-1).CreatePrimitiveNode(pr)
	require.ErrorIs(t, node.SetInputAlias("t1", 3), pr.err)
	require.Equal(t, "t1=3", pr.alias)
	node.SetError(pr.err)
	err, hasErr := node.GetError()
	require.True(t, hasErr)
	require.ErrorIs(t, err, pr.err)
}

// slowPrimitive runs for a fixed span of fake time and records how many
// executions overlapped, so admission bounds are observable.
type slowPrimitive struct {
	primitive.IPrimitive

	span    time.Duration
	mu      *sync.Mutex
	running *int
	peak    *int
	fail    *atomic.Bool
}

func (p *slowPrimitive) IncidentData(int64, internaldto.ExecutorOutput) error { return nil }

func (p *slowPrimitive) Execute(primitive.IPrimitiveCtx) internaldto.ExecutorOutput {
	p.mu.Lock()
	*p.running++
	*p.peak = max(*p.peak, *p.running)
	p.mu.Unlock()
	time.Sleep(p.span)
	p.mu.Lock()
	*p.running--
	p.mu.Unlock()
	var err error
	if p.fail != nil && p.fail.Load() {
		err = errors.New("transient failure")
	}
	return internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{"ok"}), err)
}

// fanIn builds width independent slow nodes feeding one sink.
func fanIn(limit, width int, fail *atomic.Bool) (primitivegraph.PrimitiveGraph, *int) {
	var mu sync.Mutex
	running, peak := 0, 0
	holder := primitivegraph.NewPrimitiveGraphHolder(limit)
	sink := &slowPrimitive{span: time.Second, mu: &mu, running: &running, peak: &peak}
	sinkNode := holder.CreatePrimitiveNode(sink)
	for i := range width {
		source := &slowPrimitive{span: time.Second, mu: &mu, running: &running, peak: &peak}
		if i == 0 {
			source.fail = fail
		}
		holder.NewDependency(holder.CreatePrimitiveNode(source), sinkNode, 1.0)
	}
	return holder.GetPrimitiveGraph(), &peak
}

func TestExecuteBoundsConcurrencyAndAppliesBackpressure(t *testing.T) {
	for _, tc := range []struct {
		limit, width, peak int
		elapsed            time.Duration
	}{
		{limit: -1, width: 6, peak: 6, elapsed: 2 * time.Second},
		{limit: 2, width: 6, peak: 2, elapsed: 4 * time.Second},
		{limit: 1, width: 3, peak: 1, elapsed: 4 * time.Second},
	} {
		synctest.Test(t, func(t *testing.T) {
			graph, peak := fanIn(tc.limit, tc.width, nil)
			require.NoError(t, graph.Optimise())
			start := time.Now()
			require.NoError(t, graph.Execute(nil).GetError())
			// Fake time makes admission waves exact: ceil(width/limit) source
			// waves followed by the sink.
			require.Equal(t, tc.elapsed, time.Since(start), "limit %d", tc.limit)
			require.Equal(t, tc.peak, *peak, "limit %d", tc.limit)
		})
	}
}

func TestReexecutionAfterFailureDoesNotReplayStaleError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var fail atomic.Bool
		fail.Store(true)
		graph, _ := fanIn(2, 3, &fail)
		require.NoError(t, graph.Optimise())
		require.Error(t, graph.Execute(nil).GetError())
		// Cached plans are re-executed; a recovered dependency must succeed.
		fail.Store(false)
		require.NoError(t, graph.Execute(nil).GetError())
	})
}
