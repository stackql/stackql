package planbuilder

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql-labs/omnisdk/public/principal"
	lrucache "github.com/stackql/stackql-parser/go/cache"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/astanalysis/earlyanalysis"
	"github.com/stackql/stackql/internal/stackql/entryutil"
	"github.com/stackql/stackql/internal/stackql/garbagecollector"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/plan"
	"github.com/stackql/stackql/internal/stackql/planbuilderinput"
	"github.com/stackql/stackql/internal/stackql/primitivebuilder"
	"github.com/stackql/stackql/internal/stackql/primitivegenerator"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
	"github.com/stackql/stackql/internal/stackql/registry"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/typing"
	"github.com/stackql/stackql/internal/test/stackqltestutil"
	"github.com/stretchr/testify/require"
)

// Keep these tests serial: the plan cache flag and active transaction store are process-wide.
func newPlannerContext(t *testing.T, configure ...func(*dto.RuntimeCtx)) handler.HandlerContext {
	t.Helper()
	runtime, err := stackqltestutil.GetRuntimeCtx("", "json", t.Name())
	require.NoError(t, err)
	runtime.ApplicationFilesRootPath = t.TempDir()
	for _, f := range configure {
		f(runtime)
	}
	bundle, err := entryutil.BuildInputBundle(*runtime)
	require.NoError(t, err)
	db, err := bundle.GetSQLEngine().GetDB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	hc, err := handler.NewHandlerCtx("", *runtime, lrucache.NewLRUCache(10), bundle, "v1.0.0")
	require.NoError(t, err)
	call, err := handler.BeginCall(hc, t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, call.Close()) })
	hc.SetExecutionContext(call)
	return hc
}

func enablePlanCache(t *testing.T) {
	t.Helper()
	previous := PlanCacheEnabled
	t.Cleanup(func() { PlanCacheEnabled = previous })
	PlanCacheEnabled = "true"
}

func TestRemoteNativeQueryRequiresOperatorOptIn(t *testing.T) {
	const query = "NATIVEQUERY 'SELECT 1 AS one';"
	for _, allowed := range []bool{false, true} {
		hc := newPlannerContext(t, func(rc *dto.RuntimeCtx) { rc.AllowRemoteNativeQuery = allowed })
		buildPlan(t, hc, query)
		local := hc.GetExecutionContext()
		hc.SetExecutionContext(accessmanagement.WithEvidence(local, authentication.Evidence{}))
		_, err := tryPlan(hc, query)
		if allowed {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, errRemoteNativeQueryDisabled)
		}
		hc.SetExecutionContext(local)
	}
}

func tryPlan(hc handler.HandlerContext, query string) (plan.Plan, error) {
	hc.SetRawQuery(query)
	hc.SetQuery(query)
	return NewPlanBuilder().BuildPlanFromContext(hc)
}

func buildPlan(t *testing.T, hc handler.HandlerContext, query string) plan.Plan {
	t.Helper()
	p, err := tryPlan(hc, query)
	require.NoError(t, err, query)
	require.NotNil(t, p, query)
	require.NotNil(t, p.GetInstructions(), query)
	return p
}

func executePlan(t *testing.T, p plan.Plan) []map[string]any {
	t.Helper()
	ctx := internaldto.NewBasicPrimitiveContext(nil, io.Discard, io.Discard)
	out := p.GetInstructions().GetPrimitiveGraph().Execute(ctx)
	require.NoError(t, out.GetError(), p.GetOriginal())
	return readRows(t, out)
}

func readRows(t *testing.T, out internaldto.ExecutorOutput) []map[string]any {
	t.Helper()
	stream := out.GetSQLResult()
	if stream == nil {
		return nil
	}
	defer func() { require.NoError(t, stream.Close()) }()
	var rows []map[string]any
	for {
		batch, err := stream.Read()
		if batch != nil {
			rows = append(rows, batch.ToArr()...)
		}
		if errors.Is(err, io.EOF) {
			return rows
		}
		require.NoError(t, err)
	}
}

type recordingPlan struct {
	plan.Plan
	txnID int
}

func (p *recordingPlan) SetTxnID(id int) {
	p.txnID = id
	p.Plan.SetTxnID(id)
}

