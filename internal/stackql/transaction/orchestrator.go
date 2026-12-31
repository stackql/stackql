package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/intrinsic"
	"github.com/stackql/stackql/internal/stackql/querysubmit"
	"github.com/stackql/stackql/internal/stackql/statementaudit"
)

type providerTransactionHost interface {
	handler.HandlerContext
	ProviderTransaction() (*omnisdk.TransactionSession, omnisdk.TransactionHandle, bool)
	BeginProviderTransaction(context.Context) error
	ClearProviderTransaction()
}

// Orchestrator translates SQL control statements; Omni owns transaction semantics.
type Orchestrator interface {
	ProcessQueryOrQueries(handler.HandlerContext) ([]internaldto.ExecutorOutput, bool)
}
type omniOrchestrator struct{}
type queuedSQL struct {
	SQL string `json:"sql"`
}

func NewOrchestrator(_ handler.HandlerContext) (Orchestrator, error) { return &omniOrchestrator{}, nil }

// testFaultPanicEnv is test-only fault injection: when set, a request whose
// SQL contains its value panics, so black-box tests can prove containment.
const testFaultPanicEnv = "STACKQL_TEST_FAULT_PANIC"

func (o *omniOrchestrator) ProcessQueryOrQueries(hc handler.HandlerContext) ([]internaldto.ExecutorOutput, bool) {
	if marker := os.Getenv(testFaultPanicEnv); marker != "" && strings.Contains(hc.GetRawQuery(), marker) {
		panic("injected fault: " + testFaultPanicEnv)
	}
	host, ok := hc.(providerTransactionHost)
	if !ok {
		return providerTransactionError(fmt.Errorf("transaction host is unavailable")), true
	}
	pieces, err := sqlparser.SplitStatementToPieces(hc.GetRawQuery())
	if err != nil {
		return rejectStatement(host, err), true
	}
	var output []internaldto.ExecutorOutput
	for _, sql := range pieces {
		if sql == "" {
			continue
		}
		var result []internaldto.ExecutorOutput
		_, _, active := host.ProviderTransaction()
		statement, parseErr := sqlparser.Parse(sql)
		// Outside a transaction each statement stands alone, so a failure does not stop
		// the rest of the batch. Inside one, the first failure ends the batch.
		if parseErr != nil {
			output = append(output, rejectStatement(host, parseErr)...)
			if active {
				break
			}
			continue
		}
		transactional := active || transactionControl(statement)
		if transactional {
			result = markTransactionFailures(o.auditedTransaction(host, sql, statement))
		} else {
			result = []internaldto.ExecutorOutput{executeProviderSQL(host, host.GetExecutionContext(), sql)}
		}
		output = append(output, result...)
		if transactional && transactionOutputFailed(result) {
			break
		}
	}
	return output, len(output) > 0
}
func transactionCaller(host providerTransactionHost) (context.Context, func(), error) {
	originalCtx, originalCaller := host.GetExecutionContext(), host.GetCaller()
	ctx := originalCtx
	cancel := func() {}
	if manager := host.GetAccessManager(); manager != nil {
		caller, authCtx, release, err := manager.Establish(originalCtx)
		if err != nil {
			return nil, func() {}, err
		}
		ctx, cancel = authCtx, release
		host.SetCaller(caller)
	}
	call, err := handler.BeginCall(host, ctx)
	if err != nil {
		host.SetCaller(originalCaller)
		cancel()
		return nil, func() {}, err
	}
	host.SetExecutionContext(call)
	return call, func() {
		host.SetExecutionContext(originalCtx)
		host.SetCaller(originalCaller)
		_ = call.Close()
		cancel()
	}, nil
}
func executeProviderSQL(host providerTransactionHost, ctx context.Context, sql string) internaldto.ExecutorOutput {
	local := host.Clone()
	local.SetQuery(sql)
	local.SetExecutionContext(ctx)
	stmt := querysubmit.NewQuerySubmitter()
	if err := stmt.PrepareQuery(local); err != nil {
		return internaldto.NewErroneousExecutorOutput(err)
	}
	return stmt.SubmitQuery()
}
func (o *omniOrchestrator) auditedTransaction(
	host providerTransactionHost, sql string, statement sqlparser.Statement,
) []internaldto.ExecutorOutput {
	requestCtx := host.GetExecutionContext()
	ctx, finish, err := transactionCaller(host)
	if err != nil {
		return providerTransactionError(err)
	}
	defer finish()
	event := statementaudit.Start()
	event.Resource(accessmanagement.StatementResource(statement))
	if caller := host.GetCaller(); caller != nil && caller.Principal() != nil {
		event.Identify(caller.Principal().ID())
	}
	if err = event.Reserve(); err != nil {
		return providerTransactionError(err)
	}
	results := o.runTransaction(host, sql, statement, requestCtx, ctx)
	if transactionOutputFailed(results) {
		event.End("error")
	} else {
		event.End("ok")
	}
	return results
}

