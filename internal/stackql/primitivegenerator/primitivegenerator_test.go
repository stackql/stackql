package primitivegenerator_test

import (
	"errors"
	"strings"
	"testing"

	lrucache "github.com/stackql/stackql-parser/go/cache"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/astanalysis/annotatedast"
	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/datasource/sql_datasource"
	"github.com/stackql/stackql/internal/stackql/dbmsinternal"
	"github.com/stackql/stackql/internal/stackql/entryutil"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/planbuilderinput"
	"github.com/stackql/stackql/internal/stackql/primitivebuilder"
	"github.com/stackql/stackql/internal/stackql/primitivegenerator"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
	"github.com/stackql/stackql/internal/stackql/provider"
	"github.com/stackql/stackql/internal/stackql/symtab"
	"github.com/stackql/stackql/internal/test/stackqltestutil"
)

const testLRUCacheSize = 10

type stubRouter struct {
	queryType constants.BackendQueryType
	ok        bool
}

func (r *stubRouter) CanRoute(sqlparser.SQLNode) (constants.BackendQueryType, bool) {
	return r.queryType, r.ok
}

func (r *stubRouter) ExprIsRoutable(sqlparser.SQLNode) bool {
	return r.ok
}

type stubSQLDataSource struct {
	sql_datasource.SQLDataSource
}

type stubHandlerCtx struct {
	handler.HandlerContext
	router      dbmsinternal.Router
	providers   map[string]provider.IProvider
	providerErr error
	dataSources map[string]sql_datasource.SQLDataSource
}

func (h *stubHandlerCtx) GetSQLDataSource(name string) (sql_datasource.SQLDataSource, bool) {
	if ds, ok := h.dataSources[name]; ok {
		return ds, true
	}
	return h.HandlerContext.GetSQLDataSource(name)
}

func (h *stubHandlerCtx) GetDBMSInternalRouter() dbmsinternal.Router {
	if h.router != nil {
		return h.router
	}
	return h.HandlerContext.GetDBMSInternalRouter()
}

func (h *stubHandlerCtx) GetProvider(name string) (provider.IProvider, error) {
	if h.providerErr != nil {
		return nil, h.providerErr
	}
	if p, ok := h.providers[name]; ok {
		return p, nil
	}
	return h.HandlerContext.GetProvider(name)
}

type stubProvider struct {
	provider.IProvider
}

