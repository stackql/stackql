package primitivecomposer_test

import (
	"reflect"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/astindirect"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stackql/stackql/internal/stackql/primitivecomposer"
	"github.com/stackql/stackql/internal/stackql/symtab"
	"github.com/stackql/stackql/internal/stackql/taxonomy"
)

func newComposer(parent primitivecomposer.PrimitiveComposer, ast sqlparser.SQLNode) primitivecomposer.PrimitiveComposer {
	return primitivecomposer.NewPrimitiveComposer(
		parent, ast, nil, nil, nil, taxonomy.TblMap{}, symtab.NewHashMapTreeSymTab(), nil, nil, nil)
}

func TestNewPrimitiveComposerDefaults(t *testing.T) {
	pc := newComposer(nil, nil)
	if pc.GetParent() != nil {
		t.Error("expected a root composer to have no parent")
	}
	if got := len(pc.GetChildren()); got != 0 {
		t.Errorf("expected no children, got %d", got)
	}
	if pc.GetAst() != nil {
		t.Error("expected no AST")
	}
	if pc.IsIndirect() || pc.IsAwait() || pc.IsTccSetAheadOfTime() || pc.ContainsUserRelation() {
		t.Error("expected every flag to default to false")
	}
	if pc.IsElide() {
		t.Error("expected a composer without an AST indirect not to be elided")
	}
	if pc.GetWhere() != nil || pc.GetRoot() != nil || pc.GetBuilder() != nil {
		t.Error("expected where, root and builder to be unset")
	}
	if len(pc.GetValOnlyColKeys()) != 0 {
		t.Error("expected no value-only column keys")
	}
	if got := len(pc.GetInsertValOnlyRows()); got != 0 {
		t.Errorf("expected no insert value-only rows, got %d", got)
	}
	if got := len(pc.GetColumnOrder()); got != 0 {
		t.Errorf("expected no column order, got %d", got)
	}
	if pc.GetSymTab() == nil {
		t.Error("expected the symbol table passed in to be kept")
	}
	if pc.GetTables() == nil {
		t.Error("expected the table map passed in to be kept")
	}
}

func TestShouldCollectGarbageOnlyForTheRoot(t *testing.T) {
	root := newComposer(nil, nil)
	if !root.ShouldCollectGarbage() {
		t.Error("expected the root composer to collect garbage")
	}
	child := root.NewChildPrimitiveComposer(nil)
	if child.ShouldCollectGarbage() {
		t.Error("expected a child composer not to collect garbage")
	}
}

func TestNewChildPrimitiveComposer(t *testing.T) {
	root := newComposer(nil, nil)
	first := root.NewChildPrimitiveComposer(nil)
	second := root.NewChildPrimitiveComposer(nil)
	if first.GetParent() != root || second.GetParent() != root {
		t.Error("expected the children to point back at their parent")
	}
	children := root.GetChildren()
	if len(children) != 2 || children[0] != first || children[1] != second {
		t.Errorf("expected the two children in creation order, got %v", children)
	}
	if first.GetSymTab() != root.GetSymTab() {
		t.Error("expected a child to share its parent's symbol table")
	}
}

func TestAddChild(t *testing.T) {
	root := newComposer(nil, nil)
	other := newComposer(nil, nil)
	root.AddChild(other)
	if children := root.GetChildren(); len(children) != 1 || children[0] != other {
		t.Errorf("expected the added child, got %v", children)
	}
}

func TestFlagsRoundTrip(t *testing.T) {
	pc := newComposer(nil, nil)

	pc.SetIsIndirect(true)
	if !pc.IsIndirect() {
		t.Error("expected IsIndirect after SetIsIndirect(true)")
	}
	pc.SetIsIndirect(false)
	if pc.IsIndirect() {
		t.Error("expected not IsIndirect after SetIsIndirect(false)")
	}

	pc.SetAwait(true)
	if !pc.IsAwait() {
		t.Error("expected IsAwait after SetAwait(true)")
	}

	pc.SetIsTccSetAheadOfTime(true)
	if !pc.IsTccSetAheadOfTime() {
		t.Error("expected IsTccSetAheadOfTime after setting it")
	}

	pc.SetContainsUserRelation(true)
	if !pc.ContainsUserRelation() {
		t.Error("expected ContainsUserRelation after setting it")
	}
}

func TestSymbolsAreStoredInTheSymbolTable(t *testing.T) {
	pc := newComposer(nil, nil)
	if _, err := pc.GetSymbol("missing"); err == nil {
		t.Error("expected an error for a missing symbol")
	}
	entry := symtab.NewSymTabEntry("text", "data", "in")
	if err := pc.SetSymbol("col", entry); err != nil {
		t.Fatalf("unexpected error setting a symbol: %v", err)
	}
	got, err := pc.GetSymbol("col")
	if err != nil {
		t.Fatalf("unexpected error getting a symbol: %v", err)
	}
	if got.Type != "text" {
		t.Errorf("expected the stored entry back, got %+v", got)
	}
}

