package querysubmit //nolint:testpackage // tests unexported basicQuerySubmitter

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/plan"
	"github.com/stackql/stackql/internal/stackql/primitive"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
	"github.com/stackql/stackql/internal/stackql/typing"
	"github.com/stackql/stackql/internal/stackql/util"
)

type stubCancelHandlerCtx struct {
	handler.HandlerContext
	ctx context.Context
}

func (s *stubCancelHandlerCtx) GetOutfile() io.Writer                { return io.Discard }
func (s *stubCancelHandlerCtx) GetOutErrFile() io.Writer             { return io.Discard }
func (s *stubCancelHandlerCtx) GetExecutionContext() context.Context { return s.ctx }

type stubCancelPlan struct {
	plan.Plan
	holder primitivegraph.PrimitiveGraphHolder
}

func (s *stubCancelPlan) GetInstructions() primitivegraph.PrimitiveGraphHolder { return s.holder }

type stubCancelGraphHolder struct {
	primitivegraph.PrimitiveGraphHolder
	graph primitivegraph.PrimitiveGraph
}

func (s *stubCancelGraphHolder) GetPrimitiveGraph() primitivegraph.PrimitiveGraph { return s.graph }

type stubCancelGraph struct {
	primitivegraph.PrimitiveGraph
	output internaldto.ExecutorOutput
}

func (s *stubCancelGraph) Execute(primitive.IPrimitiveCtx) internaldto.ExecutorOutput {
	return s.output
}

func TestSubmitQueryCancelledContextDoesNotDoubleClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	typCfg, err := typing.NewTypingConfig("sqlite3")
	if err != nil {
		t.Fatalf("GetTypingConfig failed: %v", err)
	}

	prepared := util.PrepareResultSet(internaldto.PrepareResultSetDTO{
		RowMap:      map[string]map[string]interface{}{"0": {"MethodName": "describe"}},
		ColumnOrder: []string{"MethodName"},
		TypCfg:      typCfg,
	})

	qs := &basicQuerySubmitter{
		handlerCtx: &stubCancelHandlerCtx{ctx: ctx},
		queryPlan: &stubCancelPlan{
			holder: &stubCancelGraphHolder{
				graph: &stubCancelGraph{output: prepared},
			},
		},
	}

	out := qs.SubmitQuery()
	if !errors.Is(out.GetError(), context.Canceled) {
		t.Fatalf("expected context.Canceled error, got: %v", out.GetError())
	}
}
