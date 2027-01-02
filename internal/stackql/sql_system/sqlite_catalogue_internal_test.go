package sql_system

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/lib/pq/oid"
	"github.com/stretchr/testify/require"

	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
	"github.com/stackql/stackql/internal/stackql/typing"
)

// The tests below run the SQLite system against a real embedded database in a
// temporary directory, so they cover the catalogue SQL and not just its text.

type sqliteTestOptions struct {
	cacheLikeString string
	authCfg         map[string]*dto.AuthCtx
	exportNamespace string
}

func newSQLiteTestSystem(t *testing.T, opts sqliteTestOptions) (SQLSystem, sqlengine.SQLEngine) {
	t.Helper()
	sqlCfg, err := dto.GetSQLBackendCfg(`{"dsn":"file:` + filepath.ToSlash(filepath.Join(t.TempDir(), "stackql.db")) + `"}`)
	require.NoError(t, err)
	eng, err := sqlengine.NewSQLEngine(sqlengine.Config{DBEngine: sqlCfg.DBEngine, DSN: sqlCfg.GetDSN()})
	require.NoError(t, err)
	db, err := eng.GetDB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	sys, err := NewSQLSystem(
		eng,
		opts.cacheLikeString,
		sqlCfg,
		opts.authCfg,
		mustTypingConfig(t, constants.SQLDialectSQLite3),
		opts.exportNamespace,
	)
	require.NoError(t, err)
	require.Equal(t, constants.SQLDialectSQLite3, sys.GetName())
	return sys, eng
}

func mustExec(t *testing.T, eng sqlengine.SQLEngine, query string) {
	t.Helper()
	_, err := eng.Exec(query)
	require.NoError(t, err, query)
}

// queryColumn returns the values of a query that selects a single text column.
func queryColumn(t *testing.T, eng sqlengine.SQLEngine, query string, args ...any) []string {
	t.Helper()
	rows, err := eng.Query(query, args...)
	require.NoError(t, err, query)
	defer rows.Close()
	values := []string{}
	for rows.Next() {
		var value string
		require.NoError(t, rows.Scan(&value))
		values = append(values, value)
	}
	require.NoError(t, rows.Err())
	return values
}

func tableExists(t *testing.T, eng sqlengine.SQLEngine, name string) bool {
	t.Helper()
	return len(queryColumn(t, eng, `select name from sqlite_schema where type = 'table' and name = ?`, name)) == 1
}

type catalogueColumn struct {
	name    string
	colType string
	width   int
	oid     oid.Oid
}

func describeColumns(t *testing.T, columns []typing.RelationalColumn) []catalogueColumn {
	t.Helper()
	described := make([]catalogueColumn, 0, len(columns))
	for _, column := range columns {
		columnOID, ok := column.GetOID()
		require.True(t, ok, "column %q has no oid", column.GetName())
		described = append(described, catalogueColumn{column.GetName(), column.GetType(), column.GetWidth(), columnOID})
	}
	return described
}

func peopleColumns() []typing.RelationalColumn {
	return []typing.RelationalColumn{
		typing.NewRelationalColumn("note", "text"),
		typing.NewRelationalColumn("id", "integer").WithWidth(8).WithOID(oid.T_int8),
	}
}

const (
	peopleDDL  = `CREATE TABLE "people" (note TEXT, id INTEGER)`
	peopleRows = `select id || ':' || note from "people" order by id`
)

func TestSQLitePhysicalTableLifecycle(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{})
	_, ok := sys.GetPhysicalTableByName("people")
	require.False(t, ok, "table must not be catalogued before it is created")

	require.NoError(t, sys.CreatePhysicalTable("people", peopleColumns(), peopleDDL, false))
	table, ok := sys.GetPhysicalTableByName("people")
	require.True(t, ok)
	require.Equal(t, "people", table.GetName())
	require.Equal(t, peopleDDL, table.GetRawQuery())
	require.True(t, table.IsTable())
	// Columns come back in declaration order; text (25) is the fallback oid.
	require.Equal(t, []catalogueColumn{
		{"note", "text", 0, oid.T_text},
		{"id", "integer", 8, oid.T_int8},
	}, describeColumns(t, table.GetColumns()))

	require.NoError(t, sys.InsertIntoPhysicalTable("people", "(id, note)", "select ?, ?", 7, "first"))
	require.NoError(t, sys.InsertIntoPhysicalTable("people", "(id, note)", "values (8, 'second')"))
	require.Equal(t, []string{"7:first", "8:second"}, queryColumn(t, eng, peopleRows))
	require.Error(t, sys.InsertIntoPhysicalTable("people", "(missing)", "select 1"))

	require.NoError(t, sys.DropPhysicalTable("people", false))
	require.False(t, tableExists(t, eng, "people"))
	_, ok = sys.GetPhysicalTableByName("people")
	require.False(t, ok)
	require.ErrorContains(t, sys.DropPhysicalTable("people", false), "table 'people' does not exist")
	require.NoError(t, sys.DropPhysicalTable("people", true))

	// The drop clears the column catalogue too, so the name can be reused.
	require.NoError(t, sys.CreatePhysicalTable("people", peopleColumns(), peopleDDL, false))
}