func TestPlanCacheRefreshesTransactionOnReuse(t *testing.T) {
	enablePlanCache(t)
	hc := newPlannerContext(t)
	const query = `NATIVEQUERY 'SELECT 40 + 2 AS answer'`
	first := buildPlan(t, hc, query)
	cached, ok := hc.GetLRUCache().Get(query)
	require.True(t, ok)
	require.Same(t, first, cached)

	// The Plan interface only exposes a setter for the transaction ID.
	tracked := &recordingPlan{Plan: first}
	hc.GetLRUCache().Set(query, tracked)
	for range 2 {
		previous := tracked.txnID
		p := buildPlan(t, hc, query)
		require.Same(t, tracked, p)
		require.Greater(t, tracked.txnID, previous)
		rows := executePlan(t, p)
		require.Len(t, rows, 1)
		answer := hc.GetTypingConfig().ExtractFromGolangValue(rows[0]["answer"])
		require.Equal(t, "42", fmt.Sprint(answer))
	}
	_, active := hc.GetTxnStore().Min()
	require.False(t, active)

	PlanCacheEnabled = "FALSE"
	require.NotSame(t, tracked, buildPlan(t, hc, query))
	hc.GetLRUCache().Clear()
	buildPlan(t, hc, query)
	_, cachedAgain := hc.GetLRUCache().Get(query)
	require.False(t, cachedAgain)
}

type managedContext struct {
	handler.HandlerContext
	accessmanagement.Manager
}

func (c managedContext) GetAccessManager() accessmanagement.Manager { return c }

func (managedContext) Mode() string   { return "test" }
func (managedContext) Issuer() string { return "test" }

func TestCachedPlanCannotReplaceCallerChecks(t *testing.T) {
	enablePlanCache(t)
	hc := newPlannerContext(t)
	const query = "SELECT 1 AS value"
	stale := buildPlan(t, hc, "SELECT 0 AS value")
	hc.GetLRUCache().Set(query, stale)
	managed := managedContext{HandlerContext: hc}
	p, err := tryPlan(managed, query)
	require.ErrorIs(t, err, authorization.ErrDenied)
	require.Nil(t, p)

	p, err = tryPlan(managed, "SELEC 1")
	require.ErrorContains(t, err, "syntax error")
	require.Nil(t, p)

	// An allowed reader must still get a fresh plan rather than the shared one.
	dir, err := principal.NewMemoryDirectoryFromBytes([]byte(`{"principals":[{"id":"reader","identities":[{"issuer":"test","subject":"reader"}]}]}`))
	require.NoError(t, err)
	id, err := principal.NewIdentity("test", "reader")
	require.NoError(t, err)
	authz, err := authorization.NewCasbin([]authorization.Rule{{Subject: "user:reader", Resource: "host/sql/read", Action: "execute"}})
	require.NoError(t, err)
	caller, err := authorization.NewSession(t.Context(), id, dir, authz)
	require.NoError(t, err)
	managed.SetCaller(caller)
	call, err := handler.BeginCall(managed, t.Context())
	require.NoError(t, err)
	defer call.Close()
	managed.SetExecutionContext(call)
	p = buildPlan(t, managed, query)
	require.NotSame(t, stale, p)
	rows := executePlan(t, p)
	require.Len(t, rows, 1)
	require.Equal(t, "1", fmt.Sprint(rows[0]["value"]))
	cached, ok := hc.GetLRUCache().Get(query)
	require.True(t, ok)
	require.Same(t, stale, cached)
}

func TestSessionStatementsBypassCachedPlans(t *testing.T) {
	enablePlanCache(t)
	hc := newPlannerContext(t)
	const read = `SELECT $counter AS value`
	stale := buildPlan(t, hc, `NATIVEQUERY 'SELECT 0 AS value'`)
	for _, value := range []string{"1", "2"} {
		set := `SET "variables.counter" = ` + value
		hc.GetLRUCache().Set(set, stale)
		mutation := buildPlan(t, hc, set)
		require.NotSame(t, stale, mutation)
		require.False(t, mutation.IsCacheable())
		executePlan(t, mutation)

		hc.GetLRUCache().Set(read, stale)
		p := buildPlan(t, hc, read)
		require.NotSame(t, stale, p)
		require.True(t, p.IsReadOnly())
		require.Equal(t, sqlparser.StmtSelect, p.GetType())
		rows := executePlan(t, p)
		require.Len(t, rows, 1)
		require.Equal(t, value, fmt.Sprint(rows[0]["value"]))
	}
}