func newTestHandlerCtx(t *testing.T) handler.HandlerContext {
	t.Helper()
	runtime, err := stackqltestutil.GetRuntimeCtx("", "json", t.Name())
	if err != nil {
		t.Fatalf("GetRuntimeCtx() error: %v", err)
	}
	runtime.ApplicationFilesRootPath = t.TempDir()
	bundle, err := entryutil.BuildInputBundle(*runtime)
	if err != nil {
		t.Fatalf("BuildInputBundle() error: %v", err)
	}
	db, err := bundle.GetSQLEngine().GetDB()
	if err != nil {
		t.Fatalf("GetDB() error: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	hc, err := handler.NewHandlerCtx("", *runtime, lrucache.NewLRUCache(testLRUCacheSize), bundle, "v1.0.0")
	if err != nil {
		t.Fatalf("NewHandlerCtx() error: %v", err)
	}
	return hc
}

func newTestGenerator(
	t *testing.T,
	hc handler.HandlerContext,
	stmt sqlparser.SQLNode,
) primitivegenerator.PrimitiveGenerator {
	t.Helper()
	graph := primitivegraph.NewPrimitiveGraphHolder(-1)
	return primitivegenerator.NewRootPrimitiveGenerator(stmt, hc, graph)
}

func newTestPBI(
	t *testing.T,
	hc handler.HandlerContext,
	stmt sqlparser.Statement,
	rawQuery string,
) planbuilderinput.PlanBuilderInput {
	t.Helper()
	ast, err := annotatedast.NewAnnotatedAst(nil, stmt)
	if err != nil {
		t.Fatalf("NewAnnotatedAst() error: %v", err)
	}
	tcc, err := internaldto.NewTxnControlCounters(hc.GetTxnCounterMgr())
	if err != nil {
		t.Fatalf("NewTxnControlCounters() error: %v", err)
	}
	pbi, err := planbuilderinput.NewPlanBuilderInput(ast, hc, stmt, nil, nil, nil, nil, nil, tcc)
	if err != nil {
		t.Fatalf("NewPlanBuilderInput() error: %v", err)
	}
	if rawQuery != "" {
		pbi.SetRawQuery(rawQuery)
	}
	return pbi
}

func mustParse(t *testing.T, query string) sqlparser.Statement {
	t.Helper()
	stmt, err := sqlparser.Parse(query)
	if err != nil {
		t.Fatalf("sqlparser.Parse(%q) error: %v", query, err)
	}
	return stmt
}

func TestRootGeneratorAccessorsAndFlags(t *testing.T) {
	const prepOffset = 4

	hc := newTestHandlerCtx(t)
	pg := newTestGenerator(t, hc, &sqlparser.Select{})

	if pg.GetPrimitiveComposer() == nil {
		t.Fatal("GetPrimitiveComposer() = nil, want non-nil")
	}
	if pg.GetPrepStmtOffset() != 0 {
		t.Fatalf("initial GetPrepStmtOffset() = %d, want 0", pg.GetPrepStmtOffset())
	}
	if pg.WithPrepStmtOffset(prepOffset) != pg || pg.GetPrepStmtOffset() != prepOffset {
		t.Fatalf("WithPrepStmtOffset(%d) did not persist", prepOffset)
	}
	if pg.IsElideRead() {
		t.Fatal("initial IsElideRead() = true, want false")
	}
	pg.SetElideRead(true)
	if !pg.IsElideRead() {
		t.Fatal("IsElideRead() = false after SetElideRead(true)")
	}
	if bldrs, ok := pg.GetIndirectCreateTailBuilder(); ok || bldrs != nil {
		t.Fatalf("initial GetIndirectCreateTailBuilder() = (%v, %t), want (nil, false)", bldrs, ok)
	}
	tail := []primitivebuilder.Builder{nil}
	pg.SetIndirectCreateTailBuilder(tail)
	if bldrs, ok := pg.GetIndirectCreateTailBuilder(); !ok || len(bldrs) != 1 {
		t.Fatalf("GetIndirectCreateTailBuilder() = (%v, %t), want len 1 and true", bldrs, ok)
	}
}

func TestGeneratorHierarchyAndComposerFlags(t *testing.T) {
	hc := newTestHandlerCtx(t)
	pg := newTestGenerator(t, hc, &sqlparser.Select{})

	pg.SetIsIndirect(true)
	if !pg.GetPrimitiveComposer().IsIndirect() {
		t.Fatal("SetIsIndirect(true) did not propagate to composer")
	}
	pg.SetContainsUserManagedRelation(true)
	if !pg.GetPrimitiveComposer().ContainsUserRelation() {
		t.Fatal("SetContainsUserManagedRelation(true) did not propagate to composer")
	}
	if !pg.GetPrimitiveComposer().GetGraphHolder().ContainsUserManagedRelation() {
		t.Fatal("SetContainsUserManagedRelation(true) did not propagate to graph holder")
	}
	if pg.WithAstIndirect(nil) != pg {
		t.Fatal("WithAstIndirect() did not return receiver")
	}
	if pg.WithDataFlowDependentPrimitiveGenerator(nil) != pg {
		t.Fatal("WithDataFlowDependentPrimitiveGenerator() did not return receiver")
	}

	indirect := pg.CreateIndirectPrimitiveGenerator(&sqlparser.Select{}, hc)
	if !indirect.GetPrimitiveComposer().IsIndirect() {
		t.Fatal("CreateIndirectPrimitiveGenerator() did not mark indirect")
	}
	if !pg.GetPrimitiveComposer().GetGraphHolder().ContainsIndirect() {
		t.Fatal("CreateIndirectPrimitiveGenerator() did not mark graph holder indirect")
	}

	leaf, err := symtab.NewHashMapTreeSymTab().NewLeaf(0)
	if err != nil {
		t.Fatalf("NewLeaf() error: %v", err)
	}
	exprChild := pg.AddChildPrimitiveGenerator(&sqlparser.ColName{}, leaf)
	if exprChild.GetPrimitiveComposer().GetParent() != pg.GetPrimitiveComposer() {
		t.Fatal("AddChildPrimitiveGenerator(expr) parent mismatch")
	}
	stmtChild := pg.AddChildPrimitiveGenerator(&sqlparser.Select{}, leaf)
	if stmtChild.GetPrimitiveComposer().GetParent() != pg.GetPrimitiveComposer() {
		t.Fatal("AddChildPrimitiveGenerator(stmt) parent mismatch")
	}
}

func TestIsShowResults(t *testing.T) {
	hc := newTestHandlerCtx(t)
	pg := newTestGenerator(t, hc, &sqlparser.Select{})
	if pg.IsShowResults() {
		t.Fatal("IsShowResults() = true with nil comment directives, want false")
	}

	withOther := sqlparser.ExtractCommentDirectives(sqlparser.Comments{[]byte("/*+ AWAIT */")})
	pg.GetPrimitiveComposer().SetCommentDirectives(withOther)
	if pg.IsShowResults() {
		t.Fatal("IsShowResults() = true without SHOWRESULTS directive, want false")
	}

	withShow := sqlparser.ExtractCommentDirectives(sqlparser.Comments{[]byte("/*+ SHOWRESULTS */")})
	pg.GetPrimitiveComposer().SetCommentDirectives(withShow)
	if !pg.IsShowResults() {
		t.Fatal("IsShowResults() = false with SHOWRESULTS directive, want true")
	}
}

type analyzeStmtCase struct {
	name       string
	stmt       sqlparser.Statement
	wantErr    bool
	errContain string
}

func assertAnalyzeStmtCase(t *testing.T, hc handler.HandlerContext, tc analyzeStmtCase) {
	t.Helper()
	pg := newTestGenerator(t, hc, tc.stmt)
	pbi := newTestPBI(t, hc, tc.stmt, "")
	err := pg.AnalyzeStatement(pbi)
	if tc.wantErr && err == nil {
		t.Fatalf("AnalyzeStatement(%T) = nil, want error containing %q", tc.stmt, tc.errContain)
	}
	if !tc.wantErr && err != nil {
		t.Fatalf("AnalyzeStatement(%T) unexpected error: %v", tc.stmt, err)
	}
	if tc.errContain != "" && !strings.Contains(err.Error(), tc.errContain) {
		t.Fatalf("AnalyzeStatement(%T) error = %q, want substring %q", tc.stmt, err.Error(), tc.errContain)
	}
}

func TestAnalyzeStatement_SimpleAndUnsupported(t *testing.T) {
	hc := newTestHandlerCtx(t)
	cases := []analyzeStmtCase{
		{name: "Auth", stmt: &sqlparser.Auth{}},
		{name: "AuthRevoke", stmt: &sqlparser.AuthRevoke{}},
		{name: "Sleep", stmt: &sqlparser.Sleep{}},
		{name: "Set", stmt: &sqlparser.Set{}},
		{name: "Registry", stmt: &sqlparser.Registry{}},
		{name: "Begin", stmt: &sqlparser.Begin{}, wantErr: true, errContain: "BEGIN"},
		{name: "Commit", stmt: &sqlparser.Commit{}, wantErr: true, errContain: "COMMIT"},
		{name: "DBDDL", stmt: &sqlparser.DBDDL{}, wantErr: true, errContain: "Database DDL"},
		{name: "DDL", stmt: &sqlparser.DDL{}, wantErr: true, errContain: "DDL"},
		{name: "Explain", stmt: &sqlparser.Explain{}, wantErr: true, errContain: "EXPLAIN"},
		{name: "OtherRead", stmt: &sqlparser.OtherRead{}, wantErr: true, errContain: "OTHER"},
		{name: "OtherAdmin", stmt: &sqlparser.OtherAdmin{}, wantErr: true, errContain: "OTHER"},
		{name: "Rollback", stmt: &sqlparser.Rollback{}, wantErr: true, errContain: "ROLLBACK"},
		{name: "Savepoint", stmt: &sqlparser.Savepoint{}, wantErr: true, errContain: "SAVEPOINT"},
		{name: "SetTransaction", stmt: &sqlparser.SetTransaction{}, wantErr: true, errContain: "SET TRANSACTION"},
		{name: "SRollback", stmt: &sqlparser.SRollback{}, wantErr: true, errContain: "SROLLBACK"},
		{name: "Release", stmt: &sqlparser.Release{}, wantErr: true, errContain: "RELEASE"},
		{name: "Update", stmt: &sqlparser.Update{}, wantErr: true, errContain: "UPDATE"},
		{name: "DescribeTable", stmt: &sqlparser.DescribeTable{}, wantErr: true, errContain: "cannot resolve metadata"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertAnalyzeStmtCase(t, hc, tc)
		})
	}
}

func TestAnalyzeStatement_Use(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	stubHC := &stubHandlerCtx{
		HandlerContext: baseHC,
		providers:      map[string]provider.IProvider{"aws": &stubProvider{}},
	}
	okStmt := &sqlparser.Use{DBName: sqlparser.NewTableIdent("aws")}
	pg := newTestGenerator(t, stubHC, okStmt)
	if err := pg.AnalyzeStatement(newTestPBI(t, stubHC, okStmt, "")); err != nil {
		t.Fatalf("AnalyzeStatement(USE aws) unexpected error: %v", err)
	}

	errHC := &stubHandlerCtx{
		HandlerContext: baseHC,
		providerErr:    errors.New("provider not found"),
	}
	pgErr := newTestGenerator(t, errHC, okStmt)
	if err := pgErr.AnalyzeStatement(newTestPBI(t, errHC, okStmt, "")); err == nil {
		t.Fatal("AnalyzeStatement(USE missing) = nil, want error")
	}
}

func TestAnalyzeStatement_DeleteInsertUpdateErrors(t *testing.T) {
	hc := newTestHandlerCtx(t)

	delStmt := mustParse(t, "DELETE FROM unknown_prov.svc.res WHERE id = '1'")
	if err := newTestGenerator(t, hc, delStmt).AnalyzeStatement(newTestPBI(t, hc, delStmt, "")); err == nil {
		t.Fatal("AnalyzeStatement(DELETE) = nil, want error")
	}

	insStmt := mustParse(t, "INSERT INTO unknown_prov.svc.res (id) VALUES ('1')")
	if err := newTestGenerator(t, hc, insStmt).AnalyzeInsert(newTestPBI(t, hc, insStmt, "")); err == nil {
		t.Fatal("AnalyzeInsert() = nil, want error")
	}
	if err := newTestGenerator(t, hc, &sqlparser.Select{}).AnalyzeInsert(newTestPBI(t, hc, &sqlparser.Select{}, "")); err == nil {
		t.Fatal("AnalyzeInsert(wrong stmt) = nil, want error")
	}

	updStmt := mustParse(t, "UPDATE unknown_prov.svc.res SET id = '2' WHERE id = '1'")
	if err := newTestGenerator(t, hc, updStmt).AnalyzeUpdate(newTestPBI(t, hc, updStmt, "")); err == nil {
		t.Fatal("AnalyzeUpdate() = nil, want error")
	}
	if err := newTestGenerator(t, hc, &sqlparser.Select{}).AnalyzeUpdate(newTestPBI(t, hc, &sqlparser.Select{}, "")); err == nil {
		t.Fatal("AnalyzeUpdate(wrong stmt) = nil, want error")
	}

	if err := newTestGenerator(t, hc, &sqlparser.Select{}).AnalyzeRegistry(newTestPBI(t, hc, &sqlparser.Select{}, "")); err == nil {
		t.Fatal("AnalyzeRegistry(wrong stmt) = nil, want error")
	}
}

type showCase struct {
	name       string
	hc         handler.HandlerContext
	stmt       *sqlparser.Show
	rawQuery   string
	wantErr    bool
	errContain string
}

func assertShowCase(t *testing.T, tc showCase) {
	t.Helper()
	pg := newTestGenerator(t, tc.hc, tc.stmt)
	err := pg.AnalyzeStatement(newTestPBI(t, tc.hc, tc.stmt, tc.rawQuery))
	if tc.wantErr && err == nil {
		t.Fatalf("AnalyzeStatement(SHOW %s) = nil, want error", tc.stmt.Type)
	}
	if !tc.wantErr && err != nil {
		t.Fatalf("AnalyzeStatement(SHOW %s) unexpected error: %v", tc.stmt.Type, err)
	}
	if tc.errContain != "" && !strings.Contains(err.Error(), tc.errContain) {
		t.Fatalf("error = %q, want substring %q", err.Error(), tc.errContain)
	}
}

func TestAnalyzeShow(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	provHC := &stubHandlerCtx{
		HandlerContext: baseHC,
		providers:      map[string]provider.IProvider{"google": &stubProvider{}},
	}
	cases := []showCase{
		{name: "version", hc: provHC, stmt: &sqlparser.Show{Type: "VERSION"}},
		{name: "contributors", hc: provHC, stmt: &sqlparser.Show{Type: "CONTRIBUTORS"}},
		{name: "providers", hc: provHC, stmt: &sqlparser.Show{Type: "PROVIDERS"}},
		{name: "dependencies", hc: provHC, stmt: &sqlparser.Show{Type: "DEPENDENCIES"}},
		{
			name:       "dependencies with on table",
			hc:         provHC,
			stmt:       &sqlparser.Show{Type: "DEPENDENCIES", OnTable: sqlparser.TableName{Name: sqlparser.NewTableIdent("foo")}},
			wantErr:    true,
			errContain: "optional LIKE",
		},
		{
			name: "dependencies with where filter",
			hc:   provHC,
			stmt: &sqlparser.Show{
				Type: "DEPENDENCIES",
				ShowTablesOpt: &sqlparser.ShowTablesOpt{
					Filter: &sqlparser.ShowFilter{Filter: &sqlparser.NullVal{}},
				},
			},
			wantErr:    true,
			errContain: "optional LIKE",
		},
		{
			name:     "pg setup query returns nil routes to nop",
			hc:       provHC,
			stmt:     &sqlparser.Show{Type: "TRANSACTION"},
			rawQuery: "select oid, typbasetype from pg_type where typname = 'lo'",
		},
		{
			name: "auth success",
			hc:   provHC,
			stmt: &sqlparser.Show{Type: "AUTH", OnTable: sqlparser.TableName{Name: sqlparser.NewTableIdent("google")}},
		},
		{
			name:    "auth provider error",
			hc:      &stubHandlerCtx{HandlerContext: baseHC, providerErr: errors.New("no provider")},
			stmt:    &sqlparser.Show{Type: "AUTH", OnTable: sqlparser.TableName{Name: sqlparser.NewTableIdent("missing")}},
			wantErr: true,
		},
		{
			name:       "unsupported show type",
			hc:         provHC,
			stmt:       &sqlparser.Show{Type: "TABLES"},
			wantErr:    true,
			errContain: "omnisdk",
		},
		{
			name:     "pg setup query returns select",
			hc:       provHC,
			stmt:     &sqlparser.Show{Type: "TRANSACTION"},
			rawQuery: "SHOW TRANSACTION ISOLATION LEVEL",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertShowCase(t, tc)
		})
	}
}