func TestSQLiteFailedPhysicalTableCreateLeavesNoCatalogueEntry(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{})
	require.Error(t, sys.CreatePhysicalTable("people", peopleColumns(), "CREATE TABLE", false))
	require.Empty(t, queryColumn(t, eng,
		`select column_name from "__iql__.tables.columns" where table_name = 'people'`))
	require.NoError(t, sys.CreatePhysicalTable("people", peopleColumns(), peopleDDL, false))
}

func TestSQLiteMaterializedViewLifecycle(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{})
	require.NoError(t, sys.CreatePhysicalTable("people", peopleColumns(), peopleDDL, false))
	require.NoError(t, sys.InsertIntoPhysicalTable("people", "(id, note)", "values (1, 'a'), (2, 'b')"))

	// The name needs quoting, which every statement on the backing table must do.
	const (
		name     = `recent "people"`
		viewRows = `select id || ':' || note from "recent ""people""" order by id`
		viewDDL  = "create materialized view as written by the user"
		query    = "select note, id from people where id > ?"
	)
	require.NoError(t, sys.CreateMaterializedView(name, peopleColumns(), viewDDL, false, query, 1))
	view, ok := sys.GetMaterializedViewByName(name)
	require.True(t, ok)
	require.Equal(t, name, view.GetName())
	require.Equal(t, viewDDL, view.GetRawQuery())
	require.True(t, view.IsMaterialized())
	require.Equal(t, []catalogueColumn{
		{"note", "text", 0, oid.T_text},
		{"id", "integer", 8, oid.T_int8},
	}, describeColumns(t, view.GetColumns()))
	require.Equal(t, []string{"2:b"}, queryColumn(t, eng, viewRows))

	require.NoError(t, sys.InsertIntoPhysicalTable("people", "(id, note)", "values (3, 'c')"))
	require.Equal(t, []string{"2:b"}, queryColumn(t, eng, viewRows), "rows are stored until the next refresh")
	require.NoError(t, sys.RefreshMaterializedView(name, peopleColumns(), query, 0))
	require.Equal(t, []string{"1:a", "2:b", "3:c"}, queryColumn(t, eng, viewRows))

	require.Error(t, sys.RefreshMaterializedView(name, peopleColumns(), "select note, id from missing"))
	require.Equal(t, []string{"1:a", "2:b", "3:c"}, queryColumn(t, eng, viewRows), "a failed refresh keeps the rows")

	require.NoError(t, sys.DropMaterializedView(name))
	require.False(t, tableExists(t, eng, name))
	_, ok = sys.GetMaterializedViewByName(name)
	require.False(t, ok)
	require.ErrorContains(t, sys.DropMaterializedView(name), "does not exist")
	require.NoError(t, sys.CreateMaterializedView(name, peopleColumns(), viewDDL, true, query, 2))
	require.Equal(t, []string{"3:c"}, queryColumn(t, eng, viewRows))
}

func TestSQLiteFailedMaterializedViewCreateLeavesNothingBehind(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{})
	require.Error(t, sys.CreateMaterializedView("mv", peopleColumns(), "ddl", false, "select note, id from missing"))
	require.False(t, tableExists(t, eng, "mv"))
	require.Empty(t, queryColumn(t, eng,
		`select column_name from "__iql__.materialized_views.columns" where view_name = 'mv'`))
	_, ok := sys.GetMaterializedViewByName("mv")
	require.False(t, ok)
}

func TestSQLiteDropRefusesRelationsOutsideTheCatalogue(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{})
	const cacheTable = "prov.svc.rsc.generation_1"
	mustExec(t, eng, `CREATE TABLE "`+cacheTable+`" (id integer)`)
	for _, name := range []string{cacheTable, "__iql__.views"} {
		require.ErrorContains(t, sys.DropPhysicalTable(name, false), "does not exist")
		require.NoError(t, sys.DropPhysicalTable(name, true))
		require.ErrorContains(t, sys.DropMaterializedView(name), "does not exist")
		require.True(t, tableExists(t, eng, name), "%s must survive", name)
	}
}

