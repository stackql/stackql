package astindirect_test

import (
	"testing"

	"github.com/stackql/stackql/internal/stackql/astindirect"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/typing"
)

func TestNewViewIndirect(t *testing.T) {
	dto := internaldto.NewViewDTO("my_view", "SELECT 1 AS a")
	ind, err := astindirect.NewViewIndirect(dto)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := ind.GetType(); got != astindirect.ViewType {
		t.Errorf("expected ViewType, got %v", got)
	}
	if got := ind.GetName(); got != "my_view" {
		t.Errorf("expected name 'my_view', got %q", got)
	}
	if ind.GetUnderlyingSymTab() == nil {
		t.Error("expected a non-nil underlying symbol table")
	}
	if ind.GetSelectAST() != nil {
		t.Error("expected no select AST before Parse")
	}
	if ddl, ok := ind.GetTranslatedDDL(); ok || ddl != "" {
		t.Errorf("expected no translated DDL, got %q, %v", ddl, ok)
	}
	if dml, ok := ind.GetLoadDML(); ok || dml != "" {
		t.Errorf("expected no load DML, got %q, %v", dml, ok)
	}
}

func TestViewIndirectParse(t *testing.T) {
	ind, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("my_view", "SELECT 1 AS a"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err = ind.Parse(); err != nil {
		t.Fatalf("expected a select to parse, got %v", err)
	}
	if ind.GetSelectAST() == nil {
		t.Error("expected a select AST after Parse")
	}
}

func TestViewIndirectParseRejectsNonSelect(t *testing.T) {
	ind, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("my_view", "DELETE FROM t WHERE a = 1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err = ind.Parse(); err == nil {
		t.Error("expected an error for a view whose query is not a select")
	}
}

func TestViewIndirectParseRejectsInvalidSQL(t *testing.T) {
	ind, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("my_view", "SELEC FROM"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err = ind.Parse(); err == nil {
		t.Error("expected an error for invalid SQL")
	}
}

func TestViewIndirectElide(t *testing.T) {
	ind, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("my_view", "SELECT 1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ind.IsElide() {
		t.Error("expected a new view not to be elided")
	}
	ind.SetElide(true)
	if !ind.IsElide() {
		t.Error("expected the view to be elided after SetElide(true)")
	}
	ind.SetElide(false)
	if ind.IsElide() {
		t.Error("expected the view not to be elided after SetElide(false)")
	}
}

func TestViewIndirectChaining(t *testing.T) {
	first, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("first", "SELECT 1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	second, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("second", "SELECT 2"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if next, ok := first.Next(); ok || next != nil {
		t.Fatal("expected no next indirect on a new view")
	}
	if returned := first.WithNext(second); returned != second {
		t.Error("expected WithNext to return the indirect it was given")
	}
	next, ok := first.Next()
	if !ok || next != second {
		t.Errorf("expected the second view as next, got %v, %v", next, ok)
	}
}

func TestViewIndirectMatchOnParams(t *testing.T) {
	plain, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("plain", "SELECT 1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if matched, ok := plain.MatchOnParams(nil); !ok || matched != plain {
		t.Errorf("expected a view without required params to match no params, got %v, %v", matched, ok)
	}
	dto := internaldto.NewViewDTO("needs_param", "SELECT 1").WithRequiredParams(map[string]any{"region": nil})
	needy, err := astindirect.NewViewIndirect(dto)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := needy.MatchOnParams(nil); ok {
		t.Error("expected a view with required params not to match no params")
	}
	if _, ok := needy.MatchOnParams(map[string]any{"zone": "z"}); ok {
		t.Error("expected a view not to match params that omit a required one")
	}
	if matched, ok := needy.MatchOnParams(map[string]any{"region": "r"}); !ok || matched != needy {
		t.Errorf("expected the view to match when its required param is given, got %v, %v", matched, ok)
	}
}

func TestNewPhysicalTableIndirect(t *testing.T) {
	dto := internaldto.NewPhysicalTableDTO(
		"my_table",
		"CREATE TABLE my_table (a int, b text)",
		"ns",
	)
	dto.SetColumns([]typing.RelationalColumn{
		typing.NewRelationalColumn("a", "int").WithAlias("alpha"),
		typing.NewRelationalColumn("b", "text"),
	})
	ind, err := astindirect.NewPhysicalTableIndirect(dto, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := ind.GetType(); got != astindirect.PhysicalTableType {
		t.Errorf("expected PhysicalTableType, got %v", got)
	}
	if got := ind.GetName(); got != "my_table" {
		t.Errorf("expected name 'my_table', got %q", got)
	}
	if got := len(ind.GetRelationalColumns()); got != 2 {
		t.Errorf("expected 2 relational columns, got %d", got)
	}
	if cols := ind.GetColumns(); cols != nil {
		t.Errorf("expected no column metadata for a physical table, got %v", cols)
	}
	if _, ok := ind.GetColumnByName("a"); ok {
		t.Error("expected no column metadata by name for a physical table")
	}
	for _, name := range []string{"a", "alpha", "b"} {
		col, ok := ind.GetRelationalColumnByIdentifier(name)
		if !ok || col == nil {
			t.Errorf("expected to find column %q by name or alias", name)
		}
	}
	if _, ok := ind.GetRelationalColumnByIdentifier("missing"); ok {
		t.Error("expected an unknown column not to be found")
	}
	if ind.IsElide() {
		t.Error("expected a physical table never to be elided")
	}
	ind.SetElide(true)
	if ind.IsElide() {
		t.Error("expected SetElide to have no effect on a physical table")
	}
	if next, ok := ind.Next(); ok || next != nil {
		t.Error("expected a physical table to have no next indirect")
	}
	if returned := ind.WithNext(ind); returned != ind {
		t.Error("expected WithNext to return the physical table itself")
	}
	if matched, ok := ind.MatchOnParams(map[string]any{"a": 1}); ok || matched != nil {
		t.Error("expected a physical table never to match on params")
	}
}

func TestNewPhysicalTableIndirectParse(t *testing.T) {
	dto := internaldto.NewPhysicalTableDTO(
		"my_table",
		"CREATE TABLE my_table (a int)",
		"ns",
	)
	dto.SetColumns([]typing.RelationalColumn{typing.NewRelationalColumn("a", "int")})
	ind, err := astindirect.NewPhysicalTableIndirect(dto, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err = ind.Parse(); err != nil {
		t.Fatalf("expected a create table to parse, got %v", err)
	}
	if _, symErr := ind.GetUnderlyingSymTab().GetSymbol("a"); symErr != nil {
		t.Error("expected parsing to register the table's columns in the symbol table")
	}

	notDDL, err := astindirect.NewPhysicalTableIndirect(
		internaldto.NewPhysicalTableDTO("t", "SELECT 1", "ns"), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err = notDDL.Parse(); err == nil {
		t.Error("expected an error when the physical table's query is not DDL")
	}
}

func TestNewSubqueryIndirectRejectsNil(t *testing.T) {
	ind, err := astindirect.NewSubqueryIndirect(nil)
	if err == nil {
		t.Error("expected an error for a nil subquery")
	}
	if ind != nil {
		t.Errorf("expected no indirect for a nil subquery, got %v", ind)
	}
}

func TestNewMaterializedViewIndirect(t *testing.T) {
	dto := internaldto.NewMaterializedViewDTO("mv", "SELECT 1 AS a", "ns")
	ind, err := astindirect.NewMaterializedViewIndirect(dto, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := ind.GetType(); got != astindirect.MaterializedViewType {
		t.Errorf("expected MaterializedViewType, got %v", got)
	}
	if got := ind.GetName(); got != "mv" {
		t.Errorf("expected name 'mv', got %q", got)
	}
	if ind.GetUnderlyingSymTab() == nil {
		t.Error("expected a non-nil underlying symbol table")
	}
}

func TestNewParserSelectIndirectTypes(t *testing.T) {
	sel, err := astindirect.NewParserSelectIndirect(nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := sel.GetType(); got != astindirect.SelectType {
		t.Errorf("expected SelectType, got %v", got)
	}
	if sel.GetUnderlyingSymTab() == nil {
		t.Error("expected a non-nil underlying symbol table")
	}
	if next, ok := sel.Next(); ok || next != nil {
		t.Error("expected a select indirect to have no next indirect")
	}
}