func TestAnalyzeNopAndExplain(t *testing.T) {
	hc := newTestHandlerCtx(t)
	pg := newTestGenerator(t, hc, &sqlparser.Explain{})
	pbi := newTestPBI(t, hc, &sqlparser.Explain{}, "")
	pbi.WithMessages([]string{"msg1"})

	if err := pg.AnalyzeNop(pbi); err != nil {
		t.Fatalf("AnalyzeNop() error: %v", err)
	}
	if pg.GetPrimitiveComposer().GetBuilder() == nil {
		t.Fatal("AnalyzeNop() did not set builder")
	}

	if err := pg.AnalyzeExplain(pbi, []string{"explain"}, nil); err != nil {
		t.Fatalf("AnalyzeExplain() error: %v", err)
	}
	if pg.GetPrimitiveComposer().GetBuilder() == nil {
		t.Fatal("AnalyzeExplain() did not set builder")
	}
}

type pgInternalCase struct {
	name      string
	queryType constants.BackendQueryType
	canRoute  bool
	stmt      sqlparser.Statement
	wantErr   bool
}

func assertPGInternalCase(t *testing.T, baseHC handler.HandlerContext, tc pgInternalCase) {
	t.Helper()
	hc := &stubHandlerCtx{
		HandlerContext: baseHC,
		router:         &stubRouter{queryType: tc.queryType, ok: tc.canRoute},
	}
	pg := newTestGenerator(t, hc, tc.stmt)
	err := pg.AnalyzePGInternal(newTestPBI(t, hc, tc.stmt, "SELECT 1"))
	if tc.wantErr && err == nil {
		t.Fatal("AnalyzePGInternal() = nil, want error")
	}
	if !tc.wantErr && err != nil {
		t.Fatalf("AnalyzePGInternal() unexpected error: %v", err)
	}
	if !tc.wantErr && pg.GetPrimitiveComposer().GetBuilder() == nil {
		t.Fatal("AnalyzePGInternal() did not set builder")
	}
}

