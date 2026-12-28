package querysubmit

import (
	"errors"
	"io"
	"sync"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/acid/binlog"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/logging"
	"github.com/stackql/stackql/internal/stackql/plan"
	"github.com/stackql/stackql/internal/stackql/planbuilder"
	"github.com/stackql/stackql/internal/stackql/primitivegraph"
	"github.com/stackql/stackql/internal/stackql/statementaudit"
)

var (
	_ QuerySubmitter = &basicQuerySubmitter{}
)

type QuerySubmitter interface {
	GetStatement() (sqlparser.Statement, bool)
	PrepareQuery(handlerCtx handler.HandlerContext) error
	SubmitQuery() internaldto.ExecutorOutput
	IsReadOnly() bool
	// Get the redo log entry.
	GetRedoLog() (binlog.LogEntry, bool)
	// Get the undo log entry.
	GetUndoLog() (binlog.LogEntry, bool)
	GetPrimitiveGraphHolder() (primitivegraph.PrimitiveGraphHolder, bool)
}

func NewQuerySubmitter() QuerySubmitter {
	return &basicQuerySubmitter{}
}

type basicQuerySubmitter struct {
	audit      statementaudit.Event
	queryPlan  plan.Plan
	handlerCtx handler.HandlerContext
	cancel     func()
	ownsCall   bool
	redaction  omnisdk.Redaction
}

func (qs *basicQuerySubmitter) GetRedoLog() (binlog.LogEntry, bool) {
	if qs.queryPlan == nil {
		return nil, false
	}
	return qs.queryPlan.GetRedoLog()
}

func (qs *basicQuerySubmitter) GetPrimitiveGraphHolder() (primitivegraph.PrimitiveGraphHolder, bool) {
	return qs.queryPlan.GetInstructions(), true
}

func (qs *basicQuerySubmitter) GetUndoLog() (binlog.LogEntry, bool) {
	if qs.queryPlan == nil {
		return nil, false
	}
	return qs.queryPlan.GetUndoLog()
}

func (qs *basicQuerySubmitter) IsReadOnly() bool {
	if qs.queryPlan == nil {
		return true
	}
	return qs.queryPlan.IsReadOnly()
}

func (qs *basicQuerySubmitter) GetStatement() (sqlparser.Statement, bool) {
	if qs.queryPlan == nil {
		return nil, false
	}
	return qs.queryPlan.GetStatement()
}

func (qs *basicQuerySubmitter) PrepareQuery(handlerCtx handler.HandlerContext) (failure error) {
	qs.audit = statementaudit.Start()
	defer func() {
		if failure != nil {
			outcome := "error"
			if errors.Is(failure, authorization.ErrDenied) {
				outcome = "denied"
			}
			qs.audit.End(outcome)
		}
	}()
	protectedStatement, err := qs.authorize(handlerCtx)
	if err != nil {
		return err
	}
	call, err := handler.BeginCall(handlerCtx, handlerCtx.GetExecutionContext())
	if err != nil {
		if qs.cancel != nil {
			qs.cancel()
		}
		return err
	}
	qs.audit.Identify(call.Scope().EffectivePrincipal())
	release := qs.cancel
	qs.cancel = func() {
		_ = call.Close()
		if release != nil {
			release()
		}
	}
	if err = qs.audit.Reserve(); err != nil {
		qs.cancel()
		return err
	}
	qs.ownsCall = true
	qs.redaction = call.Policies().Disclosure().Redaction()
	if protectedStatement != nil && qs.redaction != nil {
		if err = checkDisclosure(protectedStatement, qs.redaction); err != nil {
			qs.cancel()
			return err
		}
	}
	handlerCtx.SetExecutionContext(call)
	qs.handlerCtx = handlerCtx
	logging.GetLogger().Debugln("PrepareQuery() invoked...")
	pb := planbuilder.NewPlanBuilder()
	plan, err := pb.BuildPlanFromContext(handlerCtx)
	qs.queryPlan = plan
	if err != nil && qs.cancel != nil {
		qs.cancel()
	}
	return err
}

func (qs *basicQuerySubmitter) SubmitQuery() internaldto.ExecutorOutput {
	var out internaldto.ExecutorOutput
	streaming := false
	if qs.audit != nil {
		if stmt, ok := qs.GetStatement(); ok {
			qs.audit.Resource(accessmanagement.StatementResource(stmt))
		}
	}
	defer func() {
		if qs.audit == nil || streaming {
			return
		}
		if out == nil || out.GetError() != nil {
			qs.audit.End("error")
		} else {
			qs.audit.End("ok")
		}
	}()
	result := qs.executeGraph()
	// A cancelled graph must not be reported as a successful empty result.
	if err := qs.handlerCtx.GetExecutionContext().Err(); err != nil && result.GetError() == nil {
		if stream := result.GetSQLResult(); stream != nil {
			_ = stream.Close()
		}
		if qs.cancel != nil {
			qs.cancel()
		}
		return internaldto.NewErroneousExecutorOutput(err)
	}
	streaming = qs.attachStream(result)
	out = result
	return out
}