func TestPlanningErrorsRetainQueryAndReleaseTransaction(t *testing.T) {
	enablePlanCache(t)
	hc := newPlannerContext(t)
	// Seed a valid snapshot with each kind of invalid stored definition.
	for name, ddl := range map[string]string{"broken": "SELEC 1", "no_source": "CREATE TABLE t (id int)"} {
		columns := []typing.RelationalColumn{typing.NewRelationalColumn("id", "integer")}
		require.NoError(t, hc.GetSQLSystem().CreateMaterializedView(name, columns, ddl, false, "SELECT 1 AS id"))
	}
	for _, tc := range []struct {
		query  string
		want   string
		target error
	}{
		{"SELEC 1", "syntax error", nil},
		{"SELECT $missing AS value", "missing", handler.ErrSessionConfiguration},
		{"REFRESH MATERIALIZED VIEW absent", "could not find materialized view 'absent'", nil},
		{"REFRESH MATERIALIZED VIEW broken", "syntax error", nil},
		{"REFRESH MATERIALIZED VIEW no_source", "could not find implicit select statement", nil},
	} {
		t.Run(tc.query, func(t *testing.T) {
			p, err := tryPlan(hc, tc.query)
			require.ErrorContains(t, err, tc.want)
			if tc.target != nil {
				require.ErrorIs(t, err, tc.target)
			}
			require.NotNil(t, p)
			require.Equal(t, tc.query, p.GetOriginal())
			_, cached := hc.GetLRUCache().Get(tc.query)
			require.False(t, cached)
			_, active := hc.GetTxnStore().Min()
			require.False(t, active)
			graph := p.GetInstructions().GetPrimitiveGraph()
			require.NoError(t, graph.Optimise())
			require.ErrorIs(t, graph.Execute(nil).GetError(), err)
		})
	}
}

func TestRejectedInstructionsLeaveNoExecutablePlan(t *testing.T) {
	enablePlanCache(t)
	hc := newPlannerContext(t)
	executePlan(t, buildPlan(t, hc, "CREATE TABLE inventory (id int)"))
	executePlan(t, buildPlan(t, hc, "INSERT INTO inventory (id) VALUES (1)"))
	for _, tc := range []struct{ query, want string }{
		{"CREATE DATABASE demo", "Database DDL"},
		{"DO 1", "not yet supported"},
		{"DESCRIBE unknown_table", "cannot resolve metadata"},
		{"SHOW TABLES", "must be planned through omnisdk"},
		{"UPDATE inventory SET id = (SELECT 2)", "subquery in update statement"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			p, err := tryPlan(hc, tc.query)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, p)
			_, cached := hc.GetLRUCache().Get(tc.query)
			require.False(t, cached)
			_, active := hc.GetTxnStore().Min()
			require.False(t, active)
		})
	}
	rows := executePlan(t, buildPlan(t, hc, "SELECT id FROM inventory"))
	require.Len(t, rows, 1)
	require.Equal(t, "1", fmt.Sprint(rows[0]["id"]))
}

func TestExplainReturnsThePlanInsteadOfRunningTheStatement(t *testing.T) {
	enablePlanCache(t)
	hc := newPlannerContext(t)
	for _, query := range []string{
		"EXPLAIN SELECT 1 AS foo",
		"EXPLAIN SELECT * FROM google.storage.buckets WHERE project = 'stackql-demo'",
	} {
		p := buildPlan(t, hc, query)
		require.True(t, p.IsReadOnly())
		_, cached := hc.GetLRUCache().Get(query)
		require.False(t, cached)
		rows := executePlan(t, p)
		require.Len(t, rows, 1)
		require.Equal(t, query, rows[0]["query"])
		require.Equal(t, "OK", rows[0]["result"])
	}
	for _, tc := range []struct{ query, want string }{
		{"EXPLAIN SELECT * FROM google.storage.buckets", "no satisfiable select method"},
		{"EXPLAIN SELECT * FROM unknown_source", "unknown_source"},
	} {
		invalid := buildPlan(t, hc, tc.query)
		require.False(t, invalid.IsCacheable())
		out := invalid.GetInstructions().GetPrimitiveGraph().Execute(nil)
		require.ErrorContains(t, out.GetError(), tc.want)
	}
}

func TestMaterializedViewRefreshUsesTheStoredQuery(t *testing.T) {
	enablePlanCache(t)
	hc := newPlannerContext(t)
	run := func(query string) []map[string]any {
		t.Helper()
		return executePlan(t, buildPlan(t, hc, query))
	}
	run("CREATE TABLE inventory (id int, name text)")
	run("INSERT INTO inventory (id, name) VALUES (1, 'apple'), (2, 'pear')")
	run("CREATE MATERIALIZED VIEW snapshot AS SELECT name FROM inventory WHERE id = 1")
	// Subqueries require the planner to construct the local mutation graph.
	run("UPDATE inventory SET name = 'orange' WHERE id IN (SELECT 1)")
	run("DELETE FROM inventory WHERE id IN (SELECT 2)")
	require.Equal(t, []map[string]any{{"name": "orange"}}, run("SELECT name FROM inventory"))
	require.Equal(t, []map[string]any{{"name": "apple"}}, run("SELECT name FROM snapshot"))
	run("REFRESH MATERIALIZED VIEW snapshot")
	require.Equal(t, []map[string]any{{"name": "orange"}}, run("SELECT name FROM snapshot"))
}