func (o *omniOrchestrator) runTransaction(
	host providerTransactionHost, sql string, statement sqlparser.Statement, requestCtx, ctx context.Context,
) []internaldto.ExecutorOutput {
	if _, begin := statement.(*sqlparser.Begin); begin {
		if err := host.BeginProviderTransaction(ctx); err != nil {
			return providerTransactionError(err)
		}
		_, handle, _ := host.ProviderTransaction()
		return []internaldto.ExecutorOutput{
			internaldto.NewNopEmptyExecutorOutput([]string{"transaction begun: " + handle.ID()}),
		}
	}
	session, handle, active := host.ProviderTransaction()
	if !active {
		return providerTransactionError(fmt.Errorf("no active provider transaction"))
	}
	if intrinsic.ProviderTransactionControlQuery(statement) {
		return []internaldto.ExecutorOutput{executeProviderSQL(host, requestCtx, sql)}
	}
	var err error
	var output []internaldto.ExecutorOutput
	drain := func() error {
		return drainProviderStatements(host, ctx, session, handle, &output)
	}

	switch statement.(type) {
	case *sqlparser.Rollback:
		return rollbackTransaction(host, session, handle)
	case *sqlparser.Commit:
		if err = drain(); err == nil {
			err = session.Commit(omnisdk.ClientFromContext(ctx), handle)
		}
		if err != nil {
			return withError(output, err)
		}
		host.ClearProviderTransaction()
		return append(output, internaldto.NewNopEmptyExecutorOutput([]string{"transaction committed"}))
	case *sqlparser.Insert, *sqlparser.Update, *sqlparser.Delete:
		queued, admissionErr := queueProviderMutation(host, ctx, session, handle, statement)
		if admissionErr != nil {
			_ = session.Abort(omnisdk.ClientFromContext(ctx), handle, admissionErr)
			return providerTransactionError(admissionErr)
		}
		if queued {
			return []internaldto.ExecutorOutput{
				internaldto.NewNopEmptyExecutorOutput([]string{"mutating statement queued"}),
			}
		}
	case *sqlparser.Show, *sqlparser.DescribeTable, *sqlparser.DescribeMethod, *sqlparser.Explain:
		// Registry metadata reads do not observe provider writes, so they neither drain nor abort.
		return []internaldto.ExecutorOutput{executeProviderSQL(host, requestCtx, sql)}
	case *sqlparser.Select, *sqlparser.Union, *sqlparser.ParenSelect:
		// A read is a dependency barrier: preceding writes must be observed.

	default:
		return abortTransaction(ctx, session, handle, fmt.Errorf("statement cannot execute inside a provider transaction"))
	}
	if err = drain(); err != nil {
		return withError(output, err)
	}
	// Normal submission owns its fresh authentication context and streaming lifetime.
	result := executeProviderSQL(host, requestCtx, sql)
	if result.GetError() != nil {
		_ = session.Abort(omnisdk.ClientFromContext(ctx), handle, result.GetError())
	}
	return append(output, result)
}

// withError reports err once: a drained statement that failed is already in output.
func withError(output []internaldto.ExecutorOutput, err error) []internaldto.ExecutorOutput {
	if transactionOutputFailed(output) {
		return output
	}
	return append(output, internaldto.NewErroneousExecutorOutput(err))
}

func abortTransaction(ctx context.Context, session *omnisdk.TransactionSession,
	handle omnisdk.TransactionHandle, err error,
) []internaldto.ExecutorOutput {
	_ = session.Abort(omnisdk.ClientFromContext(ctx), handle, err)
	return providerTransactionError(err)
}

// Rollback succeeds only when Omni has completed durable compensation.
func rollbackTransaction(host providerTransactionHost,
	session *omnisdk.TransactionSession, handle omnisdk.TransactionHandle,
) []internaldto.ExecutorOutput {
	if err := intrinsic.RollbackProviderTransaction(host, session, handle); err != nil {
		return providerTransactionError(err)
	}
	host.ClearProviderTransaction()
	return []internaldto.ExecutorOutput{internaldto.NewNopEmptyExecutorOutput([]string{"Rollback OK"})}
}

