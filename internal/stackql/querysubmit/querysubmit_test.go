package querysubmit //nolint:testpackage // tests unexported basicQuerySubmitter state

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql-labs/omnisdk/public/principal"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"

	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/acid/binlog"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/plan"
	"github.com/stackql/stackql/internal/stackql/primitive"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
)

// fakeHandlerCtx implements only the handler.HandlerContext methods used by the query submitter
// (and by the access check at the start of plan building).
type fakeHandlerCtx struct {
	handler.HandlerContext
	query   string
	ctx     context.Context
	manager *fakeAccessManager
	caller  authorization.Session
}

func (f *fakeHandlerCtx) GetOutfile() io.Writer                    { return io.Discard }
func (f *fakeHandlerCtx) GetOutErrFile() io.Writer                 { return io.Discard }
func (f *fakeHandlerCtx) GetQuery() string                         { return f.query }
func (f *fakeHandlerCtx) GetExecutionContext() context.Context     { return f.ctx }
func (f *fakeHandlerCtx) SetExecutionContext(ctx context.Context)  { f.ctx = ctx }
func (f *fakeHandlerCtx) SetCaller(caller authorization.Session)   { f.caller = caller }
func (f *fakeHandlerCtx) GetCaller() authorization.Session         { return nil }
func (f *fakeHandlerCtx) callerSet() bool                          { return f.caller != nil }
func (f *fakeHandlerCtx) contextReplaced(ctx context.Context) bool { return f.ctx == ctx }

func (f *fakeHandlerCtx) GetAccessManager() accessmanagement.Manager {
	if f.manager == nil {
		return nil
	}
	return f.manager
}

// fakeAccessManager hands out a fixed caller and counts cancellations.
type fakeAccessManager struct {
	accessmanagement.Manager
	caller      authorization.Session
	ctx         context.Context
	err         error
	cancelCalls int
}

func (m *fakeAccessManager) Establish(context.Context) (
	authorization.Session, context.Context, context.CancelFunc, error,
) {
	if m.err != nil {
		return nil, nil, nil, m.err
	}
	return m.caller, m.ctx, func() { m.cancelCalls++ }, nil
}

type fakeSession struct {
	p principal.Principal
}

func (s fakeSession) Principal() principal.Principal              { return s.p }
func (s fakeSession) Context(ctx context.Context) context.Context { return ctx }

func newReaderSession(t *testing.T) authorization.Session {
	t.Helper()
	p, err := principal.NewPrincipal("reader", []string{"readers"}, nil)
	if err != nil {
		t.Fatalf("NewPrincipal() error = %v", err)
	}
	return fakeSession{p: p}
}

type fakePlan struct {
	plan.Plan
	statement sqlparser.Statement
	readOnly  bool
	redoLog   binlog.LogEntry
	undoLog   binlog.LogEntry
	holder    primitivegraph.PrimitiveGraphHolder
}

func (p *fakePlan) GetStatement() (sqlparser.Statement, bool) {
	return p.statement, p.statement != nil
}
func (p *fakePlan) IsReadOnly() bool                                     { return p.readOnly }
func (p *fakePlan) GetRedoLog() (binlog.LogEntry, bool)                  { return p.redoLog, p.redoLog != nil }
func (p *fakePlan) GetUndoLog() (binlog.LogEntry, bool)                  { return p.undoLog, p.undoLog != nil }
func (p *fakePlan) GetInstructions() primitivegraph.PrimitiveGraphHolder { return p.holder }

type fakeGraphHolder struct {
	primitivegraph.PrimitiveGraphHolder
	graph primitivegraph.PrimitiveGraph
}

func (h *fakeGraphHolder) GetPrimitiveGraph() primitivegraph.PrimitiveGraph { return h.graph }

type fakeGraph struct {
	primitivegraph.PrimitiveGraph
	output internaldto.ExecutorOutput
}

func (g *fakeGraph) Execute(primitive.IPrimitiveCtx) internaldto.ExecutorOutput { return g.output }

// fakeStream yields io.EOF on every read and counts calls to Close.
type fakeStream struct {
	closeCalls int
}

func (s *fakeStream) GetColumns() []sqldata.ISQLColumn  { return nil }
func (s *fakeStream) Read() (sqldata.ISQLResult, error) { return nil, io.EOF }
func (s *fakeStream) Write(sqldata.ISQLResult) error    { return nil }
func (s *fakeStream) Close() error                      { s.closeCalls++; return nil }

