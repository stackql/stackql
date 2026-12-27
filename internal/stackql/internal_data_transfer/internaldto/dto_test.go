package internaldto_test

import (
	"errors"
	"testing"

	"github.com/lib/pq/oid"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stackql/stackql/internal/stackql/acid/binlog"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/streaming"
	"github.com/stackql/stackql/internal/stackql/typing"
)

var errTest = errors.New("test failure")

// stubCounterManager fails on the call named by failOn.
type stubCounterManager struct {
	failOn string
}

func (m stubCounterManager) result(name string, val int) (int, error) {
	if m.failOn == name {
		return 0, errTest
	}
	return val, nil
}

func (m stubCounterManager) GetCurrentGenerationID() (int, error) { return m.result("generation", 1) }
func (m stubCounterManager) GetCurrentSessionID() (int, error)    { return m.result("session", 2) }
func (m stubCounterManager) GetNextTxnID() (int, error)           { return m.result("txn", 3) }
func (m stubCounterManager) GetNextInsertID() (int, error)        { return m.result("insert", 4) }

func assertCounters(t *testing.T, tcc internaldto.TxnControlCounters, gen, ssn, txn, insert int) {
	t.Helper()
	assert.Equal(t, gen, tcc.GetGenID())
	assert.Equal(t, ssn, tcc.GetSessionID())
	assert.Equal(t, txn, tcc.GetTxnID())
	assert.Equal(t, insert, tcc.GetInsertID())
}

func TestNewTxnControlCounters(t *testing.T) {
	tcc, err := internaldto.NewTxnControlCounters(stubCounterManager{})
	require.NoError(t, err)
	assertCounters(t, tcc, 1, 2, 3, 4)

	empty, err := internaldto.NewTxnControlCounters(nil)
	require.NoError(t, err)
	assertCounters(t, empty, 0, 0, 0, 0)

	for _, step := range []string{"generation", "session", "txn", "insert"} {
		_, err = internaldto.NewTxnControlCounters(stubCounterManager{failOn: step})
		require.ErrorIs(t, err, errTest, step)
	}
}

func TestTxnControlCounters_Copies(t *testing.T) {
	original := internaldto.NewTxnControlCountersFromVals(1, 2, 3, 4)

	clone := original.Clone()
	clone.SetTxnID(30)
	assertCounters(t, clone, 1, 2, 30, 4)
	assertCounters(t, original, 1, 2, 3, 4)

	target := internaldto.NewTxnControlCountersFromVals(0, 0, 0, 0)
	target.Copy(original)
	assertCounters(t, target, 1, 2, 3, 4)
}

// Clones share the highest insert ID, so no two of them can hand out the same one.
func TestTxnControlCounters_CloneAndIncrementInsertID(t *testing.T) {
	original := internaldto.NewTxnControlCountersFromVals(1, 2, 3, 4)
	first := original.CloneAndIncrementInsertID()
	second := original.CloneAndIncrementInsertID()
	third := first.CloneAndIncrementInsertID()

	assertCounters(t, original, 1, 2, 3, 4)
	assertCounters(t, first, 1, 2, 3, 5)
	assertCounters(t, second, 1, 2, 3, 6)
	assertCounters(t, third, 1, 2, 3, 7)
}

func TestDBTable(t *testing.T) {
	hIDs := internaldto.NewHeirarchyIdentifiers("aws", "ec2", "instances", "")
	table := internaldto.NewDBTable("aws.ec2.instances.generation_1", "aws.ec2.instances", "instances", 1, hIDs)
	assert.Equal(t, "aws.ec2.instances.generation_1", table.GetName())
	assert.Equal(t, "aws.ec2.instances", table.GetNameStump())
	assert.Equal(t, "instances", table.GetBaseName())
	assert.Equal(t, 1, table.GetDiscoveryID())
	assert.Same(t, hIDs, table.GetHeirarchyIdentifiers())
	assert.Empty(t, table.GetNameSpace())
	assert.False(t, table.IsAnalytics())
	assert.Equal(t, "other", table.WithNameSpace("other").GetNameSpace())

	analytics := internaldto.NewDBTableAnalytics("cached", 2, hIDs)
	assert.True(t, analytics.IsAnalytics())
	assert.Equal(t, "cached", analytics.GetName())
	assert.Equal(t, "cached", analytics.GetNameStump())
	assert.Equal(t, "cached", analytics.GetBaseName())
}

