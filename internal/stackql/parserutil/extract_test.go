package parserutil_test

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stackql/stackql/pkg/astformat"
)

func parse[T sqlparser.Statement](t *testing.T, query string) T {
	t.Helper()
	stmt, err := sqlparser.Parse(query)
	require.NoError(t, err, query)
	typed, ok := stmt.(T)
	require.True(t, ok, "%s parsed as %T", query, stmt)
	return typed
}

func selectExpr(t *testing.T, expr string) *sqlparser.AliasedExpr {
	t.Helper()
	sel := parse[*sqlparser.Select](t, "select "+expr+" from t")
	aliased, ok := sel.SelectExprs[0].(*sqlparser.AliasedExpr)
	require.True(t, ok)
	return aliased
}

func TestInferColNameFromExpr(t *testing.T) {
	for _, tc := range []struct {
		expr, name, decorated string
		isAggregate           bool
	}{
		{"t.id", "id", `t."id"`, false},
		{"id as x", "id", `"id" AS "x"`, false},
		{"count(id) as c", "id", `count("id") AS "c"`, true},
		{"sum(id)", "id", `sum("id")`, true},
		{"upper(id)", "id", `upper("id")`, false},
		{"group_concat(id) as ids", "id", `group_concat("id")`, true},
		{"substr(id, 1, 2) as s", "id", `substr("id", 1, 2) AS "s"`, false},
		{"cast(id as signed) as n", "", `CAST("id" AS signed) AS "n"`, false},
		{"'lit' as l", "l", `'lit' AS "l"`, false},
		{"1", "", "1", false},
		{"1.5 as f", "f", `1.5 AS "f"`, false},
		{"id = 1 as eq", "id", `"id" = 1 AS "eq"`, false},
		{"1 = id as eq", "eq", `1 = "id" AS "eq"`, false},
		{"case id when 1 then 'a' end as c", "id", `case "id" when 1 then 'a' end AS "c"`, false},
		{"case when id = 1 then 'a' end as c", "id", `case when "id" = 1 then 'a' end AS "c"`, false},
		{"case when true then 'a' else id end as c", "id", `case when true then 'a' else "id" end AS "c"`, false},
		{"id + 1 as inc", "", `"id" + 1 AS "inc"`, false},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := parserutil.InferColNameFromExpr(selectExpr(t, tc.expr), astformat.DefaultSelectExprsFormatter)
			require.NoError(t, err)
			assert.Equal(t, tc.name, got.Name)
			assert.Equal(t, tc.decorated, got.DecoratedColumn)
			assert.Equal(t, tc.isAggregate, got.IsAggregateExpr)
		})
	}
}

func TestExtractSelectColumnNames(t *testing.T) {
	sel := parse[*sqlparser.Select](t, "select *, t.id, name as n from t")
	cols, err := parserutil.ExtractSelectColumnNames(sel, astformat.DefaultSelectExprsFormatter)
	require.NoError(t, err)
	require.Len(t, cols, 2)
	assert.Equal(t, "id", cols[0].Name)
	assert.Equal(t, "t", cols[0].Qualifier)
	assert.True(t, cols[0].IsColumn)
	assert.Equal(t, "n", cols[1].Alias)
}

func TestExtractLHSTable(t *testing.T) {
	fn := func(expr string) *sqlparser.FuncExpr {
		f, ok := selectExpr(t, expr).Expr.(*sqlparser.FuncExpr)
		require.True(t, ok)
		return f
	}
	col, ok := parserutil.ExtractLHSTable(fn("json_extract(t.props, '$.id')"))
	assert.True(t, ok)
	assert.Equal(t, "t.props", col.GetRawVal())
	_, ok = parserutil.ExtractLHSTable(fn("upper('a')"))
	assert.False(t, ok)
	_, ok = parserutil.ExtractLHSTable(nil)
	assert.False(t, ok)
}

func TestExtractAliasedValColumnData(t *testing.T) {
	for expr, want := range map[string]interface{}{"'a' as x": "a", "7 as x": 7, "1.5 as x": 1.5} {
		got, err := parserutil.ExtractAliasedValColumnData(selectExpr(t, expr))
		require.NoError(t, err)
		assert.Equal(t, map[string]interface{}{"x": want}, got)
	}
	_, err := parserutil.ExtractAliasedValColumnData(selectExpr(t, "id as x"))
	require.Error(t, err)
}