func TestTransactionStatementsLeaveControlToTheDriver(t *testing.T) {
	hc := newPlannerContext(t)
	t.Cleanup(hc.ClearProviderTransaction)
	for _, query := range []string{
		"SET TRANSACTION ISOLATION LEVEL READ COMMITTED", "BEGIN", "SAVEPOINT s",
		"ROLLBACK TO SAVEPOINT s", "RELEASE SAVEPOINT s", "COMMIT", "ROLLBACK",
	} {
		p := buildPlan(t, hc, query)
		require.Empty(t, executePlan(t, p), query)
		_, _, active := hc.ProviderTransaction()
		require.False(t, active, query)
	}
	show := buildPlan(t, hc, "SHOW TRANSACTION ISOLATION LEVEL")
	require.True(t, show.IsReadOnly())
	rows := executePlan(t, show)
	require.Equal(t, []map[string]any{{"transaction_isolation": "read committed"}}, rows)
}

func TestStoredInsertAndUnionAllPreserveMatchingRows(t *testing.T) {
	hc := newPlannerContext(t)
	for _, query := range []string{
		"CREATE TABLE items (id int, name text)",
		"INSERT INTO items (id, name) VALUES (1, 'apple'), (2, 'pear')",
		"CREATE TABLE selected_items (name text)",
		"INSERT INTO selected_items (name) SELECT name FROM items WHERE id = 1",
	} {
		executePlan(t, buildPlan(t, hc, query))
	}
	rows := executePlan(t, buildPlan(t, hc, "SELECT name FROM selected_items UNION ALL SELECT name FROM items WHERE id = 1"))
	require.Equal(t, []map[string]any{{"name": "apple"}, {"name": "apple"}}, rows)
}

func TestInsertGraphUsesFilteredSelectDependency(t *testing.T) {
	hc := newPlannerContext(t)
	executePlan(t, buildPlan(t, hc, "CREATE TABLE totals (amount int)"))
	for _, query := range []string{
		"INSERT INTO totals (amount) SELECT 4 + 3 AS amount WHERE 1 = 1",
		"INSERT INTO totals (amount) SELECT 10 AS amount WHERE 1 = 0",
	} {
		// At the instruction boundary the SELECT needs its own annotated
		// tree so backend routing can distinguish it from the outer INSERT.
		stmt, err := sqlparser.Parse(query)
		require.NoError(t, err)
		insert, ok := stmt.(*sqlparser.Insert)
		require.True(t, ok)
		source, ok := insert.Rows.(*sqlparser.Select)
		require.True(t, ok)
		hc.SetQuery(query)
		hc.SetRawQuery(query)
		builder, input := graphInput(t, hc, source)
		require.NoError(t, builder.createInstructionFor(input.Refocus(insert)))
		require.NoError(t, executeGraph(t, builder).GetError())
	}
	rows := executePlan(t, buildPlan(t, hc, "SELECT amount FROM totals"))
	require.Len(t, rows, 1)
	require.Equal(t, "7", fmt.Sprint(rows[0]["amount"]))
}

type purgeContext struct {
	handler.HandlerContext
	called string
	err    error
}

func (c *purgeContext) GetGarbageCollector() garbagecollector.GarbageCollector { return c }
func (c *purgeContext) Purge() error                                           { c.called = "global"; return c.err }
func (c *purgeContext) Collect() error                                         { c.called = "conservative"; return c.err }
func (c *purgeContext) PurgeCache() error                                      { c.called = "cache"; return c.err }
func (c *purgeContext) PurgeEphemeral() error                                  { c.called = "ephemeral"; return c.err }
func (c *purgeContext) PurgeControlTables() error                              { c.called = "control_tables"; return c.err }