func TestAnalyzePGInternal(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	cases := []pgInternalCase{
		{name: "explain shortcut", stmt: &sqlparser.Explain{}},
		{name: "backend query", queryType: constants.BackendQuery, canRoute: true, stmt: &sqlparser.Select{}},
		{name: "backend exec", queryType: constants.BackendExec, canRoute: true, stmt: &sqlparser.Select{}},
		{name: "backend nop", queryType: constants.BackendNop, canRoute: true, stmt: &sqlparser.Select{}},
		{name: "not routable", canRoute: false, stmt: &sqlparser.Select{}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertPGInternalCase(t, baseHC, tc)
		})
	}
}

func TestAnalyzeSelectStatement_RoutableAndIndirect(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	stmt := mustParse(t, "SELECT 1")
	pg := newTestGenerator(t, baseHC, stmt)
	pg.SetIsIndirect(true)
	if err := pg.AnalyzeSelectStatement(newTestPBI(t, baseHC, stmt, "SELECT 1")); err != nil {
		t.Fatalf("AnalyzeSelectStatement(SELECT 1) error: %v", err)
	}
	if bldrs, ok := pg.GetIndirectCreateTailBuilder(); !ok || len(bldrs) != 1 {
		t.Fatalf("indirect tail builder = (%v, %t), want len 1 and true", bldrs, ok)
	}
}