func newSubmitter(
	ctx context.Context, readOnly bool, output internaldto.ExecutorOutput,
) (*basicQuerySubmitter, *int) {
	cancelCalls := 0
	return &basicQuerySubmitter{
		handlerCtx: &fakeHandlerCtx{ctx: ctx},
		queryPlan: &fakePlan{
			readOnly: readOnly,
			holder:   &fakeGraphHolder{graph: &fakeGraph{output: output}},
		},
		cancel: func() { cancelCalls++ },
	}, &cancelCalls
}

func TestQuerySubmitterWithoutPlan(t *testing.T) {
	qs := NewQuerySubmitter()
	if _, ok := qs.GetStatement(); ok {
		t.Error("GetStatement() ok = true, want false")
	}
	if _, ok := qs.GetRedoLog(); ok {
		t.Error("GetRedoLog() ok = true, want false")
	}
	if _, ok := qs.GetUndoLog(); ok {
		t.Error("GetUndoLog() ok = true, want false")
	}
	if !qs.IsReadOnly() {
		t.Error("IsReadOnly() = false, want true")
	}
}

func TestQuerySubmitterDelegatesToPlan(t *testing.T) {
	statement, err := sqlparser.Parse("select 1")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	redo := binlog.NewSimpleLogEntry(nil, []string{"redo"})
	undo := binlog.NewSimpleLogEntry(nil, []string{"undo"})
	holder := &fakeGraphHolder{}
	qs := &basicQuerySubmitter{queryPlan: &fakePlan{
		statement: statement,
		redoLog:   redo,
		undoLog:   undo,
		holder:    holder,
	}}
	if got, ok := qs.GetStatement(); !ok || got != statement {
		t.Errorf("GetStatement() = (%v, %t), want (%v, true)", got, ok, statement)
	}
	if got, ok := qs.GetRedoLog(); !ok || got != redo {
		t.Errorf("GetRedoLog() = (%v, %t), want (%v, true)", got, ok, redo)
	}
	if got, ok := qs.GetUndoLog(); !ok || got != undo {
		t.Errorf("GetUndoLog() = (%v, %t), want (%v, true)", got, ok, undo)
	}
	if qs.IsReadOnly() {
		t.Error("IsReadOnly() = true, want false")
	}
	if got, ok := qs.GetPrimitiveGraphHolder(); !ok || got != holder {
		t.Errorf("GetPrimitiveGraphHolder() = (%v, %t), want (%v, true)", got, ok, holder)
	}
}

func TestPrepareQueryEstablishError(t *testing.T) {
	establishErr := errors.New("authentication failed")
	hc := &fakeHandlerCtx{
		query:   "select 1",
		ctx:     context.Background(),
		manager: &fakeAccessManager{err: establishErr},
	}
	qs := NewQuerySubmitter()
	if err := qs.PrepareQuery(hc); !errors.Is(err, establishErr) {
		t.Fatalf("PrepareQuery() error = %v, want %v", err, establishErr)
	}
	if hc.callerSet() {
		t.Error("caller set although no session was established")
	}
}

func TestPrepareQueryAccessDeniedCancelsSession(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		caller  func(t *testing.T) authorization.Session
		wantErr error
	}{
		{
			name:  "unparseable query",
			query: "this is not sql",
			caller: func(t *testing.T) authorization.Session {
				t.Helper()
				return newReaderSession(t)
			},
		},
		{
			name:  "statement not allowed for caller",
			query: "select 1",
			caller: func(*testing.T) authorization.Session {
				return nil
			},
			wantErr: authorization.ErrDenied,
		},
		{
			name:  "plan building fails after the session is established",
			query: "select 1",
			caller: func(t *testing.T) authorization.Session {
				t.Helper()
				return newReaderSession(t)
			},
			// Plan building checks the caller again and the fake handler context returns no caller.
			wantErr: authorization.ErrDenied,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runCtx := context.WithValue(context.Background(), runCtxKey{}, tc.name)
			manager := &fakeAccessManager{caller: tc.caller(t), ctx: runCtx}
			hc := &fakeHandlerCtx{query: tc.query, ctx: context.Background(), manager: manager}
			qs := NewQuerySubmitter()
			err := qs.PrepareQuery(hc)
			if err == nil {
				t.Fatal("PrepareQuery() error = nil, want an error")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("PrepareQuery() error = %v, want %v", err, tc.wantErr)
			}
			if manager.cancelCalls != 1 {
				t.Errorf("cancel called %d times, want 1", manager.cancelCalls)
			}
			if !hc.contextReplaced(runCtx) {
				t.Error("execution context not replaced by the established session context")
			}
		})
	}
}

