package annotatedast //nolint:testpackage // acceptable

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/astindirect"
	"github.com/stackql/stackql/internal/stackql/datasource/sql_datasource"
	"github.com/stackql/stackql/internal/stackql/drm"
	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubIndirect struct {
	astindirect.Indirect
	next astindirect.Indirect
}

func (s *stubIndirect) WithNext(n astindirect.Indirect) astindirect.Indirect {
	s.next = n
	return s
}

type stubPreparedStmtCtx struct {
	drm.PreparedStatementCtx
	repeats int
}

func (s *stubPreparedStmtCtx) GetCtrlColumnRepeats() int {
	return s.repeats
}

type stubSQLDataSource struct {
	sql_datasource.SQLDataSource
}

// ─────────────────────────────────────────────────────────────
// Core coverage test
// ─────────────────────────────────────────────────────────────
func TestAnnotatedAstCoverage(t *testing.T) {

	sql := "SELECT * FROM google.compute.instances"
	stmt, err := sqlparser.Parse(sql)
	assert.NoError(t, err)

	aa, err := NewAnnotatedAst(nil, stmt)
	assert.NoError(t, err)
	assert.NotNil(t, aa)

	// Init internal maps
	if concrete, ok := aa.(*standardAnnotatedAst); ok {
		concrete.physicalTableRefs = make(map[string]astindirect.Indirect)
		concrete.materializedViewRefs = make(map[string]astindirect.Indirect)
		concrete.tableIndirects = make(map[string]astindirect.Indirect)
		concrete.whereParamMaps = make(map[*sqlparser.Where]parserutil.ParameterMap)
	}

	// --- IsAwait ---
	t.Run("IsAwait", func(t *testing.T) {
		assert.False(t, aa.IsAwait(stmt))
		assert.False(t, aa.IsAwait(&sqlparser.Insert{}))
		assert.False(t, aa.IsAwait(&sqlparser.Exec{}))
	})

	// --- Tables / Views / Indirects ---
	t.Run("Tables_Views_Indirects", func(t *testing.T) {
		tab := sqlparser.TableName{
			Name: sqlparser.NewTableIdent("test_table"),
		}

		var ind astindirect.Indirect = nil

		aa.SetPhysicalTable(tab, ind)
		_, ok := aa.GetPhysicalTable(tab)
		assert.True(t, ok)

		aa.SetMaterializedView(tab, ind)
		_, ok = aa.GetMaterializedView(tab)
		assert.True(t, ok)

		aa.SetIndirect(tab, ind)
		assert.NotNil(t, aa.GetIndirects())
	})
}

// ─────────────────────────────────────────────────────────────
// Getter / Setter coverage
// ─────────────────────────────────────────────────────────────
func TestAnnotatedAst_GettersAndSetters(t *testing.T) {

	stmt, err := sqlparser.Parse("SELECT * FROM test.t")
	assert.NoError(t, err)

	aa, err := NewAnnotatedAst(nil, stmt)
	assert.NoError(t, err)

	// AST
	assert.Equal(t, stmt, aa.GetAST())

	// Exec indirect
	exec := &sqlparser.Exec{}
	aa.SetExecIndirect(exec, nil)
	_, ok := aa.GetExecIndirect(exec)
	assert.True(t, ok)

	// Select indirect
	sel := &sqlparser.Select{}
	aa.SetSelectIndirect(sel, nil)
	_, ok = aa.GetSelectIndirect(sel)
	assert.True(t, ok)

	// Insert rows indirect
	ins := &sqlparser.Insert{}
	aa.SetInsertRowsIndirect(ins, nil)
	_, ok = aa.GetInsertRowsIndirect(ins)
	assert.True(t, ok)

	// Where params
	where := &sqlparser.Where{}
	aa.SetWhereParamMapsEntry(where, nil)
	_, ok = aa.GetWhereParamMapsEntry(where)
	assert.True(t, ok)

	// Read only
	assert.False(t, aa.IsReadOnly())
}

// ─────────────────────────────────────────────────────────────
// Indirect + counter coverage
// ─────────────────────────────────────────────────────────────
func TestAnnotatedAst_IndirectAndCounter(t *testing.T) {

	stmt, err := sqlparser.Parse("SELECT * FROM test.t")
	assert.NoError(t, err)

	aa, err := NewAnnotatedAst(nil, stmt)
	assert.NoError(t, err)

	concrete := aa.(*standardAnnotatedAst)
	concrete.tableIndirects = make(map[string]astindirect.Indirect)

	tab := sqlparser.TableName{
		Name: sqlparser.NewTableIdent("my_table"),
	}

	aa.SetIndirect(tab, nil)
	ind, ok := aa.GetIndirect(tab)
	assert.True(t, ok)
	assert.Nil(t, ind)

	// Subquery counter
	assert.Equal(t, 0, concrete.GetSubequeryTableCount())
}

