package primitive_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/stackql/stackql/internal/stackql/acid/binlog"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/primitive_context"
	"github.com/stackql/stackql/internal/stackql/primitive"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

type stubPrimitiveCtx struct {
	writer    io.Writer
	errWriter io.Writer
}

func (s *stubPrimitiveCtx) GetAuthContext(string) (*dto.AuthCtx, error) {
	return &dto.AuthCtx{}, nil
}

func (s *stubPrimitiveCtx) GetWriter() io.Writer {
	return s.writer
}

func (s *stubPrimitiveCtx) GetErrWriter() io.Writer {
	return s.errWriter
}

func newStubPrimitiveCtx() *stubPrimitiveCtx {
	return &stubPrimitiveCtx{
		writer:    &bytes.Buffer{},
		errWriter: &bytes.Buffer{},
	}
}

func assertLogs(t *testing.T, pr primitive.IPrimitive) {
	t.Helper()
	if entry, ok := pr.GetRedoLog(); ok || entry != nil {
		t.Fatalf("initial GetRedoLog() = (%v, %t), want (nil, false)", entry, ok)
	}
	if entry, ok := pr.GetUndoLog(); ok || entry != nil {
		t.Fatalf("initial GetUndoLog() = (%v, %t), want (nil, false)", entry, ok)
	}

	redo := binlog.NewSimpleLogEntry([]byte("redo"), []string{"redo-hr"})
	undo := binlog.NewSimpleLogEntry([]byte("undo"), []string{"undo-hr"})
	pr.SetRedoLog(redo)
	pr.SetUndoLog(undo)

	if entry, ok := pr.GetRedoLog(); !ok || entry != redo {
		t.Fatalf("GetRedoLog() = (%v, %t), want (%v, true)", entry, ok, redo)
	}
	if entry, ok := pr.GetUndoLog(); !ok || entry != undo {
		t.Fatalf("GetUndoLog() = (%v, %t), want (%v, true)", entry, ok, undo)
	}
}

func TestGenericPrimitive(t *testing.T) {
	const (
		inputID     int64 = 7
		missingID   int64 = 99
		assignedTxn int   = 42
	)

	txnCtr, err := internaldto.NewTxnControlCounters(nil)
	if err != nil {
		t.Fatalf("NewTxnControlCounters() error: %v", err)
	}
	pCtx := primitive_context.NewPrimitiveContext()
	pCtx.SetIsReadOnly(true)

	pr := primitive.NewGenericPrimitive(nil, nil, txnCtr, pCtx)
	if !pr.IsReadOnly() {
		t.Fatal("IsReadOnly() = false, want true")
	}

	pCtxRW := primitive_context.NewPrimitiveContext()
	pCtxRW.SetIsReadOnly(false)
	prRW := primitive.NewGenericPrimitive(nil, nil, nil, pCtxRW)
	if prRW.IsReadOnly() {
		t.Fatal("IsReadOnly() = true, want false")
	}
	// SetTxnID with nil TxnControlCtr must be a safe no-op.
	prRW.SetTxnID(assignedTxn)

	pr.SetTxnID(assignedTxn)
	if got := txnCtr.GetTxnID(); got != assignedTxn {
		t.Fatalf("TxnControlCtr.GetTxnID() = %d, want %d", got, assignedTxn)
	}

	if err := pr.Optimise(); err != nil {
		t.Fatalf("Optimise() error: %v", err)
	}
	if got := pr.WithDebugName("gen-dbg"); got != pr {
		t.Fatal("WithDebugName() did not return receiver")
	}
	assertLogs(t, pr)

	// Execute with nil Executor returns non-nil empty ExecutorOutput.
	outNilExec := pr.Execute(newStubPrimitiveCtx())
	if outNilExec.GetSQLResult() != nil || outNilExec.GetError() != nil {
		t.Fatalf("Execute() with nil Executor returned unexpected output: %+v", outNilExec)
	}

	// Input alias resolution: missing alias, missing input ID, and present input.
	if _, ok := pr.GetInputFromAlias("unknown"); ok {
		t.Fatal("GetInputFromAlias(unknown) = true, want false")
	}
	if err := pr.SetInputAlias("missing", missingID); err != nil {
		t.Fatalf("SetInputAlias(missing) error: %v", err)
	}
	if _, ok := pr.GetInputFromAlias("missing"); ok {
		t.Fatal("GetInputFromAlias(missing) = true, want false")
	}
	expectedInput := internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{"msg"}), nil)
	if err := pr.IncidentData(inputID, expectedInput); err != nil {
		t.Fatalf("IncidentData() error: %v", err)
	}
	if err := pr.SetInputAlias("src", inputID); err != nil {
		t.Fatalf("SetInputAlias(src) error: %v", err)
	}
	gotInput, ok := pr.GetInputFromAlias("src")
	if !ok {
		t.Fatal("GetInputFromAlias(src) = false, want true")
	}
	if msgs := gotInput.GetMessages(); len(msgs) != 1 || msgs[0] != "msg" {
		t.Fatalf("GetInputFromAlias(src) messages = %v, want [msg]", msgs)
	}

	called := false
	sentinelOut := internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{"ran"}), nil)
	if err := pr.SetExecutor(func(pc primitive.IPrimitiveCtx) internaldto.ExecutorOutput {
		called = pc != nil
		return sentinelOut
	}); err != nil {
		t.Fatalf("SetExecutor() error: %v", err)
	}
	gotOut := pr.Execute(newStubPrimitiveCtx())
	if !called || len(gotOut.GetMessages()) != 1 || gotOut.GetMessages()[0] != "ran" {
		t.Fatalf("Execute() called=%t out=%+v", called, gotOut)
	}

	gp := pr.(*primitive.GenericPrimitive)
	if gp.ID() != 0 {
		t.Fatalf("ID() = %d, want 0", gp.ID())
	}
}