func TestAnalyzeSelectStatement_ParenSelect(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	hc := &stubHandlerCtx{
		HandlerContext: baseHC,
		router:         &stubRouter{queryType: constants.BackendQuery, ok: true},
	}
	inner := mustParse(t, "SELECT 1").(*sqlparser.Select)
	paren := &sqlparser.ParenSelect{Select: inner}
	ast, err := annotatedast.NewAnnotatedAst(nil, inner)
	if err != nil {
		t.Fatalf("NewAnnotatedAst() error: %v", err)
	}
	tcc, err := internaldto.NewTxnControlCounters(hc.GetTxnCounterMgr())
	if err != nil {
		t.Fatalf("NewTxnControlCounters() error: %v", err)
	}
	pbi, err := planbuilderinput.NewPlanBuilderInput(ast, hc, paren, nil, nil, nil, nil, nil, tcc)
	if err != nil {
		t.Fatalf("NewPlanBuilderInput() error: %v", err)
	}
	pbi.SetRawQuery("SELECT 1")
	pg := newTestGenerator(t, hc, paren)
	if err := pg.AnalyzeSelectStatement(pbi); err != nil {
		t.Fatalf("AnalyzeSelectStatement(ParenSelect) error: %v", err)
	}
}

func TestAnalyzeSelectStatement_NonSelectAndPGSetup(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	nonSel := &sqlparser.Begin{}
	if err := newTestGenerator(t, baseHC, nonSel).AnalyzeSelectStatement(newTestPBI(t, baseHC, nonSel, "")); err != nil {
		t.Fatalf("AnalyzeSelectStatement(Begin) error: %v", err)
	}

	hc := &stubHandlerCtx{HandlerContext: baseHC, router: &stubRouter{ok: false}}
	verStmt := mustParse(t, "SELECT pg_catalog.version()")
	verPG := newTestGenerator(t, hc, verStmt)
	if err := verPG.AnalyzeSelectStatement(newTestPBI(t, hc, verStmt, "SELECT pg_catalog.version()")); err != nil {
		t.Fatalf("AnalyzeSelectStatement(pg_catalog.version) error: %v", err)
	}
	if verPG.GetPrimitiveComposer().GetBuilder() == nil {
		t.Fatal("expected native select builder for pg setup query")
	}

	const raw = "select oid, typbasetype from pg_type where typname = 'lo'"
	loStmt := &sqlparser.Select{}
	loPG := newTestGenerator(t, hc, loStmt)
	if err := loPG.AnalyzeSelectStatement(newTestPBI(t, hc, loStmt, raw)); err != nil {
		t.Fatalf("AnalyzeSelectStatement(pg_type lo) error: %v", err)
	}
	if loPG.GetPrimitiveComposer().GetBuilder() == nil {
		t.Fatal("expected nop builder for pg_type lo query")
	}
}

