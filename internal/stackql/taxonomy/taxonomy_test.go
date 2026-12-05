package taxonomy_test

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stackql/stackql/internal/stackql/tablemetadata"
	"github.com/stackql/stackql/internal/stackql/taxonomy"
	"github.com/stackql/stackql/pkg/astformat"
)

// stubTable is a distinct, comparable ExtendedTableMetadata value.
type stubTable struct {
	tablemetadata.ExtendedTableMetadata
	name string
}

func parse(t *testing.T, sql string) sqlparser.Statement {
	t.Helper()
	stmt, err := sqlparser.Parse(sql)
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}
	return stmt
}

func aliasedExpr(t *testing.T, sql string) *sqlparser.AliasedTableExpr {
	t.Helper()
	sel, ok := parse(t, sql).(*sqlparser.Select)
	if !ok {
		t.Fatalf("%q is not a select", sql)
	}
	return sel.From[0].(*sqlparser.AliasedTableExpr)
}

func TestTblMapGetAndSet(t *testing.T) {
	a, b := &stubTable{name: "a"}, &stubTable{name: "b"}
	n1, n2 := &sqlparser.AliasedTableExpr{}, &sqlparser.AliasedTableExpr{}
	tm := taxonomy.TblMap{}
	if _, err := tm.GetTable(n1); err == nil {
		t.Fatal("miss on empty map should error")
	}
	tm.SetTable(n1, a)
	tm.SetTable(n2, b)
	if got, err := tm.GetTable(n1); err != nil || got != a {
		t.Fatalf("GetTable n1 = %v, %v", got, err)
	}
	if got, err := tm.GetTable(n2); err != nil || got != b {
		t.Fatalf("GetTable n2 = %v, %v", got, err)
	}
	if _, err := tm.GetTable(&sqlparser.AliasedTableExpr{}); err == nil {
		t.Fatal("unknown node should error")
	}
}

func TestTblMapGetTableLooseExactHit(t *testing.T) {
	a, b := &stubTable{name: "a"}, &stubTable{name: "b"}
	n1, n2 := &sqlparser.AliasedTableExpr{}, &sqlparser.AliasedTableExpr{}
	tm := taxonomy.TblMap{n1: a, n2: b}
	if got, err := tm.GetTableLoose(n2); err != nil || got != b {
		t.Fatalf("exact hit = %v, %v", got, err)
	}
}

func TestTblMapGetTableLooseByAlias(t *testing.T) {
	x := aliasedExpr(t, "select 1 from p.s.r as x")
	y := aliasedExpr(t, "select 1 from p.s.r as y")
	tx, ty := &stubTable{name: "x"}, &stubTable{name: "y"}
	tm := taxonomy.TblMap{x: tx, y: ty}
	col := func(sql string) sqlparser.SQLNode {
		return parse(t, sql).(*sqlparser.Select).SelectExprs[0]
	}
	if got, err := tm.GetTableLoose(col("select y.c from t")); err != nil || got != ty {
		t.Fatalf("alias y = %v, %v", got, err)
	}
	if got, err := tm.GetTableLoose(col("select x.c from t")); err != nil || got != tx {
		t.Fatalf("alias x = %v, %v", got, err)
	}
	if _, err := tm.GetTableLoose(col("select z.c from t")); err == nil {
		t.Fatal("unknown alias should error")
	}
	if _, err := tm.GetTableLoose(col("select c from t")); err == nil {
		t.Fatal("unqualified column with two distinct tables should error")
	}
}

func TestTblMapGetTableLooseAliasNeverFallsBack(t *testing.T) {
	x := aliasedExpr(t, "select 1 from p.s.r as x")
	tm := taxonomy.TblMap{x: &stubTable{name: "x"}}
	col := parse(t, "select z.c from t").(*sqlparser.Select).SelectExprs[0]
	if _, err := tm.GetTableLoose(col); err == nil {
		t.Fatal("a qualified column with an unknown alias must not fall back to the sole table")
	}
}