func TestAnnotatedAst_IsAwaitAllNodeTypes(t *testing.T) {
	aa, err := NewAnnotatedAst(nil, &sqlparser.Select{})
	require.NoError(t, err)

	awaitComments := sqlparser.Comments{[]byte("/*+ AWAIT */")}
	otherComments := sqlparser.Comments{[]byte("/*+ SHOWRESULTS */")}

	assert.True(t, aa.IsAwait(&sqlparser.Exec{Comments: awaitComments}))
	assert.False(t, aa.IsAwait(&sqlparser.Exec{Comments: otherComments}))
	assert.True(t, aa.IsAwait(&sqlparser.Insert{Comments: awaitComments}))
	assert.False(t, aa.IsAwait(&sqlparser.Insert{Comments: otherComments}))
	assert.True(t, aa.IsAwait(&sqlparser.Update{Comments: awaitComments}))
	assert.False(t, aa.IsAwait(&sqlparser.Update{}))
	assert.True(t, aa.IsAwait(&sqlparser.Delete{Comments: awaitComments}))
	assert.False(t, aa.IsAwait(&sqlparser.Delete{}))
	assert.False(t, aa.IsAwait(&sqlparser.Begin{}))
}

func TestAnnotatedAst_SubqueryTableCount(t *testing.T) {
	const expectedRepeats = 2

	aa, err := NewAnnotatedAst(nil, &sqlparser.Select{})
	require.NoError(t, err)

	subq := &astindirect.Subquery{}
	subq.SetSelectContext(&stubPreparedStmtCtx{repeats: expectedRepeats})
	aa.SetIndirect(sqlparser.TableName{Name: sqlparser.NewTableIdent("subq")}, subq)
	aa.SetIndirect(sqlparser.TableName{Name: sqlparser.NewTableIdent("other")}, &stubIndirect{})

	assert.Equal(t, expectedRepeats, aa.GetSubequeryTableCount())
}

func TestAnnotatedAst_GetInsertRowsIndirect(t *testing.T) {
	aa, err := NewAnnotatedAst(nil, &sqlparser.Select{})
	require.NoError(t, err)
	concrete := aa.(*standardAnnotatedAst)

	sel := &sqlparser.Select{}
	selInd := &stubIndirect{}
	aa.SetSelectIndirect(sel, selInd)

	got, ok := aa.GetInsertRowsIndirect(&sqlparser.Insert{Rows: sel})
	assert.True(t, ok)
	assert.Same(t, selInd, got)

	union := &sqlparser.Union{}
	unionInd := &stubIndirect{}
	concrete.unionIndirectCache[union] = unionInd

	got, ok = aa.GetInsertRowsIndirect(&sqlparser.Insert{Rows: union})
	assert.True(t, ok)
	assert.Same(t, unionInd, got)

	got, ok = aa.GetInsertRowsIndirect(&sqlparser.Insert{Rows: &sqlparser.ParenSelect{}})
	assert.False(t, ok)
	assert.Nil(t, got)

	got, ok = aa.GetInsertRowsIndirect(&sqlparser.Insert{Rows: sqlparser.Values{}})
	assert.False(t, ok)
	assert.Nil(t, got)
}