func TestMergeSymTabAddsPrefixedSymbols(t *testing.T) {
	pc := newComposer(nil, nil)
	other := symtab.NewHashMapTreeSymTab()
	if err := other.SetSymbol("col", symtab.NewSymTabEntry("int", nil, "")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := pc.MergeSymTab(other, "pfx"); err != nil {
		t.Fatalf("unexpected error merging: %v", err)
	}
	if _, err := pc.GetSymbol("pfx.col"); err != nil {
		t.Errorf("expected the merged symbol under its prefix, got %v", err)
	}
}

func TestSetSymTabReplacesTheSymbolTable(t *testing.T) {
	pc := newComposer(nil, nil)
	replacement := symtab.NewHashMapTreeSymTab()
	pc.SetSymTab(replacement)
	if pc.GetSymTab() != replacement {
		t.Error("expected SetSymTab to replace the symbol table")
	}
}

func TestSetColumnOrderKeepsTheHandleNames(t *testing.T) {
	pc := newComposer(nil, nil)
	pc.SetColumnOrder([]parserutil.ColumnHandle{{Name: "b"}, {Name: "a"}, {Name: "c"}})
	if got, want := pc.GetColumnOrder(), []string{"b", "a", "c"}; !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

func TestValueOnlyColumnsAndRows(t *testing.T) {
	pc := newComposer(nil, nil)
	pc.SetValOnlyCols(map[int]map[string]interface{}{
		0: {"a": 1},
		2: {"b": "two"},
	})
	keys := pc.GetValOnlyColKeys()
	if len(keys) != 2 {
		t.Fatalf("expected two keys, got %v", keys)
	}
	if got := pc.GetValOnlyCol(2)["b"]; got != "two" {
		t.Errorf("expected 'two', got %v", got)
	}
	if got := pc.GetValOnlyCol(7); got != nil {
		t.Errorf("expected nil for an unknown key, got %v", got)
	}

	rows := map[int]map[int]interface{}{0: {0: "x"}}
	pc.SetInsertValOnlyRows(rows)
	if got := pc.GetInsertValOnlyRows(); !reflect.DeepEqual(got, rows) {
		t.Errorf("expected %v, got %v", rows, got)
	}
}

func TestLikeAbleColumnsRoundTrip(t *testing.T) {
	pc := newComposer(nil, nil)
	pc.SetLikeAbleColumns([]string{"name", "id"})
	if got, want := pc.GetLikeAbleColumns(), []string{"name", "id"}; !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

func TestTxnCtrlCtrsRoundTrip(t *testing.T) {
	pc := newComposer(nil, nil)
	if pc.GetTxnCtrlCtrs() != nil {
		t.Error("expected no transaction control counters by default")
	}
	counters := internaldto.NewTxnControlCountersFromVals(1, 2, 3, 4)
	pc.SetTxnCtrlCtrs(counters)
	if pc.GetTxnCtrlCtrs() != counters {
		t.Error("expected the transaction control counters that were set")
	}
}

func TestIsElideFollowsTheAstIndirect(t *testing.T) {
	ind, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("v", "SELECT 1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	pc := newComposer(nil, nil).WithAstIndirect(ind)
	if pc.IsElide() {
		t.Error("expected a composer over a non-elided indirect not to be elided")
	}
	ind.SetElide(true)
	if !pc.IsElide() {
		t.Error("expected the composer to be elided once its indirect is")
	}
}

func TestGetIndirectDescribeSelectCtxWithoutIndirects(t *testing.T) {
	pc := newComposer(nil, nil)
	if ctx, ok := pc.GetIndirectDescribeSelectCtx(); ok || ctx != nil {
		t.Errorf("expected no context without indirects, got %v, %v", ctx, ok)
	}
	pc.AddIndirect(nil)
	if ctx, ok := pc.GetIndirectDescribeSelectCtx(); ok || ctx != nil {
		t.Errorf("expected no context for a nil first indirect, got %v, %v", ctx, ok)
	}
}

func TestGetIndirectDescribeSelectCtxWithoutAContext(t *testing.T) {
	pc := newComposer(nil, nil)
	pc.AddIndirect(newComposer(nil, nil))
	if ctx, ok := pc.GetIndirectDescribeSelectCtx(); ok || ctx != nil {
		t.Errorf("expected no context when the indirect has none, got %v, %v", ctx, ok)
	}
}

func TestContainsSQLDataSourceWithoutTables(t *testing.T) {
	pc := newComposer(nil, nil)
	if pc.ContainsSQLDataSource() {
		t.Error("expected no SQL data source without tables")
	}
}