func TestExecutorOutput_Defaults(t *testing.T) {
	empty := internaldto.NewEmptyExecutorOutput()
	assert.Nil(t, empty.GetSQLResult())
	assert.Nil(t, empty.GetOutputBody())
	assert.Nil(t, empty.GetStream())
	require.NoError(t, empty.GetError())
	assert.Empty(t, empty.GetMessages())
	assert.True(t, empty.GetRawResult().IsNil())
	_, hasRedo := empty.GetRedoLog()
	assert.False(t, hasRedo)
	_, hasUndo := empty.GetUndoLog()
	assert.False(t, hasUndo)

	require.ErrorIs(t, internaldto.NewErroneousExecutorOutput(errTest).GetError(), errTest)

	nop := internaldto.NewNopEmptyExecutorOutput([]string{"first"})
	nop.AppendMessages([]string{"second"})
	assert.Equal(t, []string{"first", "second"}, nop.GetMessages())
}

func TestExecutorOutput_Results(t *testing.T) {
	raw := map[int]map[int]interface{}{0: {0: "a"}}
	body := map[string]interface{}{"k": "v"}
	output := internaldto.NewExecutorOutput(nil, body, raw, internaldto.NewBackendMessages([]string{"m"}), nil)
	assert.Equal(t, body, output.GetOutputBody())
	assert.Equal(t, []string{"m"}, output.GetMessages())

	stream, err := output.ResultToMap()
	require.NoError(t, err)
	assert.False(t, stream.IsNil())
	result, err := stream.Read()
	require.NoError(t, err)
	rows, err := result.GetMap()
	require.NoError(t, err)
	assert.Equal(t, internaldto.RawMap(raw), rows)

	sqlStream := sqldata.NewChannelSQLResultStream(nil)
	mapStream := streaming.NewNopMapStream()
	output.SetSQLResultFn(func() sqldata.ISQLResultStream { return sqlStream })
	output.SetRawResultFn(func() internaldto.IRawResultStream { return nil })
	output.SetOutputBodyFn(func() map[string]interface{} { return nil })
	output.SetStream(mapStream)
	assert.Equal(t, sqlStream, output.GetSQLResult())
	assert.Nil(t, output.GetRawResult())
	assert.Nil(t, output.GetOutputBody())
	assert.Equal(t, mapStream, output.GetStream())
}

func TestExecutorOutput_Logs(t *testing.T) {
	redo := binlog.NewSimpleLogEntry([]byte("raw redo"), []string{"redo"})
	undo := binlog.NewSimpleLogEntry([]byte("raw undo"), []string{"undo"})

	set := internaldto.NewEmptyExecutorOutput()
	set.SetRedoLog(redo)
	set.SetUndoLog(undo)
	chained := internaldto.NewEmptyExecutorOutput().WithRedoLog(redo).WithUndoLog(undo)

	for _, output := range []internaldto.ExecutorOutput{set, chained} {
		gotRedo, ok := output.GetRedoLog()
		assert.True(t, ok)
		assert.Equal(t, redo, gotRedo)
		gotUndo, ok := output.GetUndoLog()
		assert.True(t, ok)
		assert.Equal(t, undo, gotUndo)
	}
}

func TestExecutorOutputRegister(t *testing.T) {
	register := internaldto.NewExecutorOutputRegister()
	_, ok := register.GetExecutorOutput("select")
	assert.False(t, ok)
	require.Error(t, register.SetExecutorOutput("select", internaldto.NewEmptyExecutorOutput()))

	first, err := register.GetRequest("select")
	require.NoError(t, err)
	second, err := register.GetRequest("insert")
	require.NoError(t, err)
	assert.NotEqual(t, first.GetID(), second.GetID())
	_, ok = register.GetExecutorOutput("select")
	assert.False(t, ok, "a request has no output until one is set")

	output := internaldto.NewEmptyExecutorOutput()
	require.NoError(t, register.SetExecutorOutput("select", output))
	got, ok := register.GetExecutorOutput("select")
	assert.True(t, ok)
	assert.Same(t, output, got)
	_, ok = second.GetExecutorOutput()
	assert.False(t, ok)
}

func TestNewCompletedSQLResultStream_CloseTwice(t *testing.T) {
	result := sqldata.NewSQLResult(nil, 0, 0, nil)
	stream := internaldto.NewCompletedSQLResultStream(result)
	got, _ := stream.Read()
	assert.Equal(t, result, got)
	assert.NotPanics(t, func() {
		require.NoError(t, stream.Close())
		require.NoError(t, stream.Close())
	})
}

