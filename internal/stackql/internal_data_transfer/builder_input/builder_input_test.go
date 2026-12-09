package builder_input_test

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/astanalysis/annotatedast"
	"github.com/stackql/stackql/internal/stackql/drm"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/builder_input"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
	"github.com/stackql/stackql/internal/stackql/provider"
	"github.com/stackql/stackql/internal/stackql/streaming"
	"github.com/stackql/stackql/internal/stackql/tablemetadata"
)

// Stubs embed the interface they satisfy. They are only stored and compared
// by identity, so the nil embedded value is never called.
type (
	stubGraphHolder struct {
		primitivegraph.PrimitiveGraphHolder
	}
	stubHandlerCtx struct{ handler.HandlerContext }
	stubTable      struct {
		tablemetadata.ExtendedTableMetadata
	}
	stubNode      struct{ primitivegraph.PrimitiveNode }
	stubSQLNode   struct{ sqlparser.SQLNode }
	stubMapStream struct{ streaming.MapStream }
	stubProvider  struct{ provider.IProvider }
	stubAnnotated struct{ annotatedast.AnnotatedAst }
	stubTxnCtrs   struct{ internaldto.TxnControlCounters }
	stubInsertCtx struct{ drm.PreparedStatementCtx }
)

func TestNewBuilderInputDefaults(t *testing.T) {
	gh, hc, tbl := &stubGraphHolder{}, &stubHandlerCtx{}, &stubTable{}
	bi := builder_input.NewBuilderInput(gh, hc, tbl)

	if got, ok := bi.GetGraphHolder(); !ok || got != gh {
		t.Errorf("GetGraphHolder = %v, %v", got, ok)
	}
	if got, ok := bi.GetHandlerContext(); !ok || got != hc {
		t.Errorf("GetHandlerContext = %v, %v", got, ok)
	}
	if got, ok := bi.GetTableMetadata(); !ok || got != tbl {
		t.Errorf("GetTableMetadata = %v, %v", got, ok)
	}
	if cd, ok := bi.GetCommentDirectives(); ok || cd == nil {
		t.Errorf("GetCommentDirectives = %v, %v; want empty non-nil, false", cd, ok)
	}
	if bi.GetInputAlias() != "" || bi.GetVerb() != "" {
		t.Error("alias and verb should default to empty")
	}
	if bi.IsAwait() || bi.IsReturning() || bi.IsUndo() || bi.IsTargetPhysicalTable() {
		t.Error("boolean flags should default to false")
	}
}

func TestUnsetGettersReportNotOK(t *testing.T) {
	bi := builder_input.NewBuilderInput(nil, nil, nil)
	checks := map[string]bool{}
	_, ok := bi.GetGraphHolder()
	checks["GetGraphHolder"] = ok
	_, ok = bi.GetHandlerContext()
	checks["GetHandlerContext"] = ok
	_, ok = bi.GetTableMetadata()
	checks["GetTableMetadata"] = ok
	_, ok = bi.GetParamMap()
	checks["GetParamMap"] = ok
	_, ok = bi.GetParamMapStream()
	checks["GetParamMapStream"] = ok
	_, ok = bi.GetDependencyNode()
	checks["GetDependencyNode"] = ok
	_, ok = bi.GetParserNode()
	checks["GetParserNode"] = ok
	_, ok = bi.GetProvider()
	checks["GetProvider"] = ok
	_, ok = bi.GetAnnotatedAST()
	checks["GetAnnotatedAST"] = ok
	_, ok = bi.GetTxnCtrlCtrs()
	checks["GetTxnCtrlCtrs"] = ok
	_, ok = bi.GetInsertCtx()
	checks["GetInsertCtx"] = ok
	_, ok = bi.GetRequiredDataRequestKey()
	checks["GetRequiredDataRequestKey"] = ok
	for name, got := range checks {
		if got {
			t.Errorf("%s reported ok on unset value", name)
		}
	}
}