func TestLocalPrimitive(t *testing.T) {
	const (
		inputID     int64 = 11
		assignedTxn int   = 15
	)

	pr := primitive.NewLocalPrimitive(nil)
	if pr.IsReadOnly() {
		t.Fatal("IsReadOnly() = true, want false")
	}
	if err := pr.Optimise(); err != nil {
		t.Fatalf("Optimise() error: %v", err)
	}
	pr.SetTxnID(assignedTxn)
	if got := pr.WithDebugName("local-dbg"); got != pr {
		t.Fatal("WithDebugName() did not return receiver")
	}
	assertLogs(t, pr)

	sampleInput := internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{"in"}), nil)
	if err := pr.IncidentData(inputID, sampleInput); err != nil {
		t.Fatalf("IncidentData() error: %v", err)
	}
	if err := pr.SetInputAlias("ignored", inputID); err != nil {
		t.Fatalf("SetInputAlias() error: %v", err)
	}
	if _, ok := pr.GetInputFromAlias("ignored"); ok {
		t.Fatal("GetInputFromAlias() = true, want false")
	}

	outNilExec := pr.Execute(newStubPrimitiveCtx())
	if outNilExec.GetSQLResult() != nil || outNilExec.GetError() != nil {
		t.Fatalf("Execute() with nil Executor returned unexpected output: %+v", outNilExec)
	}

	sentinel := internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{"local-ok"}), nil)
	if err := pr.SetExecutor(func(primitive.IPrimitiveCtx) internaldto.ExecutorOutput {
		return sentinel
	}); err != nil {
		t.Fatalf("SetExecutor() error: %v", err)
	}
	if got := pr.Execute(newStubPrimitiveCtx()); len(got.GetMessages()) != 1 || got.GetMessages()[0] != "local-ok" {
		t.Fatalf("Execute() messages = %v, want [local-ok]", got.GetMessages())
	}

	lp := pr.(*primitive.LocalPrimitive)
	if lp.ID() != 0 {
		t.Fatalf("ID() = %d, want 0", lp.ID())
	}
}