// Read-only snapshots live through streaming, and release their deadline timer at EOF/close.
type callerStream struct {
	audit statementaudit.Event
	sqldata.ISQLResultStream
	cancel    func()
	once      sync.Once
	redaction omnisdk.Redaction
}

func (s *callerStream) Read() (sqldata.ISQLResult, error) {
	row, err := s.ISQLResultStream.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			s.finish("ok")
		} else {
			s.finish("error")
		}
	}
	if row != nil && s.redaction != nil {
		row = s.mask(row)
	}
	return row, err
}
func (s *callerStream) Close() error {
	err := s.ISQLResultStream.Close()
	if err != nil {
		s.finish("error")
	} else {
		s.finish("closed")
	}
	return err
}

// Prevent expressions or aliases from recovering a protected input. Star
// expansion is covered by the output stream and provider projection policy.
func checkDisclosure(stmt sqlparser.Statement, policy omnisdk.Redaction) error {
	return sqlparser.Walk(func(n sqlparser.SQLNode) (bool, error) {
		if col, ok := n.(*sqlparser.ColName); ok && policy.Drop(col.Name.GetRawVal(), false) {
			return false, authorization.ErrDenied
		}
		return true, nil
	}, stmt)
}

func (s *callerStream) finish(outcome string) {
	s.once.Do(func() {
		s.cancel()
		if s.audit != nil {
			s.audit.End(outcome)
		}
	})
}

func (qs *basicQuerySubmitter) authorize(handlerCtx handler.HandlerContext) (sqlparser.Statement, error) {
	var protectedStatement sqlparser.Statement
	if manager := handlerCtx.GetAccessManager(); manager != nil {
		caller, runCtx, cancel, err := manager.Establish(handlerCtx.GetExecutionContext())
		if err != nil {
			return nil, err
		}
		qs.cancel = cancel
		if caller != nil && caller.Principal() != nil {
			qs.audit.Identify(caller.Principal().ID())
		}
		handlerCtx.SetCaller(caller)
		handlerCtx.SetExecutionContext(runCtx)
		statement, err := sqlparser.Parse(handlerCtx.GetQuery())
		protectedStatement = statement
		if err == nil {
			qs.audit.Resource(accessmanagement.StatementResource(statement))
			err = accessmanagement.CheckStatement(runCtx, caller, statement)
		}
		if err != nil {
			cancel()
			return nil, err
		}
	}
	return protectedStatement, nil
}

func (qs *basicQuerySubmitter) executeGraph() internaldto.ExecutorOutput {
	logging.GetLogger().Debugln("SubmitQuery() invoked...")
	pl := internaldto.NewBasicPrimitiveContext(
		nil,
		qs.handlerCtx.GetOutfile(),
		qs.handlerCtx.GetOutErrFile(),
	)
	var permit omnisdk.Reservation
	if qs.ownsCall {
		call := omnisdk.ClientFromContext(qs.handlerCtx.GetExecutionContext())
		if call == nil {
			qs.cancel()
			return internaldto.NewErroneousExecutorOutput(omnisdk.ErrClientLimit)
		}
		var err error
		permit, err = call.Acquire(call, omnisdk.Demand{Statement: true})
		if err != nil {
			qs.cancel()
			return internaldto.NewErroneousExecutorOutput(err)
		}
	}
	if permit != nil {
		defer permit.Release()
	}
	return qs.queryPlan.GetInstructions().GetPrimitiveGraph().Execute(pl)
}

func (s *callerStream) mask(row sqldata.ISQLResult) sqldata.ISQLResult {
	columns := row.GetColumns()
	if len(columns) == 0 {
		columns = s.GetColumns()
	}
	var masked []int
	for i, c := range columns {
		if c != nil && s.redaction.Drop(c.GetName(), false) {
			masked = append(masked, i)
		}
	}
	if len(masked) == 0 {
		return row
	}
	rows := make([]sqldata.ISQLRow, 0, len(row.GetRows()))
	for _, source := range row.GetRows() {
		data := append([]any(nil), source.GetRowDataNaive()...)
		for _, i := range masked {
			if i < len(data) {
				data[i] = nil
			}
		}
		rows = append(rows, sqldata.NewSQLRow(data))
	}
	return sqldata.NewSQLResult(columns, row.GetRowsAffected(), row.GetInsertId(), rows)
}

func (qs *basicQuerySubmitter) attachStream(result internaldto.ExecutorOutput) bool {
	if qs.cancel == nil || (!qs.ownsCall && !qs.queryPlan.IsReadOnly()) {
		return false
	}
	stream := result.GetSQLResult()
	if stream == nil {
		qs.cancel()
		return false
	}
	bounded := &callerStream{ISQLResultStream: stream, cancel: qs.cancel, redaction: qs.redaction}
	if result.GetError() == nil {
		bounded.audit = qs.audit
	}
	result.SetSQLResultFn(func() sqldata.ISQLResultStream { return bounded })
	return bounded.audit != nil
}
