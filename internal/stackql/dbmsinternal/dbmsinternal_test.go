package dbmsinternal_test

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/dbmsinternal"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sql_system"
)

type stubSQLSystem struct {
	sql_system.SQLSystem
	name string
}

func (s *stubSQLSystem) GetName() string {
	return s.name
}

func parseSQL(t *testing.T, query string) sqlparser.SQLNode {
	t.Helper()
	stmt, err := sqlparser.Parse(query)
	if err != nil {
		t.Fatalf("sqlparser.Parse(%q) failed: %v", query, err)
	}
	return stmt
}

func newRouter(t *testing.T, cfg dto.DBMSInternalCfg, dialect string) dbmsinternal.Router {
	t.Helper()
	router, err := dbmsinternal.GetDBMSInternalRouter(cfg, &stubSQLSystem{name: dialect})
	if err != nil {
		t.Fatalf("GetDBMSInternalRouter() unexpected error: %v", err)
	}
	if router == nil {
		t.Fatal("GetDBMSInternalRouter() returned nil router")
	}
	return router
}

func assertCanRoute(
	t *testing.T,
	router dbmsinternal.Router,
	node sqlparser.SQLNode,
	wantType constants.BackendQueryType,
	wantOK bool,
) {
	t.Helper()
	gotType, gotOK := router.CanRoute(node)
	if gotType != wantType || gotOK != wantOK {
		t.Errorf("CanRoute(%T) = (%v, %t), want (%v, %t)", node, gotType, gotOK, wantType, wantOK)
	}
}

func TestGetDBMSInternalRouter_InvalidRegexErrors(t *testing.T) {
	cases := []struct {
		name string
		cfg  dto.DBMSInternalCfg
	}{
		{name: "invalid show regex", cfg: dto.DBMSInternalCfg{ShowRegex: "("}},
		{name: "invalid table regex", cfg: dto.DBMSInternalCfg{TableRegex: "["}},
		{name: "invalid schema regex", cfg: dto.DBMSInternalCfg{SchemaRegex: "(?P<bad"}},
		{name: "invalid func regex", cfg: dto.DBMSInternalCfg{FuncRegex: "*"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router, err := dbmsinternal.GetDBMSInternalRouter(tc.cfg, &stubSQLSystem{name: constants.SQLDialectPostgres})
			if err == nil || router != nil {
				t.Fatalf("GetDBMSInternalRouter(%+v) = (%v, %v), want nil router and error", tc.cfg, router, err)
			}
		})
	}
}

func TestGetDBMSInternalRouter_CustomRegexOverrides(t *testing.T) {
	cfg := dto.DBMSInternalCfg{
		ShowRegex:   `^custom_show$`,
		TableRegex:  `^custom_tbl$`,
		SchemaRegex: `^custom_schema$`,
		FuncRegex:   `^custom_fn$`,
	}
	router := newRouter(t, cfg, constants.SQLDialectPostgres)

	assertCanRoute(t, router, parseSQL(t, "SELECT * FROM custom_tbl"), constants.BackendQuery, true)
	assertCanRoute(t, router, parseSQL(t, "SELECT * FROM custom_schema.any_table"), constants.BackendQuery, true)
	assertCanRoute(t, router, parseSQL(t, "SELECT custom_fn() FROM ext_tbl"), constants.BackendQuery, true)
	assertCanRoute(t, router, &sqlparser.Show{Type: "custom_show"}, constants.BackendQuery, true)

	// Default patterns should no longer match when overridden.
	assertCanRoute(t, router, parseSQL(t, "SELECT * FROM pg_type"), constants.BackendNop, false)
	assertCanRoute(t, router, parseSQL(t, "SELECT * FROM stackql_intel.foo"), constants.BackendNop, false)
	assertCanRoute(t, router, parseSQL(t, "SELECT pg_backend_pid() FROM ext_tbl"), constants.BackendNop, false)
	assertCanRoute(t, router, &sqlparser.Show{Type: "standard_conforming_strings"}, constants.BackendNop, false)
}