func TestAnalyzeSelectStatement_Errors(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	hc := &stubHandlerCtx{HandlerContext: baseHC, router: &stubRouter{ok: false}}

	single := mustParse(t, "SELECT * FROM missing_tbl")
	err := newTestGenerator(t, hc, single).AnalyzeStatement(newTestPBI(t, hc, single, "SELECT * FROM missing_tbl"))
	if err == nil || !strings.Contains(err.Error(), "could not locate table 'missing_tbl'") {
		t.Fatalf("error = %v, want 'could not locate table'", err)
	}

	join := mustParse(t, "SELECT * FROM t1 JOIN t2 ON t1.id = t2.id")
	err = newTestGenerator(t, hc, join).AnalyzeStatement(newTestPBI(t, hc, join, "SELECT * FROM t1 JOIN t2 ON t1.id = t2.id"))
	if err == nil || !strings.Contains(err.Error(), "omnisdk") {
		t.Fatalf("error = %v, want omnisdk guidance", err)
	}
}

func TestAnalyzeUnion_ValidAndIndirect(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	hc := &stubHandlerCtx{
		HandlerContext: baseHC,
		router:         &stubRouter{queryType: constants.BackendQuery, ok: true},
	}
	stmt := mustParse(t, "SELECT 1 UNION SELECT 2")
	unionStmt := stmt.(*sqlparser.Union)

	pg := newTestGenerator(t, hc, stmt)
	pg.SetIsIndirect(true)
	pbi := newTestPBI(t, hc, stmt, "SELECT 1 UNION SELECT 2")
	rhsPbi := newTestPBI(t, hc, unionStmt.UnionSelects[0].Statement, "SELECT 2")
	pbi.WithNext(rhsPbi)

	if err := pg.AnalyzeStatement(pbi); err != nil {
		t.Fatalf("AnalyzeStatement(UNION) unexpected error: %v", err)
	}
	if pg.GetPrimitiveComposer().GetBuilder() == nil {
		t.Fatal("AnalyzeStatement(UNION) did not set builder")
	}
	if bldrs, ok := pg.GetIndirectCreateTailBuilder(); !ok || len(bldrs) != 1 {
		t.Fatalf("indirect tail builder = (%v, %t), want len 1 and true", bldrs, ok)
	}
}

