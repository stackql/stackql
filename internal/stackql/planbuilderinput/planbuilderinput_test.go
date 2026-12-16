package planbuilderinput_test

import (
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/dbmsinternal"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stackql/stackql/internal/stackql/planbuilderinput"
)

type stubRouter struct{}

func (r *stubRouter) CanRoute(sqlparser.SQLNode) (constants.BackendQueryType, bool) {
	return constants.BackendNop, false
}

func (r *stubRouter) ExprIsRoutable(sqlparser.SQLNode) bool {
	return false
}

type stubHandlerCtx struct {
	handler.HandlerContext
	rawQuery string
	router   dbmsinternal.Router
}

func (h *stubHandlerCtx) GetRawQuery() string {
	return h.rawQuery
}

func (h *stubHandlerCtx) GetDBMSInternalRouter() dbmsinternal.Router {
	return h.router
}

func newTestHandlerCtx(rawQuery string) handler.HandlerContext {
	return &stubHandlerCtx{
		rawQuery: rawQuery,
		router:   &stubRouter{},
	}
}

func TestNewPlanBuilderInput_NilHandlerContextReturnsError(t *testing.T) {
	pbi, err := planbuilderinput.NewPlanBuilderInput(
		nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	if err == nil || pbi != nil {
		t.Fatalf("NewPlanBuilderInput(nil handlerCtx) = (%v, %v), want (nil, error)", pbi, err)
	}
}

func newDefaultPlanBuilderInput(t *testing.T, rawQuery string) (planbuilderinput.PlanBuilderInput, handler.HandlerContext) {
	t.Helper()
	hCtx := newTestHandlerCtx(rawQuery)
	pbi, err := planbuilderinput.NewPlanBuilderInput(
		nil, hCtx, &sqlparser.Select{}, nil, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("NewPlanBuilderInput() unexpected error: %v", err)
	}
	return pbi, hCtx
}

func TestPlanBuilderInput_InitialAccessors(t *testing.T) {
	hCtx := newTestHandlerCtx("SELECT 1 FROM fallback")
	tcc, err := internaldto.NewTxnControlCounters(nil)
	if err != nil {
		t.Fatalf("NewTxnControlCounters() error: %v", err)
	}
	stmt := &sqlparser.Select{}
	tblExprs := sqlparser.TableExprs{&sqlparser.AliasedTableExpr{}}
	aliasMap := parserutil.TableAliasMap{"t": &sqlparser.AliasedTableExpr{}}
	colRefs := parserutil.ColTableMap{}
	params := parserutil.NewParameterMap()

	pbi, err := planbuilderinput.NewPlanBuilderInput(
		nil, hCtx, stmt, tblExprs, nil, aliasMap, colRefs, params, tcc,
	)
	if err != nil {
		t.Fatalf("NewPlanBuilderInput() unexpected error: %v", err)
	}

	// Nil assignedAliasedColumns is initialized to an empty non-nil map.
	if pbi.GetAssignedAliasedColumns() == nil {
		t.Fatal("GetAssignedAliasedColumns() = nil, want initialized empty map")
	}
	if pbi.GetHandlerCtx() != hCtx {
		t.Fatal("GetHandlerCtx() mismatch")
	}
	if pbi.GetAnnotatedAST() != nil {
		t.Fatal("GetAnnotatedAST() != nil, want nil")
	}
	if pbi.GetStatement() != stmt {
		t.Fatal("GetStatement() mismatch")
	}
	if len(pbi.GetTableExprs()) != 1 {
		t.Fatalf("len(GetTableExprs()) = %d, want 1", len(pbi.GetTableExprs()))
	}
	if len(pbi.GetAliasedTables()) != 1 {
		t.Fatalf("len(GetAliasedTables()) = %d, want 1", len(pbi.GetAliasedTables()))
	}
	if pbi.GetColRefs() == nil {
		t.Fatal("GetColRefs() = nil, want non-nil")
	}
	if !reflect.DeepEqual(pbi.GetPlaceholderParams(), params) {
		t.Fatal("GetPlaceholderParams() mismatch")
	}
	if pbi.GetTxnCtrlCtrs() != tcc {
		t.Fatal("GetTxnCtrlCtrs() mismatch")
	}
	if got := pbi.GetRawQuery(); got != "SELECT 1 FROM fallback" {
		t.Fatalf("GetRawQuery() fallback = %q", got)
	}
}

func TestPlanBuilderInput_MutatorsAndChaining(t *testing.T) {
	const prepOffset = 3

	pbi, hCtx := newDefaultPlanBuilderInput(t, "SELECT 1 FROM fallback")

	pbi.SetRawQuery("SELECT 2 FROM override")
	if got := pbi.GetRawQuery(); got != "SELECT 2 FROM override" {
		t.Fatalf("GetRawQuery() override = %q", got)
	}

	pbi.SetReadOnly(true)
	pbi.SetCreateMaterializedView(true)
	pbi.SetIsTccSetAheadOfTime(true)
	pbi.SetPrepStmtOffset(prepOffset)
	if !pbi.IsReadOnly() || !pbi.IsCreateMaterializedView() || !pbi.IsTccSetAheadOfTime() {
		t.Fatal("boolean flags were not persisted")
	}
	if got := pbi.WithMessages([]string{"m1", "m2"}); got != pbi || len(pbi.GetMessages()) != 2 {
		t.Fatalf("WithMessages/GetMessages mismatch: %v", pbi.GetMessages())
	}

	newTcc, err := internaldto.NewTxnControlCounters(nil)
	if err != nil {
		t.Fatalf("NewTxnControlCounters() error: %v", err)
	}
	pbi.SetTxnCtrlCtrs(newTcc)
	if pbi.GetTxnCtrlCtrs() != newTcc {
		t.Fatal("SetTxnCtrlCtrs() did not update counters")
	}

	if next, ok := pbi.Next(); ok || next != nil {
		t.Fatalf("initial Next() = (%v, %t), want (nil, false)", next, ok)
	}
	nextPbi, err := planbuilderinput.NewPlanBuilderInput(
		nil, hCtx, &sqlparser.Show{}, nil, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("NewPlanBuilderInput(next) error: %v", err)
	}
	pbi.WithNext(nextPbi)
	if next, ok := pbi.Next(); !ok || next != nextPbi {
		t.Fatalf("Next() = (%v, %t), want (%v, true)", next, ok, nextPbi)
	}
}

func TestPlanBuilderInput_CloneAndRefocus(t *testing.T) {
	pbi, hCtx := newDefaultPlanBuilderInput(t, "SELECT 1")
	pbi.SetReadOnly(true)
	pbi.SetCreateMaterializedView(true)

	nextPbi, err := planbuilderinput.NewPlanBuilderInput(
		nil, hCtx, &sqlparser.Show{}, nil, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("NewPlanBuilderInput(next) error: %v", err)
	}
	pbi.WithNext(nextPbi)

	cloned := pbi.Clone()
	if !cloned.IsReadOnly() || !cloned.IsCreateMaterializedView() {
		t.Fatal("Clone() did not preserve flags")
	}
	if next, ok := cloned.Next(); !ok || next != nextPbi {
		t.Fatal("Clone() did not preserve Next")
	}
	newStmt := &sqlparser.Begin{}
	if refocused := cloned.Refocus(newStmt); refocused != cloned || cloned.GetStatement() != newStmt {
		t.Fatal("Refocus() did not update statement")
	}
}

func TestPlanBuilderInput_StatementTypeGetters(t *testing.T) {
	hCtx := newTestHandlerCtx("")

	assertMatch := func(name string, node sqlparser.SQLNode, check func(planbuilderinput.PlanBuilderInput) bool) {
		t.Helper()
		pbi, err := planbuilderinput.NewPlanBuilderInput(
			nil, hCtx, node, nil, nil, nil, nil, nil, nil,
		)
		if err != nil {
			t.Fatalf("%s: NewPlanBuilderInput() error: %v", name, err)
		}
		if !check(pbi) {
			t.Errorf("%s: typed getter returned false for %T", name, node)
		}
		pbi.Refocus(&sqlparser.Begin{})
		if check(pbi) {
			t.Errorf("%s: typed getter returned true for *sqlparser.Begin", name)
		}
	}

	assertMatch("Auth", &sqlparser.Auth{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetAuth(); return ok })
	assertMatch("AuthRevoke", &sqlparser.AuthRevoke{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetAuthRevoke(); return ok })
	assertMatch("Delete", &sqlparser.Delete{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetDelete(); return ok })
	assertMatch("DescribeTable", &sqlparser.DescribeTable{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetDescribeTable(); return ok })
	assertMatch("DescribeMethod", &sqlparser.DescribeMethod{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetDescribeMethod(); return ok })
	assertMatch("Exec", &sqlparser.Exec{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetExec(); return ok })
	assertMatch("Insert", &sqlparser.Insert{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetInsert(); return ok })
	assertMatch("DDL", &sqlparser.DDL{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetDDL(); return ok })
	assertMatch("RefreshMaterializedView", &sqlparser.RefreshMaterializedView{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetRefreshedMaterializedView(); return ok })
	assertMatch("Registry", &sqlparser.Registry{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetRegistry(); return ok })
	assertMatch("Purge", &sqlparser.Purge{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetPurge(); return ok })
	assertMatch("NativeQuery", &sqlparser.NativeQuery{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetNativeQuery(); return ok })
	assertMatch("Select", &sqlparser.Select{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetSelect(); return ok })
	assertMatch("Show", &sqlparser.Show{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetShow(); return ok })
	assertMatch("Sleep", &sqlparser.Sleep{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetSleep(); return ok })
	assertMatch("Union", &sqlparser.Union{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetUnion(); return ok })
	assertMatch("Use", &sqlparser.Use{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetUse(); return ok })
	assertMatch("Set", &sqlparser.Set{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetSet(); return ok })
	assertMatch("Explain", &sqlparser.Explain{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetExplain(); return ok })
	assertMatch("Update", &sqlparser.Update{}, func(p planbuilderinput.PlanBuilderInput) bool { _, ok := p.GetUpdate(); return ok })
}

type pgSetupQueryCase struct {
	name         string
	rawQuery     string
	wantOK       bool
	wantSelect   bool
	wantCol      string
	wantFirstVal string
}

func assertPGSetupQueryCase(t *testing.T, tc pgSetupQueryCase) {
	t.Helper()
	pbi, err := planbuilderinput.NewPlanBuilderInput(
		nil, newTestHandlerCtx(tc.rawQuery), &sqlparser.Select{}, nil, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("NewPlanBuilderInput() error: %v", err)
	}
	sel, ok := planbuilderinput.IsPGSetupQuery(pbi)
	if ok != tc.wantOK {
		t.Fatalf("IsPGSetupQuery() ok = %t, want %t", ok, tc.wantOK)
	}
	if !tc.wantSelect && sel != nil {
		t.Fatalf("IsPGSetupQuery() select = %v, want nil", sel)
	}
	if !tc.wantSelect {
		return
	}
	if sel == nil {
		t.Fatal("IsPGSetupQuery() select = nil, want non-nil")
	}
	cols := sel.GetColumns()
	if len(cols) == 0 || cols[0].GetName() != tc.wantCol {
		t.Fatalf("columns = %v, want first column %q", cols, tc.wantCol)
	}
	if tc.wantFirstVal == "" {
		return
	}
	rows, readErr := sel.GetRows().Read()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		t.Fatalf("GetRows().Read() error: %v", readErr)
	}
	if len(rows) != 1 || rows[0][tc.wantCol] != tc.wantFirstVal {
		t.Fatalf("rows = %v, want [{%s: %q}]", rows, tc.wantCol, tc.wantFirstVal)
	}
}