func TestCanRoute_NonPostgresDialect(t *testing.T) {
	router := newRouter(t, dto.DBMSInternalCfg{}, constants.SQLDialectSQLite3)

	cases := []struct {
		name     string
		node     sqlparser.SQLNode
		wantType constants.BackendQueryType
		wantOK   bool
	}{
		{
			name:     "select from dual routes on all rdbms",
			node:     parseSQL(t, "SELECT 1 FROM dual"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from dual subquery routes on all rdbms",
			node:     parseSQL(t, "SELECT * FROM (SELECT 1 FROM dual) AS sub"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from dual join dual routes on all rdbms",
			node:     parseSQL(t, "SELECT * FROM dual JOIN dual ON 1 = 1"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from dual join non-dual does not route",
			node:     parseSQL(t, "SELECT * FROM dual JOIN other_tbl ON 1 = 1"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "select from non-dual join dual does not route",
			node:     parseSQL(t, "SELECT * FROM other_tbl JOIN dual ON 1 = 1"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "select from qualified dual does not route as dual",
			node:     parseSQL(t, "SELECT * FROM myschema.dual"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "select from pg_type does not route on sqlite3",
			node:     parseSQL(t, "SELECT * FROM pg_type"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "begin does not route on sqlite3",
			node:     &sqlparser.Begin{},
			wantType: constants.BackendNop,
			wantOK:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertCanRoute(t, router, tc.node, tc.wantType, tc.wantOK)
		})
	}
}

func TestCanRoute_PostgresSelect(t *testing.T) {
	router := newRouter(t, dto.DBMSInternalCfg{}, constants.SQLDialectPostgres)

	cases := []struct {
		name     string
		node     sqlparser.SQLNode
		wantType constants.BackendQueryType
		wantOK   bool
	}{
		{
			name:     "select from dual",
			node:     parseSQL(t, "SELECT 1 FROM dual"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select internal function with external from",
			node:     parseSQL(t, "SELECT pg_backend_pid() FROM ext_tbl"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select non-internal function with external from",
			node:     parseSQL(t, "SELECT lower('A') FROM ext_tbl"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "select from pg_type",
			node:     parseSQL(t, "SELECT * FROM pg_type"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from information_schema",
			node:     parseSQL(t, "SELECT * FROM information_schema.tables"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from stackql_intel schema",
			node:     parseSQL(t, "SELECT * FROM stackql_intel.cache_tbl"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from stackql_history schema",
			node:     parseSQL(t, "SELECT * FROM stackql_history.exec_log"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from three-part table name does not route",
			node:     parseSQL(t, "SELECT * FROM provider.stackql_intel.my_tbl"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "select from regular table does not route",
			node:     parseSQL(t, "SELECT * FROM aws.ec2.instances"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "select from subquery over internal table",
			node:     parseSQL(t, "SELECT * FROM (SELECT * FROM pg_namespace) AS sub"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from join of two internal tables",
			node:     parseSQL(t, "SELECT * FROM pg_type JOIN pg_namespace ON 1 = 1"),
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "select from join with external left table does not route",
			node:     parseSQL(t, "SELECT * FROM ext_tbl JOIN pg_namespace ON 1 = 1"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "select from join with external right table does not route",
			node:     parseSQL(t, "SELECT * FROM pg_type JOIN ext_tbl ON 1 = 1"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertCanRoute(t, router, tc.node, tc.wantType, tc.wantOK)
		})
	}
}

func TestCanRoute_PostgresStatements(t *testing.T) {
	router := newRouter(t, dto.DBMSInternalCfg{}, constants.SQLDialectPostgres)

	cases := []struct {
		name     string
		node     sqlparser.SQLNode
		wantType constants.BackendQueryType
		wantOK   bool
	}{
		{
			name:     "set statement never routes to backend",
			node:     parseSQL(t, "SET search_path = public"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "show transaction isolation level without leading space does not match show regexp",
			node:     parseSQL(t, "SHOW TRANSACTION ISOLATION LEVEL"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "show transaction isolation level with leading space matches show regexp",
			node:     &sqlparser.Show{Type: " transaction isolation level"},
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "show standard_conforming_strings",
			node:     &sqlparser.Show{Type: "standard_conforming_strings"},
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "show on internal table",
			node:     &sqlparser.Show{OnTable: sqlparser.TableName{Name: sqlparser.NewTableIdent("pg_type")}},
			wantType: constants.BackendQuery,
			wantOK:   true,
		},
		{
			name:     "show unrelated does not route",
			node:     &sqlparser.Show{Type: "tables"},
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "begin transaction",
			node:     &sqlparser.Begin{},
			wantType: constants.BackendExec,
			wantOK:   true,
		},
		{
			name:     "commit transaction",
			node:     &sqlparser.Commit{},
			wantType: constants.BackendExec,
			wantOK:   true,
		},
		{
			name:     "rollback transaction",
			node:     &sqlparser.Rollback{},
			wantType: constants.BackendExec,
			wantOK:   true,
		},
		{
			name:     "unsupported statement",
			node:     parseSQL(t, "INSERT INTO my_tbl(a) VALUES (1)"),
			wantType: constants.BackendNop,
			wantOK:   false,
		},
		{
			name:     "nil node",
			node:     nil,
			wantType: constants.BackendNop,
			wantOK:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertCanRoute(t, router, tc.node, tc.wantType, tc.wantOK)
		})
	}
}

func TestExprIsRoutable(t *testing.T) {
	router := newRouter(t, dto.DBMSInternalCfg{}, constants.SQLDialectPostgres)

	selInternal := parseSQL(t, "SELECT * FROM pg_type").(*sqlparser.Select)
	selExternal := parseSQL(t, "SELECT * FROM external_tbl").(*sqlparser.Select)

	cases := []struct {
		name string
		node sqlparser.SQLNode
		want bool
	}{
		{
			name: "routable TableExpr",
			node: selInternal.From[0],
			want: true,
		},
		{
			name: "non-routable TableExpr",
			node: selExternal.From[0],
			want: false,
		},
		{
			name: "routable TableName",
			node: sqlparser.TableName{Name: sqlparser.NewTableIdent("pg_catalog_views")},
			want: true,
		},
		{
			name: "non-routable TableName",
			node: sqlparser.TableName{Name: sqlparser.NewTableIdent("regular_table")},
			want: false,
		},
		{
			name: "non-table node returns false",
			node: selInternal,
			want: false,
		},
		{
			name: "nil node returns false",
			node: nil,
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := router.ExprIsRoutable(tc.node); got != tc.want {
				t.Errorf("ExprIsRoutable(%T) = %t, want %t", tc.node, got, tc.want)
			}
		})
	}
}