func TestPurgeOnlyInvalidatesPlansAfterSuccessfulTargetedCleanup(t *testing.T) {
	hc := &purgeContext{HandlerContext: newPlannerContext(t)}
	for _, target := range []string{"cache", "conservative", "ephemeral", "control_tables", "global"} {
		t.Run(target, func(t *testing.T) {
			query := "PURGE"
			if target != "global" {
				query += " " + target
			}
			hc.GetLRUCache().Set("keep", plan.NewPlan("keep"))
			hc.called = ""
			p := buildPlan(t, hc, query)
			require.Empty(t, hc.called, "planning must not run garbage collection")
			hc.err = errors.New("cleanup failed")
			out := p.GetInstructions().GetPrimitiveGraph().Execute(nil)
			require.ErrorIs(t, out.GetError(), hc.err)
			_, cached := hc.GetLRUCache().Get("keep")
			require.True(t, cached)

			hc.err = nil
			hc.called = ""
			rows := executePlan(t, buildPlan(t, hc, query))
			require.Equal(t, target, hc.called)
			_, cached = hc.GetLRUCache().Get("keep")
			require.Equal(t, target == "global", cached)
			require.Len(t, rows, 1)
			require.Contains(t, rows[0]["message"], "completed")
		})
	}
	hc.called = ""
	hc.GetLRUCache().Set("keep", plan.NewPlan("keep"))
	p := buildPlan(t, hc, "PURGE unknown_target")
	require.ErrorContains(t, p.GetInstructions().GetPrimitiveGraph().Execute(nil).GetError(), "unknown_target")
	require.Empty(t, hc.called)
	_, cached := hc.GetLRUCache().Get("keep")
	require.True(t, cached)
}

type runtimeOverride struct {
	handler.HandlerContext
	cfg dto.RuntimeCtx
}

func (c runtimeOverride) GetRuntimeContext() dto.RuntimeCtx { return c.cfg }

func TestRegistryListDistinguishesLatestFromVersionHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dist/providers.yaml" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintln(w, `providers: {beta: {versions: [v1.0.0]}, alpha: {versions: [v1.0.9, v1.0.10]}}`)
	}))
	defer srv.Close()
	local := newPlannerContext(t)
	for _, query := range []string{"REGISTRY LIST", "REGISTRY LIST alpha"} {
		p := buildPlan(t, local, query)
		require.ErrorContains(t, p.GetInstructions().GetPrimitiveGraph().Execute(nil).GetError(), "local mode")
	}
	hc := runtimeOverride{HandlerContext: local, cfg: local.GetRuntimeContext()}
	hc.cfg.RegistryRaw = fmt.Sprintf(`{"url":%q}`, srv.URL)
	all := executePlan(t, buildPlan(t, hc, "REGISTRY LIST"))
	require.Equal(t, []map[string]any{
		{"provider": "alpha", "version": "v1.0.10"},
		{"provider": "beta", "version": "v1.0.0"},
	}, all)
	versions := executePlan(t, buildPlan(t, hc, "REGISTRY LIST alpha"))
	require.Equal(t, []map[string]any{{"provider": "alpha", "versions": "v1.0.9, v1.0.10"}}, versions)
	missing := buildPlan(t, hc, "REGISTRY PULL absent")
	require.ErrorContains(t, missing.GetInstructions().GetPrimitiveGraph().Execute(nil).GetError(), "absent")
}

// Exercise the graph builder directly when top-level statements take the
// streaming shortcut instead of going through instruction generation.
func instructionInput(t *testing.T, hc handler.HandlerContext, query string) (*standardPlanGraphBuilder, planbuilderinput.PlanBuilderInput) {
	t.Helper()
	hc.SetRawQuery(query)
	hc.SetQuery(query)
	stmt, err := sqlparser.Parse(query)
	require.NoError(t, err)
	return graphInput(t, hc, stmt)
}

func graphInput(t *testing.T, hc handler.HandlerContext, stmt sqlparser.Statement) (*standardPlanGraphBuilder, planbuilderinput.PlanBuilderInput) {
	t.Helper()
	builder, ok := newPlanGraphBuilder(1).(*standardPlanGraphBuilder)
	require.True(t, ok)
	generator := primitivegenerator.NewRootPrimitiveGenerator(stmt, hc, builder.getPlanGraphHolder())
	builder.setRootPrimitiveGenerator(generator)
	analyzer, err := earlyanalysis.NewEarlyScreenerAnalyzer(generator, nil, nil, 0)
	require.NoError(t, err)
	counters, err := internaldto.NewTxnControlCounters(hc.GetTxnCounterMgr())
	require.NoError(t, err)
	require.NoError(t, analyzer.Analyze(stmt, hc, counters), hc.GetQuery())
	if dependencies, exists := analyzer.GetIndirectCreateTail(); exists {
		builder.setPrebuiltIndirect(dependencies)
	}
	return builder, analyzer.GetPlanBuilderInput()
}

