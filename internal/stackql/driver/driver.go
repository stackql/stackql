package driver

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/logging"
	"github.com/stackql/stackql/internal/stackql/paramdecoder"
	"github.com/stackql/stackql/internal/stackql/queryshape"
	"github.com/stackql/stackql/internal/stackql/responsehandler"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
	"github.com/stackql/stackql/internal/stackql/transaction"
	"github.com/stackql/stackql/internal/stackql/util"
	"github.com/stackql/stackql/pkg/txncounter"

	sqlbackend "github.com/stackql/psql-wire/pkg/sqlbackend"
)

var (
	_ StackQLDriver                    = &basicStackQLDriver{}
	_ sqlbackend.IExtendedQueryBackend = &basicStackQLDriver{}
	_ sqlbackend.SQLBackendFactory     = &basicStackQLDriverFactory{}
	_ StackQLDriverFactory             = &basicStackQLDriverFactory{}
)

type StackQLDriverFactory interface {
	NewSQLDriver() (StackQLDriver, error)
}

type basicStackQLDriverFactory struct {
	isCaptureDebug bool
	handlerCtx     handler.HandlerContext
}

func (sdf *basicStackQLDriverFactory) NewSQLBackend() (sqlbackend.ISQLBackend, error) {
	return sdf.newSQLDriver()
}

func (sdf *basicStackQLDriverFactory) NewSQLDriver() (StackQLDriver, error) {
	return sdf.newSQLDriver()
}

func (sdf *basicStackQLDriverFactory) newSQLDriver() (StackQLDriver, error) {
	txCtr, err := getTxnCounterManager(sdf.handlerCtx.GetSQLEngine())
	if err != nil {
		return nil, err
	}
	clonedCtx := sdf.handlerCtx.NewClientContext()
	txnOrchestrator, orcErr := transaction.NewOrchestrator(clonedCtx)
	if orcErr != nil {
		return nil, orcErr
	}
	clonedCtx.SetTxnCounterMgr(txCtr)
	buf := &debugCapture{}
	if sdf.isCaptureDebug {
		logging.GetLogger().Debugln("debug mode enabled")
		clonedCtx.SetOutErrFile(buf)
	}
	rv := &basicStackQLDriver{
		debugBuf:        buf,
		handlerCtx:      clonedCtx,
		txnOrchestrator: txnOrchestrator,
		shapeInferrer:   queryshape.NewInferrer(clonedCtx),
		paramDecoder:    paramdecoder.NewDecoder(),
		stmtCache:       make(map[string]*stmtMeta),
		portalCache:     make(map[string]*portalMeta),
	}
	return rv, nil
}

func NewStackQLDriverFactory(handlerCtx handler.HandlerContext, isCaptureDebug bool) sqlbackend.SQLBackendFactory {
	return &basicStackQLDriverFactory{
		isCaptureDebug: isCaptureDebug,
		handlerCtx:     handlerCtx,
	}
}

func getTxnCounterManager(sqlEngine sqlengine.SQLEngine) (txncounter.Manager, error) {
	genID, err := sqlEngine.GetCurrentGenerationID()
	if err != nil {
		genID, err = sqlEngine.GetNextGenerationID()
		if err != nil {
			return nil, err
		}
	}
	sessionID, err := sqlEngine.GetNextSessionID(genID)
	if err != nil {
		return nil, err
	}
	return txncounter.NewTxnCounterManager(genID, sessionID), nil
}

// StackQLDriver lifetimes map to the concept of "session".
// It is responsible for handling queries
// and their bounding transactions.
type StackQLDriver interface {
	sqlbackend.ISQLBackend
	ProcessDryRun(string)
	ProcessQuery(string)
	ProcessQueryWithError(string) error
}

func (dr *basicStackQLDriver) ProcessDryRun(query string) {
	resultMap := map[string]map[string]interface{}{
		"1": {
			"query": query,
		},
	}
	logging.GetLogger().Debugln("dryrun query underway...")
	response := util.PrepareResultSet(internaldto.NewPrepareResultSetDTO(nil, resultMap, nil, nil, nil, nil,
		dr.handlerCtx.GetTypingConfig(),
	))
	responsehandler.HandleResponse(dr.handlerCtx, response) //nolint:errcheck // TODO: investigate
}

func (dr *basicStackQLDriver) ProcessQuery(query string) { _ = dr.ProcessQueryWithError(query) }