func TestMetaDataPrimitive(t *testing.T) {
	const (
		inputID     int64 = 3
		assignedTxn int   = 8
	)

	pr := primitive.NewMetaDataPrimitive(nil, nil)
	if !pr.IsReadOnly() {
		t.Fatal("IsReadOnly() = false, want true")
	}
	if err := pr.Optimise(); err != nil {
		t.Fatalf("Optimise() error: %v", err)
	}
	pr.SetTxnID(assignedTxn)
	if got := pr.WithDebugName("meta-dbg"); got != pr {
		t.Fatal("WithDebugName() did not return receiver")
	}
	assertLogs(t, pr)

	if err := pr.IncidentData(inputID, internaldto.NewEmptyExecutorOutput()); err == nil {
		t.Fatal("IncidentData() = nil, want error")
	}
	if err := pr.SetInputAlias("alias", inputID); err != nil {
		t.Fatalf("SetInputAlias() error: %v", err)
	}
	if _, ok := pr.GetInputFromAlias("alias"); ok {
		t.Fatal("GetInputFromAlias() = true, want false")
	}

	outNilExec := pr.Execute(newStubPrimitiveCtx())
	if outNilExec.GetSQLResult() != nil || outNilExec.GetError() != nil {
		t.Fatalf("Execute() with nil Executor returned unexpected output: %+v", outNilExec)
	}

	sentinel := internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{"meta-ok"}), nil)
	if err := pr.SetExecutor(func(primitive.IPrimitiveCtx) internaldto.ExecutorOutput {
		return sentinel
	}); err != nil {
		t.Fatalf("SetExecutor() error: %v", err)
	}
	if got := pr.Execute(newStubPrimitiveCtx()); len(got.GetMessages()) != 1 || got.GetMessages()[0] != "meta-ok" {
		t.Fatalf("Execute() messages = %v, want [meta-ok]", got.GetMessages())
	}

	mp := pr.(*primitive.MetaDataPrimitive)
	if mp.ID() != 0 {
		t.Fatalf("ID() = %d, want 0", mp.ID())
	}
}

func TestPassThroughPrimitive(t *testing.T) {
	const (
		inputID     int64 = 5
		assignedTxn int   = 12
	)

	pr := primitive.NewPassThroughPrimitive(nil, nil, true)
	if !pr.IsReadOnly() {
		t.Fatal("IsReadOnly() = false, want true")
	}
	if err := pr.Optimise(); err != nil {
		t.Fatalf("Optimise() error: %v", err)
	}
	pr.SetTxnID(assignedTxn)
	if got := pr.WithDebugName("pass-dbg"); got != pr {
		t.Fatal("WithDebugName() did not return receiver")
	}
	assertLogs(t, pr)

	if err := pr.SetExecutor(func(primitive.IPrimitiveCtx) internaldto.ExecutorOutput {
		return internaldto.NewEmptyExecutorOutput()
	}); err == nil {
		t.Fatal("SetExecutor() = nil, want error")
	}
	if err := pr.SetInputAlias("alias", inputID); err != nil {
		t.Fatalf("SetInputAlias() error: %v", err)
	}
	if _, ok := pr.GetInputFromAlias("alias"); ok {
		t.Fatal("GetInputFromAlias() = true, want false")
	}

	// Execute with no inputs returns empty output.
	emptyOut := pr.Execute(newStubPrimitiveCtx())
	if emptyOut.GetSQLResult() != nil || emptyOut.GetError() != nil || len(emptyOut.GetMessages()) != 0 {
		t.Fatalf("Execute() with no inputs returned unexpected output: %+v", emptyOut)
	}

	// Execute with incident data forwards the stored input.
	forwarded := internaldto.NewExecutorOutput(nil, nil, nil, internaldto.NewBackendMessages([]string{"forwarded"}), nil)
	if err := pr.IncidentData(inputID, forwarded); err != nil {
		t.Fatalf("IncidentData() error: %v", err)
	}
	got := pr.Execute(newStubPrimitiveCtx())
	if len(got.GetMessages()) != 1 || got.GetMessages()[0] != "forwarded" {
		t.Fatalf("Execute() messages = %v, want [forwarded]", got.GetMessages())
	}
}