func TestExtractStringRepresentationOfValueColumn(t *testing.T) {
	assert.Empty(t, parserutil.ExtractStringRepresentationOfValueColumn(nil))
	assert.Equal(t, "'a'", parserutil.ExtractStringRepresentationOfValueColumn(sqlparser.NewStrVal([]byte("a"))))
	assert.Equal(t, "7", parserutil.ExtractStringRepresentationOfValueColumn(sqlparser.NewIntVal([]byte("7"))))
	assert.Equal(t, "ff", parserutil.ExtractStringRepresentationOfValueColumn(sqlparser.NewHexVal([]byte("ff"))))
}

func TestExtractInsertValColumns(t *testing.T) {
	insert := parse[*sqlparser.Insert](t, "insert into t(a, b, c) values ('x', 1, 1.5), ('y', 2, 2.5)")
	want := map[int]map[int]interface{}{0: {0: "x", 1: 1, 2: 1.5}, 1: {0: "y", 1: 2, 2: 2.5}}
	got, nonVals, err := parserutil.ExtractInsertValColumns(insert)
	require.NoError(t, err)
	assert.Zero(t, nonVals)
	assert.Equal(t, want, got)
	got, _, err = parserutil.ExtractInsertValColumnsPlusPlaceHolders(insert)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, nonVals, err = parserutil.ExtractInsertValColumns(
		parse[*sqlparser.Insert](t, "insert into t(a, b, c) select 'x', 2, true"))
	require.NoError(t, err)
	assert.Zero(t, nonVals)
	assert.Equal(t, map[int]map[int]interface{}{0: {0: "x", 1: 2, 2: sqlparser.BoolVal(true)}}, got)

	_, nonVals, err = parserutil.ExtractInsertValColumns(
		parse[*sqlparser.Insert](t, "insert into t(a, b) select 'x', id from u"))
	require.NoError(t, err)
	assert.Equal(t, 1, nonVals)

	_, _, err = parserutil.ExtractInsertValColumns(&sqlparser.Insert{Rows: &sqlparser.Union{}})
	require.Error(t, err)
}

func TestExtractValuesColumnData_Errors(t *testing.T) {
	for name, val := range map[string]*sqlparser.SQLVal{
		"integer out of range": sqlparser.NewIntVal([]byte("99999999999999999999")),
		"malformed float":      sqlparser.NewFloatVal([]byte("1.5.5")),
		"unsupported type":     sqlparser.NewHexVal([]byte("ff")),
	} {
		_, _, err := parserutil.ExtractValuesColumnData(sqlparser.Values{sqlparser.ValTuple{val}})
		require.Error(t, err, name)
	}
}

func TestExtractSelectValColumns(t *testing.T) {
	cols, nonVals := parserutil.ExtractSelectValColumns(parse[*sqlparser.Select](t, "select 1 as a, now() as f"))
	assert.Zero(t, nonVals)
	assert.Equal(t, 1, cols[0]["a"])
	assert.IsType(t, &sqlparser.FuncExpr{}, cols[1]["f"])

	cols, nonVals = parserutil.ExtractSelectValColumns(
		parse[*sqlparser.Select](t, "select 1 as a, upper(b) as f, a or b, * from t"))
	assert.Equal(t, 3, nonVals)
	assert.Equal(t, 1, cols[0]["a"])

	cols, nonVals = parserutil.ExtractSelectValColumns(parse[*sqlparser.Select](t, "select 1, 2 from t where a = 1"))
	assert.Equal(t, 2, nonVals)
	assert.Empty(t, cols)
}

func TestExtractUpdateValColumns(t *testing.T) {
	vals, nonVals, err := parserutil.ExtractUpdateValColumns(
		parse[*sqlparser.Update](t, `update t set a = 'x', b = string('y'), c = json('{}') where region = 'us' and n > 1`))
	require.NoError(t, err)
	assert.Empty(t, nonVals)
	byName := make(map[string]interface{})
	for col, val := range vals {
		byName[col.Name.GetRawVal()] = val
	}
	require.Len(t, byName, 4)
	assert.Equal(t, "x", byName["a"])
	assert.IsType(t, &sqlparser.FuncExpr{}, byName["b"])
	assert.IsType(t, &sqlparser.FuncExpr{}, byName["c"])
	assert.Equal(t, "us", byName["region"])

	for _, query := range []string{
		"update t set a = (select 1)",
		"update t set a = string(b)",
		"update t set a = upper('x')",
		"update t set a = b",
		"update t set a = 'x' where region = other",
		"update t set a = 'x' where region = upper('us')",
		"update t set a = 'x' where 'us' = region",
	} {
		_, _, err = parserutil.ExtractUpdateValColumns(parse[*sqlparser.Update](t, query))
		require.Error(t, err, query)
	}
}