func TestAnalyzeUnion_MissingRHSPBI(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	hc := &stubHandlerCtx{
		HandlerContext: baseHC,
		router:         &stubRouter{queryType: constants.BackendQuery, ok: true},
	}
	stmt := mustParse(t, "SELECT 1 UNION SELECT 2")
	pg := newTestGenerator(t, hc, stmt)
	pbi := newTestPBI(t, hc, stmt, "SELECT 1 UNION SELECT 2")
	err := pg.AnalyzeStatement(pbi)
	if err == nil || !strings.Contains(err.Error(), "no more PBIs") {
		t.Fatalf("error = %v, want 'no more PBIs'", err)
	}
}

func TestAnalyzeInsertWithSQLDataSource(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	hc := &stubHandlerCtx{
		HandlerContext: baseHC,
		dataSources:    map[string]sql_datasource.SQLDataSource{"testds": &stubSQLDataSource{}},
	}

	valStmt := mustParse(t, "INSERT INTO testds.svc.items (id, name) VALUES ('1', 'alpha')")
	if err := newTestGenerator(t, hc, valStmt).AnalyzeStatement(newTestPBI(t, hc, valStmt, "")); err != nil {
		t.Fatalf("AnalyzeStatement(INSERT VALUES) unexpected error: %v", err)
	}

	selStmt := mustParse(t, "INSERT INTO testds.svc.items (id, name) SELECT 1, 'alpha'")
	if err := newTestGenerator(t, hc, selStmt).AnalyzeInsert(newTestPBI(t, hc, selStmt, "")); err != nil {
		t.Fatalf("AnalyzeInsert(INSERT SELECT) unexpected error: %v", err)
	}

	badRows := mustParse(t, "INSERT INTO testds.svc.items (id) VALUES (1)").(*sqlparser.Insert)
	badRows.Rows = &sqlparser.Union{}
	err := newTestGenerator(t, hc, badRows).AnalyzeInsert(newTestPBI(t, hc, badRows, ""))
	if err == nil || !strings.Contains(err.Error(), "cannot use an insert Rows value column") {
		t.Fatalf("AnalyzeInsert(unsupported rows) = %v, want rows value column error", err)
	}
}