func TestHeirarchyIdentifiers_Names(t *testing.T) {
	for _, tc := range []struct {
		provider, service, resource, method, schema string
		table, stackqlTable, dataSourceTable        string
	}{
		{"aws", "ec2", "instances", "list", "", "aws.ec2.instances", "aws.ec2.instances.list", "ec2.instances"},
		{"aws", "ec2", "instances", "", "Item", "aws.ec2.instances.Item", "aws.ec2.instances", "ec2.instances"},
		{"", "ec2", "instances", "", "", "ec2.instances", "ec2.instances", "ec2.instances"},
		{"", "ec2", "instances", "", "Item", "ec2.instances.Item", "ec2.instances", "ec2.instances"},
		{"", "", "instances", "", "", "instances", ".instances", ".instances"},
		{"aws", "ec2", "", "", "", "aws.ec2.", "aws.ec2.", "ec2"},
	} {
		hIDs := internaldto.NewHeirarchyIdentifiers(tc.provider, tc.service, tc.resource, tc.method).
			WithResponseSchemaStr(tc.schema)
		assert.Equal(t, tc.table, hIDs.GetTableName())
		assert.Equal(t, tc.stackqlTable, hIDs.GetStackQLTableName())
		assert.Equal(t, tc.dataSourceTable, hIDs.GetSQLDataSourceTableName())
		assert.Equal(t, tc.provider, hIDs.GetProviderStr())
		assert.Equal(t, tc.service, hIDs.GetServiceStr())
		assert.Equal(t, tc.resource, hIDs.GetResourceStr())
		assert.Equal(t, tc.method, hIDs.GetMethodStr())
		assert.Equal(t, tc.schema, hIDs.GetResponseSchemaStr())
	}
}

func TestHeirarchyIdentifiers_Attributes(t *testing.T) {
	hIDs := internaldto.NewHeirarchyIdentifiers("", "", "pg_class", "")
	assert.True(t, hIDs.IsPgInternalObject())
	assert.False(t, hIDs.WithProviderStr("aws").IsPgInternalObject())

	assert.False(t, hIDs.IsPhysicalTable())
	hIDs.SetIsPhysicalTable(true)
	assert.True(t, hIDs.IsPhysicalTable())
	assert.False(t, hIDs.IsMaterializedView())
	hIDs.SetIsMaterializedView(true)
	assert.True(t, hIDs.IsMaterializedView())
	assert.False(t, hIDs.ContainsNativeDBMSTable())
	hIDs.SetContainsNativeDBMSTable(true)
	assert.True(t, hIDs.ContainsNativeDBMSTable())
	hIDs.SetMethodStr("get")
	assert.Equal(t, "get", hIDs.GetMethodStr())

	ast := &sqlparser.Select{}
	hIDs.SetSubAST(ast)
	assert.Same(t, ast, hIDs.GetSubAST())

	_, ok := hIDs.GetView()
	assert.False(t, ok)
	view := internaldto.NewViewDTO("v", "select 1")
	got, ok := hIDs.WithView(view).GetView()
	assert.True(t, ok)
	assert.Same(t, view, got)
}

func TestResolveHeirarchyIdentifiers(t *testing.T) {
	stmt, err := sqlparser.Parse("select * from aws.ec2.instances.describe")
	require.NoError(t, err)
	table := stmt.(*sqlparser.Select).From[0].(*sqlparser.AliasedTableExpr).Expr.(sqlparser.TableName)
	method := internaldto.ResolveMethodTerminalHeirarchyIdentifiers(table)
	assert.Equal(t, "aws.ec2.instances.describe", method.GetStackQLTableName())
	assert.Equal(t, "describe", method.GetMethodStr())

	stmt, err = sqlparser.Parse("select * from aws.ec2.instances")
	require.NoError(t, err)
	table = stmt.(*sqlparser.Select).From[0].(*sqlparser.AliasedTableExpr).Expr.(sqlparser.TableName)
	resource := internaldto.ResolveResourceTerminalHeirarchyIdentifiers(table)
	assert.Equal(t, "aws.ec2.instances", resource.GetStackQLTableName())
	assert.Empty(t, resource.GetMethodStr())
}

func TestSubqueryDTO(t *testing.T) {
	subquery := &sqlparser.Subquery{}
	aliased := &sqlparser.AliasedTableExpr{Expr: subquery, As: sqlparser.NewTableIdent("sq")}
	dto := internaldto.NewSubqueryDTO(aliased, subquery)
	assert.Same(t, subquery, dto.GetSubquery())
	assert.Same(t, aliased, dto.GetAliasedTableExpr())
	assert.Equal(t, "sq", dto.GetAlias().String())

	got, ok := internaldto.ObtainSubqueryHeirarchyIdentifiers(dto).GetSubquery()
	assert.True(t, ok)
	assert.Same(t, dto, got)
	_, ok = internaldto.NewHeirarchyIdentifiers("", "", "", "").GetSubquery()
	assert.False(t, ok)
}

