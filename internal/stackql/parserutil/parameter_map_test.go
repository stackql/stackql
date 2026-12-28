package parserutil_test

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stackql/stackql/internal/stackql/parserutil"
)

func colRef(t *testing.T, qualifier, name string) parserutil.ColumnarReference {
	t.Helper()
	col := &sqlparser.ColName{Name: sqlparser.NewColIdent(name)}
	if qualifier != "" {
		col.Qualifier = sqlparser.TableName{Name: sqlparser.NewTableIdent(qualifier)}
	}
	ref, err := parserutil.NewUnknownTypeColumnarReference(col)
	require.NoError(t, err)
	return ref
}

func paramMap(t *testing.T, refs ...parserutil.ColumnarReference) parserutil.ParameterMap {
	t.Helper()
	pm := parserutil.NewParameterMap()
	for i, ref := range refs {
		require.NoError(t, pm.Set(ref, parserutil.NewPlaceholderParameterMetadata(i)))
	}
	return pm
}

func TestColumnarReference(t *testing.T) {
	col := colRef(t, "t", "region")
	assert.Equal(t, "t.region", col.GetStringKey())
	assert.Equal(t, "t.region", col.String())
	assert.Equal(t, "t", col.Alias())
	assert.Equal(t, "region", col.Name())
	assert.Equal(t, parserutil.UnknownParam, col.SourceType())
	short, ok := col.Abbreviate()
	assert.True(t, ok)
	assert.Equal(t, "region", short)

	ident, err := parserutil.NewUnknownTypeColumnarReference(sqlparser.NewColIdent("region"))
	require.NoError(t, err)
	short, ok = ident.Abbreviate()
	assert.True(t, ok)
	for _, got := range []string{ident.GetStringKey(), ident.String(), ident.Alias(), ident.Name(), short} {
		assert.Equal(t, "region", got)
	}

	_, err = parserutil.NewUnknownTypeColumnarReference("region")
	require.Error(t, err)
}

func TestParameterMap_Lookup(t *testing.T) {
	region, zone := colRef(t, "t", "region"), colRef(t, "", "zone")
	pm := paramMap(t, region, zone)

	val, ok := pm.Get(region)
	assert.True(t, ok)
	assert.Equal(t, 0, val.GetOrdinal())
	_, ok = pm.Get(colRef(t, "t", "region"))
	assert.False(t, ok, "references are matched by identity")
	assert.True(t, pm.Contains(zone))
	assert.True(t, pm.ContainsString("t.region"))
	assert.False(t, pm.ContainsString("region"))
	assert.Len(t, pm.GetAll(), 2)
	assert.Len(t, pm.GetMap(), 2)

	matches, _ := pm.GetByString("t.region")
	require.Len(t, matches, 1)
	assert.Equal(t, region, matches[0].K)
	assert.Contains(t, pm.GetStringified(), "t.region")
	assert.Contains(t, pm.GetAbbreviatedStringified(), "region")
}

func TestParameterMap_Delete(t *testing.T) {
	region, zone := colRef(t, "t", "region"), colRef(t, "", "zone")
	pm := paramMap(t, region, zone)
	clone := pm.Clone()

	assert.True(t, pm.Delete(region))
	assert.False(t, pm.Delete(region))
	pm.DeleteByString("zone")
	assert.Empty(t, pm.GetAll())
	assert.Len(t, clone.GetAll(), 2, "a clone keeps its own entries")
}

func TestParameterMap_StringMaps(t *testing.T) {
	region, zone := colRef(t, "t", "region"), colRef(t, "", "zone")
	filter := map[string]interface{}{"region": nil}

	kept := paramMap(t, region, zone)
	kept.AndStringMap(filter)
	assert.True(t, kept.Contains(region))
	assert.False(t, kept.Contains(zone))

	remaining := paramMap(t, region, zone)
	remaining.DeleteStringMap(filter)
	assert.False(t, remaining.Contains(region))
	assert.True(t, remaining.Contains(zone))
}

// A merged entry replaces the ones whose abbreviated name it carries.
func TestParameterMap_Merge(t *testing.T) {
	qualified, plain := colRef(t, "t", "region"), colRef(t, "", "region")
	pm := paramMap(t, qualified)
	pm.Merge(nil)
	assert.True(t, pm.Contains(qualified))
	pm.Merge(paramMap(t, plain))
	assert.False(t, pm.Contains(qualified))
	assert.True(t, pm.Contains(plain))

	pm = paramMap(t, qualified)
	require.NoError(t, pm.SetIntolerant(plain, parserutil.NewPlaceholderParameterMetadata(1)))
	assert.False(t, pm.Contains(qualified))
	assert.True(t, pm.Contains(plain))
}

func TestParameterMetadata(t *testing.T) {
	parent := &sqlparser.ComparisonExpr{Operator: sqlparser.EqualStr}
	comparison := parserutil.NewComparisonParameterMetadata(parent, "us", 1)
	assert.Same(t, parent, comparison.GetParent())
	assert.Equal(t, "us", comparison.GetVal())
	assert.Equal(t, 1, comparison.GetOrdinal())
	table := sqlparser.TableName{Name: sqlparser.NewTableIdent("t")}
	require.NoError(t, comparison.SetTable(table))
	assert.Equal(t, table, comparison.GetTable())

	placeholder := parserutil.NewPlaceholderParameterMetadata(1)
	assert.Nil(t, placeholder.GetParent())
	assert.Nil(t, placeholder.GetTable())
	assert.Equal(t, struct{}{}, placeholder.GetVal())
	require.Error(t, placeholder.SetTable(table))

	assert.True(t, comparison.Equals(parserutil.NewComparisonParameterMetadata(parent, "us", 1)))
	assert.False(t, comparison.Equals(parserutil.NewComparisonParameterMetadata(parent, "eu", 1)))
	assert.False(t, comparison.Equals(placeholder))
	assert.False(t, comparison.Equals(nil))
	assert.True(t, placeholder.Equals(parserutil.NewPlaceholderParameterMetadata(1)))
	assert.False(t, placeholder.Equals(parserutil.NewPlaceholderParameterMetadata(2)))
	assert.False(t, placeholder.Equals(comparison))
	assert.False(t, placeholder.Equals(nil))
}

func TestTableExprMap(t *testing.T) {
	first := sqlparser.TableName{Name: sqlparser.NewTableIdent("a")}
	second := sqlparser.TableName{Name: sqlparser.NewTableIdent("b")}
	expr := &sqlparser.AliasedTableExpr{Expr: first}
	tables := parserutil.TableExprMap{first: expr, second: &sqlparser.AliasedTableExpr{Expr: second}}

	got, ok := tables.GetByAlias("a")
	assert.True(t, ok)
	assert.Same(t, expr, got)
	_, ok = tables.GetByAlias("c")
	assert.False(t, ok)
	assert.Equal(t, parserutil.TableExprMap{first: expr}, tables.SingleTableMap(first))
	assert.Len(t, tables.ToStringMap(), 2)
	assert.Contains(t, tables.ToStringMap(), "b")
}