func TestExtractSleepDuration(t *testing.T) {
	got, err := parserutil.ExtractSleepDuration(&sqlparser.Sleep{Duration: sqlparser.NewIntVal([]byte("50"))})
	require.NoError(t, err)
	assert.Equal(t, 50, got)
	for _, sleep := range []*sqlparser.Sleep{nil, {}, {Duration: sqlparser.NewStrVal([]byte("50"))}} {
		_, err = parserutil.ExtractSleepDuration(sleep)
		require.Error(t, err)
	}
}

func TestExtractTableName(t *testing.T) {
	sel := parse[*sqlparser.Select](t, "select a from aws.ec2.instances")
	name, err := parserutil.ExtractSingleTableFromTableExprs(sel.From)
	require.NoError(t, err)
	assert.Equal(t, "aws.ec2.instances", name.GetRawVal())
	table, err := parserutil.TableFromSelectNode(sel)
	require.NoError(t, err)
	assert.Equal(t, *name, table)

	_, err = parserutil.ExtractSingleTableFromTableExprs(nil)
	require.Error(t, err)
	for _, query := range []string{"select a from (select 1 as a) s", "select a from t join u on t.id = u.id"} {
		sel = parse[*sqlparser.Select](t, query)
		_, err = parserutil.ExtractTableNameFromTableExpr(sel.From[0])
		require.Error(t, err, query)
		_, err = parserutil.TableFromSelectNode(sel)
		require.Error(t, err, query)
	}
	_, err = parserutil.TableFromSelectNode(parse[*sqlparser.Select](t, "select a from t, u"))
	require.Error(t, err)
}

func TestDDLClassification(t *testing.T) {
	type flags struct{ createMaterialized, dropMaterialized, createTable, createTemp, dropTable bool }
	for query, want := range map[string]flags{
		"create materialized view v as select 1 as a": {createMaterialized: true},
		"drop materialized view v":                    {dropMaterialized: true},
		"create table t (a text)":                     {createTable: true},
		"create temporary table t (a text)":           {createTable: true, createTemp: true},
		"drop table t":                                {dropTable: true},
		"create view v as select 1 as a":              {},
		"select 1":                                    {},
	} {
		stmt, err := sqlparser.Parse(query)
		require.NoError(t, err, query)
		assert.Equal(t, want, flags{
			createMaterialized: parserutil.IsCreateMaterializedView(stmt),
			dropMaterialized:   parserutil.IsDropMaterializedView(stmt),
			createTable:        parserutil.IsCreatePhysicalTable(stmt),
			createTemp:         parserutil.IsCreateTemporaryPhysicalTable(stmt),
			dropTable:          parserutil.IsDropPhysicalTable(stmt),
		}, query)
	}
}

func TestRenderDDL(t *testing.T) {
	spec, err := parserutil.RenderDDLTableSpecStmt(parse[*sqlparser.DDL](t, "create table t (a text, b integer)"))
	require.NoError(t, err)
	assert.Contains(t, spec, "a text")
	assert.Contains(t, spec, "b integer")
	assert.NotContains(t, spec, `"`)
	_, err = parserutil.RenderDDLTableSpecStmt(nil)
	require.Error(t, err)

	view := parse[*sqlparser.DDL](t, "create view v as select a from t")
	assert.Equal(t, `select "a" from t`, parserutil.RenderDDLSelectStmt(view))
	stmt, ok := parserutil.ExtractSelectStatmentFromDDL(view)
	assert.True(t, ok)
	assert.Equal(t, view.SelectStatement, stmt)
	_, ok = parserutil.ExtractSelectStatmentFromDDL(parse[*sqlparser.DDL](t, "drop table t"))
	assert.False(t, ok)

	refresh := &sqlparser.RefreshMaterializedView{ImplicitSelect: parse[*sqlparser.Select](t, "select a from t")}
	assert.Equal(t, "select a from t", parserutil.RenderRefreshMaterializedViewSelectStmt(refresh))
}

func TestIsInsertRowsDynamic(t *testing.T) {
	for query, want := range map[string]bool{
		"insert into t(a) values (1)":                  false,
		"insert into t(a) select 1":                    false,
		"insert into t(a) select a from u where b = 1": true,
	} {
		assert.Equal(t, want, parserutil.IsInsertRowsDynamic(parse[*sqlparser.Insert](t, query)), query)
	}
	assert.True(t, parserutil.IsInsertRowsDynamic(&sqlparser.Insert{Rows: &sqlparser.Union{}}))
}
