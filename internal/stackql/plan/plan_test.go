package plan_test

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/plan"
	"github.com/stackql/stackql/internal/stackql/primitive"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
	"github.com/stackql/stackql/internal/stackql/typing"
)

const testQuery = "select 1"

// fakePrimitive embeds the interface and overrides only what the plan reaches.
type fakePrimitive struct {
	primitive.IPrimitive
	readOnly bool
	txnID    int
}

func (f *fakePrimitive) IsReadOnly() bool { return f.readOnly }

func (f *fakePrimitive) SetTxnID(id int) { f.txnID = id }

func TestNewPlanDefaults(t *testing.T) {
	p := plan.NewPlan(testQuery)
	if got := p.GetOriginal(); got != testQuery {
		t.Fatalf("expected original %q, got %q", testQuery, got)
	}
	if !p.IsCacheable() {
		t.Fatal("expected new plan to be cacheable")
	}
	if p.GetInstructions() != nil {
		t.Fatal("expected no instructions on a new plan")
	}
	if _, ok := p.GetStatement(); ok {
		t.Fatal("expected no statement on a new plan")
	}
	if p.GetColumnMetadata() != nil {
		t.Fatal("expected no column metadata on a new plan")
	}
	if got := p.Size(); got != 1 {
		t.Fatalf("expected size 1, got %d", got)
	}
}

func TestPlanSettersAndGetters(t *testing.T) {
	p := plan.NewPlan(testQuery)

	p.SetOriginal("select 2")
	if got := p.GetOriginal(); got != "select 2" {
		t.Fatalf("unexpected original %q", got)
	}

	p.SetType(sqlparser.StmtInsert)
	if got := p.GetType(); got != sqlparser.StmtInsert {
		t.Fatalf("unexpected type %v", got)
	}

	stmt := &sqlparser.Select{}
	p.SetStatement(stmt)
	got, ok := p.GetStatement()
	if !ok || got != sqlparser.Statement(stmt) {
		t.Fatalf("expected statement to round trip, got %v, %v", got, ok)
	}

	needs := sqlparser.BindVarNeeds{NeedDatabase: true}
	p.SetBindVarNeeds(needs)
	if !p.GetBindVarNeeds().NeedDatabase {
		t.Fatal("expected bind var needs to round trip")
	}

	p.SetCacheable(false)
	if p.IsCacheable() {
		t.Fatal("expected plan to be not cacheable")
	}

	cols := []typing.ColumnMetadata{
		typing.NewRelayedColDescriptor(typing.NewRelationalColumn("id", "string"), "string"),
	}
	p.SetColumnMetadata(cols)
	if got := p.GetColumnMetadata(); len(got) != 1 || got[0].GetName() != "id" {
		t.Fatalf("expected column metadata to round trip, got %v", got)
	}
}

func TestPlanWithoutInstructions(t *testing.T) {
	p := plan.NewPlan(testQuery)
	if _, ok := p.GetPrimitiveGraphHolder(); ok {
		t.Fatal("expected no primitive graph holder")
	}
	if _, ok := p.GetRedoLog(); ok {
		t.Fatal("expected no redo log")
	}
	if _, ok := p.GetUndoLog(); ok {
		t.Fatal("expected no undo log")
	}
	if !p.IsReadOnly() {
		t.Fatal("expected a plan without instructions to be read only")
	}
}

func TestPlanWithInstructions(t *testing.T) {
	p := plan.NewPlan(testQuery)
	holder := primitivegraph.NewPrimitiveGraphHolder(1)
	p.SetInstructions(holder)

	if p.GetInstructions() != holder {
		t.Fatal("expected instructions to round trip")
	}
	got, ok := p.GetPrimitiveGraphHolder()
	if !ok || got != holder {
		t.Fatal("expected primitive graph holder to round trip")
	}
	if _, ok := p.GetRedoLog(); ok {
		t.Fatal("expected no redo log for an empty graph")
	}
	if _, ok := p.GetUndoLog(); ok {
		t.Fatal("expected no undo log for an empty graph")
	}
	if !p.IsReadOnly() {
		t.Fatal("expected an empty graph to be read only")
	}
}

func TestPlanReadOnlyFlagAndTxnID(t *testing.T) {
	p := plan.NewPlan(testQuery)
	holder := primitivegraph.NewPrimitiveGraphHolder(1)
	writer := &fakePrimitive{readOnly: false}
	holder.CreatePrimitiveNode(writer)
	p.SetInstructions(holder)

	if p.IsReadOnly() {
		t.Fatal("expected a graph with a write node to not be read only")
	}
	p.SetReadOnly(true)
	if !p.IsReadOnly() {
		t.Fatal("expected the read only flag to override the graph")
	}
	p.SetReadOnly(false)
	if p.IsReadOnly() {
		t.Fatal("expected a cleared flag to defer to the graph")
	}

	p.SetTxnID(7)
	if writer.txnID != 7 {
		t.Fatalf("expected txn id 7 to reach the primitive, got %d", writer.txnID)
	}
}