func populate(bi builder_input.BuilderInput) {
	bi.SetParamMap(map[int]map[string]interface{}{1: {"k": "v"}})
	bi.SetParamMapStream(&stubMapStream{})
	bi.SetDependencyNode(&stubNode{})
	bi.SetParserNode(&stubSQLNode{})
	bi.SetProvider(&stubProvider{})
	bi.SetAnnotatedAST(&stubAnnotated{})
	bi.SetTxnCtrlCtrs(&stubTxnCtrs{})
	bi.SetInsertCtx(&stubInsertCtx{})
	bi.SetRequiredDataRequestKey("req-key")
	bi.SetCommentDirectives(sqlparser.CommentDirectives{"await": true})
	bi.SetIsAwait(true)
	bi.SetIsReturning(true)
	bi.SetIsUndo(true)
	bi.SetIsTargetPhysicalTable(true)
	bi.SetVerb("select")
	bi.SetInputAlias("a")
}

func assertPopulated(t *testing.T, bi builder_input.BuilderInput, cloned bool) {
	t.Helper()
	assertParamMap(t, bi)
	assertNodes(t, bi, cloned)
	assertContexts(t, bi)
	assertScalars(t, bi)
}

func assertParamMap(t *testing.T, bi builder_input.BuilderInput) {
	t.Helper()
	if pm, ok := bi.GetParamMap(); !ok || pm[1]["k"] != "v" {
		t.Errorf("GetParamMap = %v, %v", pm, ok)
	}
}

func assertNodes(t *testing.T, bi builder_input.BuilderInput, cloned bool) {
	t.Helper()
	// Clone does not currently copy paramMapStream or prov; not asserted for clones.
	if v, ok := bi.GetParamMapStream(); !cloned && (!ok || v == nil) {
		t.Error("GetParamMapStream not set")
	}
	if v, ok := bi.GetProvider(); !cloned && (!ok || v == nil) {
		t.Error("GetProvider not set")
	}
	if v, ok := bi.GetDependencyNode(); !ok || v == nil {
		t.Error("GetDependencyNode not set")
	}
	if v, ok := bi.GetParserNode(); !ok || v == nil {
		t.Error("GetParserNode not set")
	}
}

func assertContexts(t *testing.T, bi builder_input.BuilderInput) {
	t.Helper()
	if v, ok := bi.GetAnnotatedAST(); !ok || v == nil {
		t.Error("GetAnnotatedAST not set")
	}
	if v, ok := bi.GetTxnCtrlCtrs(); !ok || v == nil {
		t.Error("GetTxnCtrlCtrs not set")
	}
	if v, ok := bi.GetInsertCtx(); !ok || v == nil {
		t.Error("GetInsertCtx not set")
	}
}

func assertScalars(t *testing.T, bi builder_input.BuilderInput) {
	t.Helper()
	if k, ok := bi.GetRequiredDataRequestKey(); !ok || k != "req-key" {
		t.Errorf("GetRequiredDataRequestKey = %q, %v", k, ok)
	}
	if cd, ok := bi.GetCommentDirectives(); !ok || len(cd) != 1 {
		t.Errorf("GetCommentDirectives = %v, %v", cd, ok)
	}
	if !bi.IsAwait() || !bi.IsReturning() || !bi.IsUndo() || !bi.IsTargetPhysicalTable() {
		t.Error("boolean flags should be true")
	}
	if bi.GetVerb() != "select" || bi.GetInputAlias() != "a" {
		t.Errorf("verb=%q alias=%q", bi.GetVerb(), bi.GetInputAlias())
	}
}

func TestSettersRoundTrip(t *testing.T) {
	bi := builder_input.NewBuilderInput(&stubGraphHolder{}, &stubHandlerCtx{}, &stubTable{})
	populate(bi)
	assertPopulated(t, bi, false)
}

func TestClone(t *testing.T) {
	gh, hc, tbl := &stubGraphHolder{}, &stubHandlerCtx{}, &stubTable{}
	orig := builder_input.NewBuilderInput(gh, hc, tbl)
	populate(orig)
	clone := orig.Clone()

	assertPopulated(t, clone, true)
	if got, _ := clone.GetGraphHolder(); got != gh {
		t.Error("clone should share graph holder")
	}
	if got, _ := clone.GetHandlerContext(); got != hc {
		t.Error("clone should share handler context")
	}
	if got, _ := clone.GetTableMetadata(); got != tbl {
		t.Error("clone should share table metadata")
	}

	// Mutating the clone must not affect the original.
	clone.SetVerb("insert")
	clone.SetIsAwait(false)
	clone.SetInputAlias("b")
	if orig.GetVerb() != "select" || !orig.IsAwait() || orig.GetInputAlias() != "a" {
		t.Error("original changed after mutating clone")
	}
}