func TestSQLiteViewLifecycle(t *testing.T) {
	sys, _ := newSQLiteTestSystem(t, sqliteTestOptions{})
	_, ok := sys.GetViewByName("repos")
	require.False(t, ok)

	require.NoError(t, sys.CreateView("repos", "select 1", false, nil))
	require.Error(t, sys.CreateView("repos", "select 2", false, nil), "replacing needs to be asked for")
	view, ok := sys.GetViewByName("repos")
	require.True(t, ok)
	require.Equal(t, "repos", view.GetName())
	require.Equal(t, "select 1", view.GetRawQuery())

	require.NoError(t, sys.CreateView("repos", "select 2", true, nil))
	view, ok = sys.GetViewByName("repos")
	require.True(t, ok)
	require.Equal(t, "select 2", view.GetRawQuery())

	require.NoError(t, sys.DropView("repos"))
	_, ok = sys.GetViewByName("repos")
	require.False(t, ok)
}

func TestSQLiteViewsAreSelectedByRequiredParameters(t *testing.T) {
	sys, _ := newSQLiteTestSystem(t, sqliteTestOptions{})
	require.NoError(t, sys.CreateView("repos_by_org", "select by org", false, []string{"org", "region"}))
	_, ok := sys.GetViewByNameAndParameters("repos", nil)
	require.False(t, ok, "the only candidate needs parameters")
	require.NoError(t, sys.CreateView("repos", "select all", false, nil))

	view, ok := sys.GetViewByNameAndParameters("repos", nil)
	require.True(t, ok)
	require.Equal(t, "repos", view.GetName())
	view, ok = sys.GetViewByNameAndParameters("repos_by_org", map[string]any{"org": "stackql", "region": "x"})
	require.True(t, ok)
	require.Equal(t, "select by org", view.GetRawQuery())
	_, ok = sys.GetViewByNameAndParameters("repos_by_org", map[string]any{"org": "stackql"})
	require.False(t, ok, "a required parameter is missing")
	_, ok = sys.GetViewByNameAndParameters("missing", nil)
	require.False(t, ok)

	view, ok = sys.GetViewByName("repos")
	require.True(t, ok)
	next, ok := view.Next()
	require.True(t, ok, "the parameterised variant is chained to the plain view")
	require.Equal(t, "repos_by_org", next.GetName())
}

func TestSQLiteGCPurgeCacheDropsOnlyCacheTables(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{cacheLikeString: "stackql_analytics_%"})
	const (
		cacheTable = "stackql_analytics_prov.svc.rsc.generation_1"
		userTable  = "stackql_analytics_people"
		userView   = "stackql_analytics_summary"
		otherTable = "prov.svc.rsc.generation_1"
	)
	mustExec(t, eng, `CREATE TABLE "`+cacheTable+`" (id integer)`)
	mustExec(t, eng, `CREATE TABLE "`+otherTable+`" (id integer)`)
	require.NoError(t, sys.CreatePhysicalTable(
		userTable, peopleColumns(), `CREATE TABLE "`+userTable+`" (note TEXT, id INTEGER)`, false))
	require.NoError(t, sys.CreateMaterializedView(userView, peopleColumns(), "ddl", false, "select 'a', 1"))

	require.NoError(t, sys.GCPurgeCache())
	require.False(t, tableExists(t, eng, cacheTable))
	for _, name := range []string{userTable, userView, otherTable, "__iql__.tables"} {
		require.True(t, tableExists(t, eng, name), "%s must survive", name)
	}
}

func TestSQLiteCacheTableLookups(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{})
	ids := internaldto.NewHeirarchyIdentifiers("prov", "svc", "rsc", "")
	table, err := sys.GetTable(ids, 2)
	require.NoError(t, err)
	require.Equal(t, "prov.svc.rsc.generation_2", table.GetName())
	require.Equal(t, "prov.svc.rsc", table.GetNameStump())
	require.Equal(t, 2, table.GetDiscoveryID())

	for _, name := range []string{"prov.svc.rsc.generation_1", table.GetName(), "prov.svc.other.generation_3"} {
		mustExec(t, eng, `CREATE TABLE "`+name+`" (id integer, modified text, iql_insert_encoded text)`)
	}
	current, err := sys.GetCurrentTable(ids)
	require.NoError(t, err)
	require.Equal(t, table.GetName(), current.GetName())
	require.Equal(t, 2, current.GetDiscoveryID())

	mustExec(t, eng, `INSERT INTO "prov.svc.rsc.generation_2" VALUES
		(1, '2026-10-02 00:00:00', 'req-a'), (2, '2026-10-01 12:30:00', 'req-a'), (3, '2026-09-01 00:00:00', 'req-b')`)
	require.True(t, sys.IsTablePresent(table.GetName(), "req-a", ""))
	require.False(t, sys.IsTablePresent(table.GetName(), "req-c", ""), "no rows for this request")
	require.False(t, sys.IsTablePresent("missing", "req-a", ""))
	oldest, ok := sys.TableOldestUpdateUTC(table.GetName(), "req-a", "modified", "iql_insert_encoded")
	require.True(t, ok)
	require.Equal(t, time.Date(2026, time.October, 1, 12, 30, 0, 0, time.UTC), oldest)

	rows, err := sys.QueryNamespaced("id", table.GetName(), "iql_insert_encoded", "req-b")
	require.NoError(t, err)
	defer rows.Close()
	require.True(t, rows.Next())
	var id int
	require.NoError(t, rows.Scan(&id))
	require.Equal(t, 3, id)
	require.False(t, rows.Next(), "only the rows of the request are returned")
	require.NoError(t, rows.Err())
}