// Parser failures must reach the same authenticated abort gate as execution failures.
func rejectStatement(host providerTransactionHost, cause error) []internaldto.ExecutorOutput {
	session, handle, active := host.ProviderTransaction()
	if !active {
		return providerTransactionError(cause)
	}
	ctx, finish, authErr := transactionCaller(host)
	if authErr != nil {
		return markTransactionFailures(providerTransactionError(errors.Join(cause, authErr)))
	}
	defer finish()
	cause = errors.Join(cause, session.Abort(omnisdk.ClientFromContext(ctx), handle, cause))
	return markTransactionFailures(providerTransactionError(cause))
}

// Preserve identifier boundaries when persisting SQL for later parsing.
func formatQueuedSQL(buf *sqlparser.TrackedBuffer, node sqlparser.SQLNode) {
	if table, ok := node.(sqlparser.TableName); ok {
		first := true
		parts := []sqlparser.TableIdent{table.QualifierThird, table.QualifierSecond, table.Qualifier, table.Name}
		for _, part := range parts {
			if part.IsEmpty() {
				continue
			}
			if !first {
				buf.WriteByte('.')
			}
			buf.WriteByte('"')
			buf.WriteString(strings.ReplaceAll(part.GetRawVal(), "\"", "\"\""))
			buf.WriteByte('"')
			first = false
		}
		return
	}
	node.Format(buf)
}

func transactionOutputFailed(output []internaldto.ExecutorOutput) bool {
	for _, result := range output {
		if result.GetError() != nil {
			return true
		}
	}
	return false
}

func queueProviderMutation(host providerTransactionHost, ctx context.Context,
	session *omnisdk.TransactionSession, handle omnisdk.TransactionHandle, statement sqlparser.Statement,
) (bool, error) {
	if err := intrinsic.ProviderTransactionMutation(host, statement); err != nil {
		return false, err
	}
	cfg, err := session.Configuration(omnisdk.ClientFromContext(ctx), handle)
	if err != nil {
		return false, err
	}
	if cfg.Mode != omnisdk.TransactionLazy || mutationReturnsRows(statement) {
		return false, nil
	}
	if err = host.ResolveVariables(statement); err != nil {
		return false, err
	}
	formatted := sqlparser.NewTrackedBuffer(formatQueuedSQL)
	formatted.Myprintf("%v", statement)
	payload, err := json.Marshal(queuedSQL{SQL: formatted.String()})
	if err != nil {
		return false, err
	}
	if err = session.Queue(omnisdk.ClientFromContext(ctx), handle, payload); err != nil {
		return false, err
	}
	return true, nil
}

func mutationReturnsRows(statement sqlparser.Statement) bool {
	switch node := statement.(type) {
	case *sqlparser.Insert:
		return len(node.SelectExprs) > 0
	case *sqlparser.Update:
		return len(node.SelectExprs) > 0
	case *sqlparser.Delete:
		return len(node.SelectExprs) > 0
	default:
		return false
	}
}

func drainProviderStatements(host providerTransactionHost, ctx context.Context,
	session *omnisdk.TransactionSession, handle omnisdk.TransactionHandle, output *[]internaldto.ExecutorOutput,
) error {
	return session.Drain(omnisdk.ClientFromContext(ctx), handle,
		func(runCtx context.Context, payload json.RawMessage) error {
			var queued queuedSQL
			if err := json.Unmarshal(payload, &queued); err != nil {
				return err
			}
			result := executeProviderSQL(host, runCtx, queued.SQL)
			*output = append(*output, result)
			return result.GetError()
		})
}

func providerTransactionError(err error) []internaldto.ExecutorOutput {
	return []internaldto.ExecutorOutput{internaldto.NewErroneousExecutorOutput(err)}
}

func transactionControl(statement sqlparser.Statement) bool {
	switch statement.(type) {
	case *sqlparser.Begin, *sqlparser.Commit, *sqlparser.Rollback:
		return true
	default:
		return false
	}
}

// Transaction failures must remain failures even when caller auth is disabled.
type transactionError struct{ error }

func (e transactionError) Unwrap() error            { return e.error }
func (e transactionError) TransactionFailure() bool { return true }
func markTransactionFailures(results []internaldto.ExecutorOutput) []internaldto.ExecutorOutput {
	for i, result := range results {
		if err := result.GetError(); err != nil {
			results[i] = internaldto.NewErroneousExecutorOutput(transactionError{err})
		}
	}
	return results
}