func executeGraph(t *testing.T, b planGraphBuilder) internaldto.ExecutorOutput {
	t.Helper()
	graph := b.getPlanGraphHolder().GetPrimitiveGraph()
	require.NoError(t, graph.Optimise())
	return graph.Execute(internaldto.NewBasicPrimitiveContext(nil, io.Discard, io.Discard))
}

func TestGraphSkipsRelationResolutionOnlyInNoAPIMode(t *testing.T) {
	hc := newPlannerContext(t)
	offline := runtimeOverride{HandlerContext: hc, cfg: hc.GetRuntimeContext()}
	offline.cfg.TestWithoutAPICalls = true
	for _, query := range []string{
		"SELECT id FROM unknown_source",
		"INSERT INTO unknown_source (id) VALUES (1)",
		"UPDATE unknown_source SET id = 2 WHERE id = 1",
		"DELETE FROM unknown_source WHERE id = 2",
	} {
		t.Run(query, func(t *testing.T) {
			b, input := instructionInput(t, hc, query)
			require.ErrorContains(t, b.createInstructionFor(input), "unknown_source")
			require.Zero(t, b.getPlanGraphHolder().GetPrimitiveGraph().Size())

			b, input = instructionInput(t, offline, query)
			require.NoError(t, b.createInstructionFor(input))
			out := executeGraph(t, b)
			require.NoError(t, out.GetError())
			require.Empty(t, readRows(t, out))
		})
	}
}

func TestSetInstructionDefersSessionChangesUntilExecution(t *testing.T) {
	hc := newPlannerContext(t)
	builder, input := instructionInput(t, hc, `SET "variables.limit" = 7`)
	require.NoError(t, builder.handleSet(input))
	const read = `SELECT $limit AS value`
	_, err := tryPlan(hc, read)
	require.ErrorIs(t, err, handler.ErrSessionConfiguration)

	require.NoError(t, executeGraph(t, builder).GetError())
	rows := executePlan(t, buildPlan(t, hc, read))
	require.Len(t, rows, 1)
	require.Equal(t, "7", fmt.Sprint(rows[0]["value"]))

	builder, input = instructionInput(t, hc, `SET GLOBAL "variables.limit" = 12`)
	require.NoError(t, builder.handleSet(input))
	require.ErrorIs(t, executeGraph(t, builder).GetError(), handler.ErrSessionConfiguration)
	rows = executePlan(t, buildPlan(t, hc, read))
	require.Len(t, rows, 1)
	require.Equal(t, "7", fmt.Sprint(rows[0]["value"]))
}

func TestMaterializedViewGraphBuildsSourceBeforeCreatingView(t *testing.T) {
	hc := newPlannerContext(t)
	builder, input := instructionInput(t, hc, "CREATE MATERIALIZED VIEW summary AS SELECT 5 AS total")
	require.NoError(t, builder.createInstructionFor(input))
	_, present := hc.GetSQLSystem().GetMaterializedViewByName("summary")
	require.False(t, present)
	require.NoError(t, executeGraph(t, builder).GetError())
	view, present := hc.GetSQLSystem().GetMaterializedViewByName("summary")
	require.True(t, present)
	// Change the snapshot without changing its definition, so a no-op refresh would fail.
	require.NoError(t, hc.GetSQLSystem().RefreshMaterializedView("summary", view.GetColumns(), "SELECT 0 AS total"))
	rows := executePlan(t, buildPlan(t, hc, "SELECT total FROM summary"))
	require.Len(t, rows, 1)
	require.Equal(t, "0", fmt.Sprint(rows[0]["total"]))

	// Use the resolved statement, including the implicit SELECT from the catalogue.
	refresh := buildPlan(t, hc, "REFRESH MATERIALIZED VIEW summary")
	stmt, ok := refresh.GetStatement()
	require.True(t, ok)
	builder, input = graphInput(t, hc, stmt)
	require.NoError(t, builder.createInstructionFor(input))
	require.NoError(t, executeGraph(t, builder).GetError())
	rows = executePlan(t, buildPlan(t, hc, "SELECT total FROM summary"))
	require.Len(t, rows, 1)
	require.Equal(t, "5", fmt.Sprint(rows[0]["total"]))
}