func TestAnnotatedAst_IndirectNodeVariantsAndChaining(t *testing.T) {
	aa, err := NewAnnotatedAst(nil, &sqlparser.Select{})
	require.NoError(t, err)

	tbl := sqlparser.TableName{Name: sqlparser.NewTableIdent("tbl")}
	aliasExpr := &sqlparser.AliasedTableExpr{Expr: tbl, As: sqlparser.NewTableIdent("t")}
	ddl := &sqlparser.DDL{Table: sqlparser.TableName{Name: sqlparser.NewTableIdent("ddl_tbl")}}
	rmv := &sqlparser.RefreshMaterializedView{ViewName: sqlparser.TableName{Name: sqlparser.NewTableIdent("mv_tbl")}}

	first, second := &stubIndirect{}, &stubIndirect{}
	aa.SetIndirect(tbl, first)
	aa.SetIndirect(tbl, second)
	assert.Same(t, second, first.next)

	got, ok := aa.GetIndirect(aliasExpr)
	assert.True(t, ok)
	assert.Same(t, first, got)

	aliasFirst, aliasSecond := &stubIndirect{}, &stubIndirect{}
	aa.SetIndirect(aliasExpr, aliasFirst)
	aa.SetIndirect(aliasExpr, aliasSecond)
	assert.Same(t, aliasSecond, aliasFirst.next)
	got, ok = aa.GetIndirect(aliasExpr)
	assert.True(t, ok)
	assert.Same(t, aliasFirst, got)

	ddlFirst, ddlSecond := &stubIndirect{}, &stubIndirect{}
	aa.SetIndirect(ddl, ddlFirst)
	aa.SetIndirect(ddl, ddlSecond)
	assert.Same(t, ddlSecond, ddlFirst.next)
	got, ok = aa.GetIndirect(ddl)
	assert.True(t, ok)
	assert.Same(t, ddlFirst, got)

	rmvFirst, rmvSecond := &stubIndirect{}, &stubIndirect{}
	aa.SetIndirect(rmv, rmvFirst)
	aa.SetIndirect(rmv, rmvSecond)
	assert.Same(t, rmvSecond, rmvFirst.next)
	got, ok = aa.GetIndirect(rmv)
	assert.True(t, ok)
	assert.Same(t, rmvFirst, got)

	aa.SetIndirect(&sqlparser.Begin{}, &stubIndirect{})
	got, ok = aa.GetIndirect(&sqlparser.Begin{})
	assert.False(t, ok)
	assert.Nil(t, got)
}

func TestAnnotatedAst_MaterializedViewAndPhysicalTableVariants(t *testing.T) {
	aa, err := NewAnnotatedAst(nil, &sqlparser.Select{})
	require.NoError(t, err)
	concrete := aa.(*standardAnnotatedAst)
	concrete.physicalTableRefs = make(map[string]astindirect.Indirect)

	tbl := sqlparser.TableName{Name: sqlparser.NewTableIdent("tbl")}
	aliasExpr := &sqlparser.AliasedTableExpr{Expr: tbl, As: sqlparser.NewTableIdent("a")}
	baseInd, mvInd, physInd := &stubIndirect{}, &stubIndirect{}, &stubIndirect{}
	aa.SetIndirect(tbl, baseInd)

	got, ok := aa.GetMaterializedView(aliasExpr)
	assert.True(t, ok)
	assert.Same(t, baseInd, got)
	aa.SetMaterializedView(aliasExpr, mvInd)
	got, ok = aa.GetMaterializedView(aliasExpr)
	assert.True(t, ok)
	assert.Same(t, mvInd, got)
	aa.SetMaterializedView(&sqlparser.Begin{}, mvInd)
	_, ok = aa.GetMaterializedView(&sqlparser.Begin{})
	assert.False(t, ok)

	got, ok = aa.GetPhysicalTable(aliasExpr)
	assert.True(t, ok)
	assert.Same(t, baseInd, got)
	aa.SetPhysicalTable(aliasExpr, physInd)
	got, ok = aa.GetPhysicalTable(aliasExpr)
	assert.True(t, ok)
	assert.Same(t, physInd, got)
	aa.SetPhysicalTable(&sqlparser.Begin{}, physInd)
	_, ok = aa.GetPhysicalTable(&sqlparser.Begin{})
	assert.False(t, ok)
}

func TestAnnotatedAst_SQLDataSource(t *testing.T) {
	aa, err := NewAnnotatedAst(nil, &sqlparser.Select{})
	require.NoError(t, err)

	tbl := sqlparser.TableName{Name: sqlparser.NewTableIdent("ds_tbl")}
	aliasExpr := &sqlparser.AliasedTableExpr{Expr: tbl, As: sqlparser.NewTableIdent("d")}
	ds := &stubSQLDataSource{}

	aa.SetSQLDataSource(tbl, ds)
	aa.SetSQLDataSource(&sqlparser.Begin{}, ds)

	got, ok := aa.GetSQLDataSource(tbl)
	assert.True(t, ok)
	assert.Same(t, ds, got)

	got, ok = aa.GetSQLDataSource(aliasExpr)
	assert.True(t, ok)
	assert.Same(t, ds, got)

	got, ok = aa.GetSQLDataSource(&sqlparser.Begin{})
	assert.False(t, ok)
	assert.Nil(t, got)
}