func (dr *basicStackQLDriver) ProcessQueryWithError(query string) error {
	clonedCtx := dr.handlerCtx.Clone()
	clonedCtx.SetRawQuery(query)
	clonedCtx.SetQueryStartTime(time.Now())
	responses, ok := dr.processQueryOrQueries(clonedCtx)
	var firstErr error
	if ok {
		for _, r := range responses {
			if err := responsehandler.HandleResponse(clonedCtx, r); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

type stmtMeta struct {
	query     string
	paramOIDs []uint32
	columns   []sqldata.ISQLColumn
}

type portalMeta struct {
	stmtName string
}

type basicStackQLDriver struct {
	postgresBinding func(context.Context) context.Context
	debugBuf        *debugCapture
	handlerCtx      handler.HandlerContext
	txnOrchestrator transaction.Orchestrator
	shapeInferrer   queryshape.Inferrer
	paramDecoder    paramdecoder.Decoder
	stmtCache       map[string]*stmtMeta
	portalCache     map[string]*portalMeta
}

// maxDebugNoticeBytes bounds the debug output retained for one statement.
const maxDebugNoticeBytes = 64 << 10

const debugTruncatedNotice = "\n... debug output truncated"

// debugCapture retains at most maxDebugNoticeBytes of debug output between
// reads, so a session never accumulates or replays earlier statements' notices.
type debugCapture struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	truncated bool
}

func (d *debugCapture) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if room := maxDebugNoticeBytes - d.buf.Len(); len(p) > room {
		d.buf.Write(p[:max(room, 0)])
		d.truncated = true
		return len(p), nil
	}
	return d.buf.Write(p)
}

// take returns the output captured since the previous call and clears it.
func (d *debugCapture) take() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.buf.String()
	if d.truncated {
		out += debugTruncatedNotice
	}
	d.buf.Reset()
	d.truncated = false
	return out
}

func (dr *basicStackQLDriver) GetDebugStr() string {
	if dr.debugBuf != nil {
		return dr.debugBuf.take()
	}
	return ""
}

// Close releases per-session state when the wire server ends the session,
// including a session discarded after a recovered panic.
func (dr *basicStackQLDriver) Close() error {
	dr.stmtCache = nil
	dr.portalCache = nil
	if dr.debugBuf != nil {
		dr.debugBuf.take()
	}
	return nil
}

func (dr *basicStackQLDriver) CloneSQLBackend() sqlbackend.ISQLBackend {
	return &basicStackQLDriver{
		handlerCtx: dr.handlerCtx.NewClientContext(),
	}
}

//nolint:revive // TODO: review
func (dr *basicStackQLDriver) HandleSimpleQuery(ctx context.Context, query string) (sqldata.ISQLResultStream, error) {
	if dr.postgresBinding != nil {
		ctx = dr.postgresBinding(ctx)
	} else if !accessmanagement.Remote(ctx) {
		ctx = accessmanagement.WithEvidence(ctx, authentication.Evidence{})
	}
	dr.handlerCtx.SetExecutionContext(ctx)
	dr.handlerCtx.SetRawQuery(query)
	if isEmptyStatement(query) {
		// Mirrors PostgreSQL's EmptyQueryResponse: a statement containing only
		// whitespace and/or comments is a no-op, not a parse error. This keeps
		// liveness probes such as pgx's Conn.Ping (which sends "-- ping") working.
		return sqldata.NewSimpleSQLResultStream(sqldata.NewSQLResult(nil, 0, 0, nil)), nil
	}
	res, ok := dr.processQueryOrQueries(dr.handlerCtx)
	if !ok {
		return nil, fmt.Errorf("no SQLresults available")
	}
	r := res[0]
	if r.GetError() != nil {
		return nil, fmt.Errorf("query returns error: %w", r.GetError())
	}
	return r.GetSQLResult(), nil
}

// isEmptyStatement reports whether query consists of nothing but whitespace
// and/or SQL comments ("-- ..." or "/* ... */"), per the same rule Postgres
// uses to decide whether to reply with an EmptyQueryResponse instead of
// executing anything.
func isEmptyStatement(query string) bool {
	const (
		blockCommentOpen  = "/*"
		blockCommentClose = "*/"
	)

	i := 0
	n := len(query)
	for i < n {
		switch {
		case query[i] == ' ' || query[i] == '\t' || query[i] == '\n' || query[i] == '\r':
			i++
		case strings.HasPrefix(query[i:], "--"):
			if idx := strings.IndexByte(query[i:], '\n'); idx >= 0 {
				i += idx + 1
			} else {
				i = n
			}
		case strings.HasPrefix(query[i:], blockCommentOpen):
			idx := strings.Index(query[i+len(blockCommentOpen):], blockCommentClose)
			if idx < 0 {
				return false // unterminated comment; let the parser report it
			}
			i += len(blockCommentOpen) + idx + len(blockCommentClose)
		default:
			return false
		}
	}
	return true
}