func TestViewSourceErrorsStopGraphConstruction(t *testing.T) {
	hc := newPlannerContext(t)
	const source = "SELECT id FROM unknown_source"
	for _, kind := range []string{"select", "parenthesized", "union", "refresh"} {
		t.Run(kind, func(t *testing.T) {
			query := "CREATE MATERIALIZED VIEW pending AS " + source
			if kind == "union" {
				query += " UNION ALL SELECT 1 AS id"
			}
			builder, input := instructionInput(t, hc, query)
			ddl, ok := input.GetDDL()
			require.True(t, ok)
			switch kind {
			case "parenthesized":
				ddl.SelectStatement = &sqlparser.ParenSelect{Select: ddl.SelectStatement}
			case "refresh":
				input.Refocus(&sqlparser.RefreshMaterializedView{ViewName: ddl.Table, ImplicitSelect: ddl.SelectStatement})
			}
			require.ErrorContains(t, builder.createInstructionFor(input), "unknown_source")
			_, present := hc.GetSQLSystem().GetMaterializedViewByName("pending")
			require.False(t, present)
		})
	}
}

func TestViewGraphRejectsIncompleteDependencies(t *testing.T) {
	hc := newPlannerContext(t)
	for _, query := range []string{"CREATE MATERIALIZED VIEW report AS SELECT 1 AS id", "REFRESH MATERIALIZED VIEW report"} {
		t.Run(query, func(t *testing.T) {
			builder, input := instructionInput(t, hc, query)
			if refresh, ok := input.GetRefreshedMaterializedView(); ok {
				stmt, err := sqlparser.Parse("SELECT 1 AS id")
				require.NoError(t, err)
				refresh.ImplicitSelect, ok = stmt.(sqlparser.SelectStatement)
				require.True(t, ok)
			}
			holder := builder.getPlanGraphHolder()
			first := primitivebuilder.NewNopBuilder(holder, input.GetTxnCtrlCtrs(), hc, hc.GetSQLEngine(), nil)
			second := primitivebuilder.NewNopBuilder(holder, input.GetTxnCtrlCtrs(), hc, hc.GetSQLEngine(), nil)
			builder.setPrebuiltIndirect([]primitivebuilder.Builder{first, second, incompleteDependency{}})
			require.ErrorContains(t, builder.createInstructionFor(input), "tail node")
			require.Equal(t, 2, holder.GetPrimitiveGraph().Size())
		})
	}
}

type incompleteDependency struct{}

func (incompleteDependency) Build() error                          { return nil }
func (incompleteDependency) GetRoot() primitivegraph.PrimitiveNode { return nil }
func (incompleteDependency) GetTail() primitivegraph.PrimitiveNode { return nil }

func TestSelectGraphReadsTypedBackendValues(t *testing.T) {
	hc := newPlannerContext(t)
	b, input := instructionInput(t, hc, "SELECT 1 AS id")
	require.NoError(t, b.createInstructionFor(input))
	result := executeGraph(t, b)
	require.NoError(t, result.GetError())
	rows := readRows(t, result)
	require.Len(t, rows, 1)
	require.Equal(t, "1", fmt.Sprint(hc.GetTypingConfig().ExtractFromGolangValue(rows[0]["id"])))
}

// This generator carries a completed analysis. It lets the graph unit tests
// vary the choice of local projections or a prepared source independently.
type preparedGenerator struct {
	primitivegenerator.PrimitiveGenerator
}

func (preparedGenerator) AnalyzeStatement(planbuilderinput.PlanBuilderInput) error { return nil }

func TestPreparedSelectAndUnionPreserveResultRows(t *testing.T) {
	hc := newPlannerContext(t)
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"SELECT 1 AS id", []string{"1"}},
		{"SELECT 1 AS id UNION ALL SELECT 1 AS id", []string{"1", "1"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			b, input := instructionInput(t, hc, tc.query)
			gen := preparedGenerator{b.getRootPrimitiveGenerator()}
			b.setRootPrimitiveGenerator(gen)
			composer := gen.GetPrimitiveComposer()
			if _, union := input.GetUnion(); union {
				composer.SetBuilder(primitivebuilder.NewRawNativeSelect(b.getPlanGraphHolder(), hc, input.GetTxnCtrlCtrs(), tc.query))
			} else {
				composer.SetValOnlyCols(map[int]map[string]any{0: {"id": 1}})
			}
			require.NoError(t, b.createInstructionFor(input))
			result := executeGraph(t, b)
			require.NoError(t, result.GetError())
			var ids []string
			for _, row := range readRows(t, result) {
				id := row["id"]
				if v := hc.GetTypingConfig().ExtractFromGolangValue(id); v != nil {
					id = v
				}
				ids = append(ids, fmt.Sprint(id))
			}
			require.ElementsMatch(t, tc.want, ids)
		})
	}
}