func TestRelationDTOs(t *testing.T) {
	for _, tc := range []struct {
		name           string
		relation       internaldto.RelationDTO
		namespace      string
		isMaterialized bool
		isTable        bool
	}{
		{"view", internaldto.NewViewDTO("r", "select 1"), "", false, false},
		{"materialized view", internaldto.NewMaterializedViewDTO("r", "select 1", "ns"), "ns", true, false},
		{"physical table", internaldto.NewPhysicalTableDTO("r", "select 1", "ns"), "ns", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, "r", tc.relation.GetName())
			assert.Equal(t, "select 1", tc.relation.GetRawQuery())
			assert.Equal(t, tc.namespace, tc.relation.GetNamespace())
			assert.Equal(t, tc.isMaterialized, tc.relation.IsMaterialized())
			assert.Equal(t, tc.isTable, tc.relation.IsTable())
			assert.Empty(t, tc.relation.GetColumns())
			columns := []typing.RelationalColumn{typing.NewRelationalColumn("id", "text")}
			tc.relation.SetColumns(columns)
			assert.Equal(t, columns, tc.relation.GetColumns())
			_, ok := tc.relation.Next()
			assert.False(t, ok)
		})
	}
}

// Only a view chooses an overload by its parameters; the stored relations match any.
func TestRelationDTOs_MatchOnParams(t *testing.T) {
	region := map[string]any{"region": "us-east-1"}

	view := internaldto.NewViewDTO("v", "select 1")
	_, ok := view.MatchOnParams(nil)
	assert.True(t, ok)
	view.WithRequiredParams(map[string]any{"region": nil})
	_, ok = view.MatchOnParams(nil)
	assert.False(t, ok)
	_, ok = view.MatchOnParams(map[string]any{"other": 1})
	assert.False(t, ok)
	got, ok := view.MatchOnParams(region)
	assert.True(t, ok)
	assert.Same(t, view, got)

	next := internaldto.NewViewDTO("next", "select 2")
	assert.Same(t, next, view.WithNext(next))
	got, ok = view.Next()
	assert.True(t, ok)
	assert.Same(t, next, got)

	for _, stored := range []internaldto.RelationDTO{
		internaldto.NewMaterializedViewDTO("m", "", ""),
		internaldto.NewPhysicalTableDTO("p", "", ""),
	} {
		assert.Same(t, stored, stored.WithNext(next))
		_, ok = stored.WithRequiredParams(region).MatchOnParams(nil)
		assert.True(t, ok)
		_, ok = stored.Next()
		assert.False(t, ok)
	}
}

func TestPrepareResultSetDTO(t *testing.T) {
	body := map[string]interface{}{"k": "v"}
	rowMap := map[string]map[string]interface{}{"0": {"id": 1}}
	order := []string{"id"}
	oids := []oid.Oid{oid.T_text}
	raw := map[int]map[int]interface{}{0: {0: 1}}
	msg := internaldto.NewBackendMessages([]string{"m"})

	plain := internaldto.NewPrepareResultSetDTO(body, rowMap, order, nil, errTest, msg, nil)
	assert.NotNil(t, plain.RawRows)
	assert.Empty(t, plain.RawRows)
	withRaw := internaldto.NewPrepareResultSetPlusRawDTO(body, rowMap, order, nil, errTest, msg, raw, nil)
	assert.Equal(t, raw, withRaw.RawRows)
	assert.Nil(t, withRaw.ColumnOIDs)
	withTypes := internaldto.NewPrepareResultSetPlusRawAndTypesDTO(body, rowMap, order, oids, nil, errTest, msg, raw, nil)
	assert.Equal(t, raw, withTypes.RawRows)
	assert.Equal(t, oids, withTypes.ColumnOIDs)

	for _, dto := range []internaldto.PrepareResultSetDTO{plain, withRaw, withTypes} {
		assert.Equal(t, body, dto.OutputBody)
		assert.Equal(t, rowMap, dto.RowMap)
		assert.Equal(t, order, dto.ColumnOrder)
		assert.Equal(t, msg, dto.Msg)
		require.ErrorIs(t, dto.Err, errTest)
	}
}

func TestPrepStmt(t *testing.T) {
	stmt := internaldto.NewPrepStmt("select ?", []any{1})
	assert.Equal(t, "select ?", stmt.GetRawQuery())
	assert.Equal(t, []any{1}, stmt.GetArgs())
}