func (dr *basicStackQLDriver) SplitCompoundQuery(s string) ([]string, error) {
	res := []string{}
	var beg int
	var inDoubleQuotes bool

	for i := 0; i < len(s); i++ {
		if s[i] == ';' && !inDoubleQuotes {
			res = append(res, s[beg:i])
			beg = i + 1
		} else if s[i] == '"' {
			if !inDoubleQuotes {
				inDoubleQuotes = true
			} else if i > 0 && s[i-1] != '\\' {
				inDoubleQuotes = false
			}
		}
	}
	return append(res, s[beg:]), nil
}

func NewStackQLDriver(handlerCtx handler.HandlerContext) (StackQLDriver, error) {
	txnOrchestrator, orcErr := transaction.NewOrchestrator(handlerCtx)
	if orcErr != nil {
		return nil, orcErr
	}
	return &basicStackQLDriver{
		handlerCtx:      handlerCtx,
		txnOrchestrator: txnOrchestrator,
		shapeInferrer:   queryshape.NewInferrer(handlerCtx),
		paramDecoder:    paramdecoder.NewDecoder(),
		stmtCache:       make(map[string]*stmtMeta),
		portalCache:     make(map[string]*portalMeta),
	}, nil
}

func (dr *basicStackQLDriver) HandleParse(
	ctx context.Context, stmtName string, query string, paramOIDs []uint32,
) ([]uint32, error) {
	// Infer result columns at parse time and cache for Describe/Execute.
	columns := dr.shapeInferrer.InferResultColumns(query)
	dr.stmtCache[stmtName] = &stmtMeta{
		query:     query,
		paramOIDs: paramOIDs,
		columns:   columns,
	}
	return paramOIDs, nil
}

func (dr *basicStackQLDriver) HandleBind(
	ctx context.Context, portalName string, stmtName string,
	paramFormats []int16, paramValues [][]byte, resultFormats []int16,
) error {
	dr.portalCache[portalName] = &portalMeta{
		stmtName: stmtName,
	}
	return nil
}

func (dr *basicStackQLDriver) HandleDescribeStatement(
	ctx context.Context, stmtName string, query string, paramOIDs []uint32,
) ([]uint32, []sqldata.ISQLColumn, error) {
	if cached, ok := dr.stmtCache[stmtName]; ok {
		return cached.paramOIDs, cached.columns, nil
	}
	// Fallback: infer on the fly (shouldn't happen if Parse was called first).
	columns := dr.shapeInferrer.InferResultColumns(query)
	return paramOIDs, columns, nil
}

func (dr *basicStackQLDriver) HandleDescribePortal(
	ctx context.Context, portalName string, stmtName string, query string, paramOIDs []uint32,
) ([]sqldata.ISQLColumn, error) {
	if portal, portalFound := dr.portalCache[portalName]; portalFound {
		if cached, stmtFound := dr.stmtCache[portal.stmtName]; stmtFound {
			return cached.columns, nil
		}
	}
	return dr.shapeInferrer.InferResultColumns(query), nil
}

func (dr *basicStackQLDriver) HandleExecute(
	ctx context.Context, portalName string, stmtName string, query string,
	paramFormats []int16, paramValues [][]byte, resultFormats []int16, maxRows int32,
) (sqldata.ISQLResultStream, error) {
	// Look up cached param OIDs for format-aware decoding.
	var paramOIDs []uint32
	if portal, portalFound := dr.portalCache[portalName]; portalFound {
		if cached, stmtFound := dr.stmtCache[portal.stmtName]; stmtFound {
			paramOIDs = cached.paramOIDs
		}
	}
	// Decode params (handles both text and binary formats).
	decodedStrings, err := dr.paramDecoder.DecodeParams(paramOIDs, paramFormats, paramValues)
	if err != nil {
		return nil, fmt.Errorf("parameter decoding error: %w", err)
	}
	resolved := queryshape.SubstituteDecodedParams(query, decodedStrings)
	return dr.HandleSimpleQuery(ctx, resolved)
}

func (dr *basicStackQLDriver) HandleCloseStatement(ctx context.Context, stmtName string) error {
	delete(dr.stmtCache, stmtName)
	return nil
}

func (dr *basicStackQLDriver) HandleClosePortal(ctx context.Context, portalName string) error {
	delete(dr.portalCache, portalName)
	return nil
}

func (dr *basicStackQLDriver) processQueryOrQueries(
	handlerCtx handler.HandlerContext,
) ([]internaldto.ExecutorOutput, bool) {
	return dr.txnOrchestrator.ProcessQueryOrQueries(handlerCtx)
}

// BindPostgres attaches the transport verifier before processing statements.
func (dr *basicStackQLDriver) BindPostgres(bind func(context.Context) context.Context) {
	dr.postgresBinding = bind
}