func TestIsPGSetupQuery(t *testing.T) {
	cases := []pgSetupQueryCase{
		{
			name:     "pg_class and pg_namespace catalog query with extra whitespace",
			rawQuery: "select relname,   nspname, relkind from pg_catalog.pg_class c, pg_catalog.pg_namespace n where relkind in ('r', 'v', 'm', 'f') and nspname not in ('pg_catalog', 'information_schema', 'pg_toast', 'pg_temp_1') and n.oid = relnamespace order by nspname, relname",
			wantOK:   true,
		},
		{
			name:     "pg_type lo query",
			rawQuery: "select oid, typbasetype from pg_type where typname = 'lo'",
			wantOK:   true,
		},
		{
			name:       "pg_type oid typarray query",
			rawQuery:   "SELECT t.oid, typarray FROM pg_type t",
			wantOK:     true,
			wantSelect: true,
			wantCol:    "oid",
		},
		{
			name:         "pg_catalog version query",
			rawQuery:     "SELECT pg_catalog.version()",
			wantOK:       true,
			wantSelect:   true,
			wantCol:      "version",
			wantFirstVal: "PostgreSQL 14.5 on x86_64-apple-darwin20.6.0, compiled by Apple clang version 13.0.0 (clang-1300.0.29.30), 64-bit",
		},
		{
			name:         "show transaction isolation level",
			rawQuery:     "SHOW TRANSACTION ISOLATION LEVEL",
			wantOK:       true,
			wantSelect:   true,
			wantCol:      "transaction_isolation",
			wantFirstVal: "read committed",
		},
		{
			name:         "current_schema query",
			rawQuery:     "select current_schema()",
			wantOK:       true,
			wantSelect:   true,
			wantCol:      "current_schema",
			wantFirstVal: "public",
		},
		{
			name:     "non-setup query returns false",
			rawQuery: "SELECT * FROM aws.ec2.instances",
			wantOK:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertPGSetupQueryCase(t, tc)
		})
	}
}