type runCtxKey struct{}

func TestSubmitQueryCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stream := &fakeStream{}
	qs, cancelCalls := newSubmitter(ctx, true, internaldto.NewExecutorOutput(stream, nil, nil, nil, nil))

	out := qs.SubmitQuery()
	if !errors.Is(out.GetError(), context.Canceled) {
		t.Fatalf("SubmitQuery() error = %v, want %v", out.GetError(), context.Canceled)
	}
	if out.GetSQLResult() != nil {
		t.Error("SubmitQuery() returned a result stream for a cancelled query")
	}
	if stream.closeCalls != 1 {
		t.Errorf("stream closed %d times, want 1", stream.closeCalls)
	}
	if *cancelCalls != 1 {
		t.Errorf("cancel called %d times, want 1", *cancelCalls)
	}
}

func TestSubmitQueryCancelledContextWithoutStreamOrCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	qs, _ := newSubmitter(ctx, true, internaldto.NewEmptyExecutorOutput())
	qs.cancel = nil

	if out := qs.SubmitQuery(); !errors.Is(out.GetError(), context.Canceled) {
		t.Fatalf("SubmitQuery() error = %v, want %v", out.GetError(), context.Canceled)
	}
}

func TestSubmitQueryCancelledContextKeepsExecutionError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	execErr := errors.New("execution failed")
	qs, _ := newSubmitter(ctx, false, internaldto.NewErroneousExecutorOutput(execErr))

	if out := qs.SubmitQuery(); !errors.Is(out.GetError(), execErr) {
		t.Fatalf("SubmitQuery() error = %v, want %v", out.GetError(), execErr)
	}
}

func TestSubmitQueryReadOnlyStreamReleasesSessionOnce(t *testing.T) {
	tests := []struct {
		name    string
		consume func(t *testing.T, stream sqldata.ISQLResultStream)
	}{
		{
			name: "read to end of stream",
			consume: func(t *testing.T, stream sqldata.ISQLResultStream) {
				t.Helper()
				for range 2 {
					if _, err := stream.Read(); !errors.Is(err, io.EOF) {
						t.Fatalf("Read() error = %v, want %v", err, io.EOF)
					}
				}
			},
		},
		{
			name: "close",
			consume: func(t *testing.T, stream sqldata.ISQLResultStream) {
				t.Helper()
				for range 2 {
					if err := stream.Close(); err != nil {
						t.Fatalf("Close() error = %v", err)
					}
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stream := &fakeStream{}
			qs, cancelCalls := newSubmitter(
				context.Background(), true, internaldto.NewExecutorOutput(stream, nil, nil, nil, nil))

			out := qs.SubmitQuery()
			if out.GetError() != nil {
				t.Fatalf("SubmitQuery() error = %v", out.GetError())
			}
			if *cancelCalls != 0 {
				t.Fatalf("cancel called %d times before the stream was consumed, want 0", *cancelCalls)
			}
			tc.consume(t, out.GetSQLResult())
			if *cancelCalls != 1 {
				t.Errorf("cancel called %d times, want 1", *cancelCalls)
			}
		})
	}
}

func TestSubmitQueryReadOnlyWithoutStreamReleasesSession(t *testing.T) {
	qs, cancelCalls := newSubmitter(context.Background(), true, internaldto.NewEmptyExecutorOutput())

	if out := qs.SubmitQuery(); out.GetError() != nil {
		t.Fatalf("SubmitQuery() error = %v", out.GetError())
	}
	if *cancelCalls != 1 {
		t.Errorf("cancel called %d times, want 1", *cancelCalls)
	}
}

func TestSubmitQueryMutationKeepsSession(t *testing.T) {
	stream := &fakeStream{}
	qs, cancelCalls := newSubmitter(
		context.Background(), false, internaldto.NewExecutorOutput(stream, nil, nil, nil, nil))

	out := qs.SubmitQuery()
	if out.GetSQLResult() != stream {
		t.Error("SubmitQuery() wrapped the result stream of a mutation")
	}
	if *cancelCalls != 0 {
		t.Errorf("cancel called %d times, want 0", *cancelCalls)
	}
}