func TestAnalyzeUpdateDeleteAndDescribeWithSQLDataSource(t *testing.T) {
	baseHC := newTestHandlerCtx(t)
	hc := &stubHandlerCtx{
		HandlerContext: baseHC,
		dataSources:    map[string]sql_datasource.SQLDataSource{"testds": &stubSQLDataSource{}},
	}

	updStmt := mustParse(t, "UPDATE testds.svc.items SET name = 'beta' WHERE id = '1'")
	if err := newTestGenerator(t, hc, updStmt).AnalyzeUpdate(newTestPBI(t, hc, updStmt, "")); err != nil {
		t.Fatalf("AnalyzeUpdate() unexpected error: %v", err)
	}

	delStmt := mustParse(t, "DELETE /*+ AWAIT */ FROM testds.svc.items WHERE id = '1'")
	delPG := newTestGenerator(t, hc, delStmt)
	if err := delPG.AnalyzeStatement(newTestPBI(t, hc, delStmt, "")); err != nil {
		t.Fatalf("AnalyzeStatement(DELETE) unexpected error: %v", err)
	}
	if !delPG.GetPrimitiveComposer().IsAwait() {
		t.Fatal("expected IsAwait() = true for DELETE with /*+ AWAIT */ comment")
	}

	descStmt := mustParse(t, "DESCRIBE testds.svc.items")
	if err := newTestGenerator(t, hc, descStmt).AnalyzeStatement(newTestPBI(t, hc, descStmt, "")); err != nil {
		t.Fatalf("AnalyzeStatement(DESCRIBE) unexpected error: %v", err)
	}
}