func TestSQLiteExternalTableColumns(t *testing.T) {
	const customSchemaType = "custom_schema"
	sys, _ := newSQLiteTestSystem(t, sqliteTestOptions{authCfg: map[string]*dto.AuthCtx{
		"customdb": {SQLCfg: &dto.SQLBackendCfg{SchemaType: customSchemaType}},
	}})
	external, err := sqlengine.ExternalTable([]byte(`{"schemaName": "public", "name": "orders", "columns": [
		{"name": "total", "type": "numeric", "oid": 1700, "width": 12},
		{"name": "id", "type": "int8", "oid": 20, "width": 8}]}`))
	require.NoError(t, err)
	customIDs := internaldto.NewHeirarchyIdentifiers("customdb", "public", "orders", "")
	defaultIDs := internaldto.NewHeirarchyIdentifiers("otherdb", "public", "orders", "")
	want := []catalogueColumn{{"total", "numeric", 12, oid.T_numeric}, {"id", "int8", 8, oid.T_int8}}

	require.NoError(t, sys.RegisterExternalTable(customSchemaType, external))
	require.NoError(t, sys.RegisterExternalTable(customSchemaType, external), "registering twice is harmless")
	columns, err := sys.ObtainRelationalColumnsFromExternalSQLtable(customIDs)
	require.NoError(t, err)
	require.Equal(t, want, describeColumns(t, columns))
	_, err = sys.ObtainRelationalColumnsFromExternalSQLtable(defaultIDs)
	require.ErrorContains(t, err, "'orders': not present in external metadata")

	// Providers without a configured schema type share the default one.
	require.NoError(t, sys.RegisterExternalTable(constants.SQLDataSourceSchemaDefault, external))
	column, err := sys.ObtainRelationalColumnFromExternalSQLtable(defaultIDs, "id")
	require.NoError(t, err)
	require.Equal(t, want[1:], describeColumns(t, []typing.RelationalColumn{column}))
	_, err = sys.ObtainRelationalColumnFromExternalSQLtable(defaultIDs, "missing")
	require.Error(t, err)
}

func TestSQLiteExportNamespaceIsAppliedToCatalogueLookups(t *testing.T) {
	sys, eng := newSQLiteTestSystem(t, sqliteTestOptions{exportNamespace: "export"})
	qualified := sys.GetFullyQualifiedRelationName("people")
	require.Equal(t, "export.people", qualified)
	require.NoError(t, sys.CreatePhysicalTable(
		qualified, peopleColumns(), `CREATE TABLE "export.people" (note TEXT, id INTEGER)`, false))
	require.NoError(t, sys.InsertIntoPhysicalTable("people", "(note, id)", "values ('a', 1)"))
	require.NoError(t, sys.CreateMaterializedView(
		sys.GetFullyQualifiedRelationName("mv"), peopleColumns(), "ddl", false, `select note, id from "export.people"`))

	table, ok := sys.GetPhysicalTableByName("people")
	require.True(t, ok)
	require.Equal(t, qualified, table.GetName())
	require.Equal(t, "export", table.GetNamespace())
	require.NoError(t, sys.InsertIntoPhysicalTable("people", "(note, id)", "values ('b', 2)"))
	require.NoError(t, sys.RefreshMaterializedView("mv", peopleColumns(), `select note, id from "export.people"`))
	require.Equal(t, []string{"a", "b"}, queryColumn(t, eng, `select note from "export.mv" order by note`))

	require.NoError(t, sys.DropMaterializedView("mv"))
	require.NoError(t, sys.DropPhysicalTable("people", false))
	require.False(t, tableExists(t, eng, "export.mv"))
	require.False(t, tableExists(t, eng, "export.people"))
}