func TestSleepInstructionPropagatesCancellation(t *testing.T) {
	hc := newPlannerContext(t)
	for _, route := range []string{"intrinsic", "legacy"} {
		t.Run(route, func(t *testing.T) {
			ctx, cancel := context.WithCancel(hc.GetExecutionContext())
			defer cancel()
			hc.SetExecutionContext(ctx)
			builder, input := instructionInput(t, hc, "SLEEP 1000")
			if route == "intrinsic" {
				require.NoError(t, builder.createInstructionFor(input))
			} else {
				require.NoError(t, builder.handleSleep(input))
			}
			cancel()
			require.ErrorIs(t, executeGraph(t, builder).GetError(), context.Canceled)
		})
	}
}

func TestProviderSelectionAndMetadataStayLocal(t *testing.T) {
	hc := newPlannerContext(t)
	providers := executePlan(t, buildPlan(t, hc, "SHOW PROVIDERS"))
	var names []any
	for _, provider := range providers {
		names = append(names, provider["name"])
	}
	require.Contains(t, names, "google")
	builder, use := instructionInput(t, hc, "USE google")
	require.NoError(t, builder.handleUse(use))
	require.Empty(t, hc.GetCurrentProvider())
	require.NoError(t, executeGraph(t, builder).GetError())
	require.Equal(t, "google", hc.GetCurrentProvider())

	p := buildPlan(t, hc, "DESCRIBE google.storage.buckets")
	require.True(t, p.IsReadOnly())
	require.False(t, p.IsCacheable())
	require.NotEmpty(t, executePlan(t, p))

	builder, method := instructionInput(t, hc, "DESCRIBE METHOD google.storage.buckets.get")
	require.NoError(t, builder.handleDescribeMethod(method))
	out := executeGraph(t, builder)
	require.NoError(t, out.GetError())
	var parameters []any
	for _, row := range readRows(t, out) {
		parameters = append(parameters, row["name"])
	}
	require.Contains(t, parameters, "bucket")
}

type pullRegistry struct {
	registry.RegistryAPI
	calls  []string
	failAt string
	err    error
}

func (r *pullRegistry) record(call string) error {
	r.calls = append(r.calls, call)
	if call == r.failAt {
		return r.err
	}
	return nil
}

func (r *pullRegistry) GetLatestPublishedVersion(name string) (string, error) {
	return "v2.0.0", r.record("latest " + name)
}
func (r *pullRegistry) ListLocallyAvailableProviders() map[string]registry.ProviderDescription {
	return map[string]registry.ProviderDescription{"googleapis.com": {Versions: []string{"v1.0.0"}}}
}
func (r *pullRegistry) RemoveProviderVersion(name, version string) error {
	return r.record("remove " + name + "@" + version)
}
func (r *pullRegistry) ClearProviderCache(name string) error {
	return r.record("clear " + name)
}
func (r *pullRegistry) PullAndPersistProviderArchive(name, version string) error {
	return r.record("pull " + name + "@" + version)
}
func (r *pullRegistry) LoadProviderByName(name, version string) (registry.ProviderDocument, error) {
	if err := r.record("load " + name + "@" + version); err != nil {
		return nil, err
	}
	return newerProvider{}, nil
}

type newerProvider struct{ registry.ProviderDocument }

func (newerProvider) GetMinStackQLVersion() string { return "v1.1.0" }

func TestRegistryPullReplacesAliasedProviderAndReportsCompatibility(t *testing.T) {
	builder, input := instructionInput(t, newPlannerContext(t), "REGISTRY PULL google")
	node, ok := input.GetRegistry()
	require.True(t, ok)
	steps := []string{
		"latest google", "remove googleapis.com@v1.0.0", "clear googleapis.com",
		"pull google@v2.0.0", "load google@v2.0.0",
	}
	for i, step := range steps {
		t.Run(step, func(t *testing.T) {
			reg := &pullRegistry{failAt: step, err: errors.New("registry failure")}
			out := builder.handleRegistryPull(reg, node, input)
			require.ErrorIs(t, out.GetError(), reg.err)
			require.Equal(t, steps[:i+1], reg.calls, "must stop on the first error")
		})
	}
	reg := &pullRegistry{}
	out := builder.handleRegistryPull(reg, node, input)
	require.NoError(t, out.GetError())
	require.Equal(t, steps, reg.calls)
	require.Contains(t, strings.Join(out.GetMessages(), "\n"), "requires minimum stackql version 'v1.1.0'")
}