func TestTblMapGetTableLooseUnqualified(t *testing.T) {
	a := &stubTable{name: "a"}
	other := &sqlparser.AliasedTableExpr{}
	col := parse(t, "select c from t").(*sqlparser.Select).SelectExprs[0]
	if _, err := (taxonomy.TblMap{}).GetTableLoose(col); err == nil {
		t.Fatal("empty map should error")
	}
	// Two keys sharing one value count as a single unique table.
	tm := taxonomy.TblMap{&sqlparser.AliasedTableExpr{}: a, other: a}
	if got, err := tm.GetTableLoose(col); err != nil || got != a {
		t.Fatalf("single unique table = %v, %v", got, err)
	}
	// A non-column node has no alias, so it also falls back to the sole table.
	if got, err := tm.GetTableLoose(&sqlparser.Select{}); err != nil || got != a {
		t.Fatalf("non-column node = %v, %v", got, err)
	}
	tm[&sqlparser.AliasedTableExpr{}] = &stubTable{name: "b"}
	if _, err := tm.GetTableLoose(&sqlparser.Select{}); err == nil {
		t.Fatal("two unique tables should error")
	}
}

func TestGetAliasFromStatement(t *testing.T) {
	if got := taxonomy.GetAliasFromStatement(aliasedExpr(t, "select 1 from p.s.r as al")); got != "al" {
		t.Fatalf("alias = %q", got)
	}
	if got := taxonomy.GetAliasFromStatement(aliasedExpr(t, "select 1 from p.s.r")); got != "" {
		t.Fatalf("no alias = %q", got)
	}
	if got := taxonomy.GetAliasFromStatement(parse(t, "select 1")); got != "" {
		t.Fatalf("non-table node = %q", got)
	}
}

func TestGetTableNameFromStatement(t *testing.T) {
	f := astformat.DefaultSelectExprsFormatter
	for _, tc := range []struct{ sql, want string }{
		{"exec p.s.r.m", "p.s.r.m"},
		{"insert into p.s.r(a) select 1", "p.s.r"},
		{"update p.s.r set a = 1", "p.s.r"},
		{"update p.s.r as u set a = 1", "p.s.r"},
		{"update p.s.r, p.s.q set a = 1", ""},
		{"delete from p.s.r", "p.s.r"},
		{"select 1", "select 1 from dual"},
	} {
		if got := taxonomy.GetTableNameFromStatement(parse(t, tc.sql), f); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.sql, got, tc.want)
		}
	}
	if got := taxonomy.GetTableNameFromStatement(aliasedExpr(t, "select 1 from p.s.r as al"), f); got != "p.s.r" {
		t.Errorf("aliased table = %q", got)
	}
	sub := aliasedExpr(t, "select 1 from (select 2) as q")
	if got := taxonomy.GetTableNameFromStatement(sub, f); got != "(select 2 from dual)" {
		t.Errorf("subquery table = %q", got)
	}
}

// GetHIDs and GetHeirarchyFromStatement need a full HandlerContext for every
// path past node dispatch, so only the paths that never touch it are covered.
func TestGetHIDsWithoutHandlerContext(t *testing.T) {
	params := parserutil.NewParameterMap()
	for _, sql := range []string{"describe method p.s.r.m", "show tables", "select 1 from (select 2) as q limit 1"} {
		stmt := parse(t, sql)
		node := sqlparser.SQLNode(stmt)
		if sel, ok := stmt.(*sqlparser.Select); ok {
			node = sel.From[0]
		}
		hids, err := taxonomy.GetHIDs(nil, node, params, false)
		if sql[:6] == "select" {
			if err != nil || hids == nil {
				t.Errorf("%q: subquery got %v, %v", sql, hids, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%q: expected error", sql)
		}
	}
	if _, err := taxonomy.GetHeirarchyFromStatement(nil, parse(t, "show tables"), nil, false, false); err == nil {
		t.Error("GetHeirarchyFromStatement should propagate the GetHIDs error")
	}
}
