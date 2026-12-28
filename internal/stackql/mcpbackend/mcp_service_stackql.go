package mcpbackend

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/sirupsen/logrus"
	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/buildinfo"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	runtimedto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/transaction"
	"github.com/stackql/stackql/pkg/mcp_server"
	"github.com/stackql/stackql/pkg/mcp_server/dto"
	"github.com/stackql/stackql/pkg/mcp_server/render"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

var (
	_ mcp_server.Backend = mcp_server.Backend(nil)
)

const (
	unlimitedRowLimit int = -1
	// forbiddenIdentifierCharacters extends the CLI registry command's guard
	// (see internal/stackql/cmd/registry.go) to all whitespace.  Interrogator
	// methods that interpolate user-supplied identifiers reject these
	// characters rather than substituting / escaping them.
	forbiddenIdentifierCharacters string = " ;\\\t\r\n"
	// forbiddenProviderCharacters additionally applies to the provider, which
	// names a directory beneath the document root: quotes would let a caller
	// smuggle in a quoted identifier carrying a path such as "../".
	forbiddenProviderCharacters string = "\"'`/"
)

// serverBuildInfo carries the runtime + build-time metadata reported by the
// server_info MCP tool. The interface and concrete struct are both unexported;
// callers construct via NewServerBuildInfo and pass the value through.
type serverBuildInfo interface {
	version() string
	commit() string
	buildDate() string
	platform() string
	transport() string
	sqlBackend() string
	providerRegistry() string
	mode() string
}

type immutableServerBuildInfo struct {
	versionStr          string
	commitStr           string
	buildDateStr        string
	platformStr         string
	transportStr        string
	sqlBackendStr       string
	providerRegistryStr string
	modeStr             string
}

func (s *immutableServerBuildInfo) version() string          { return s.versionStr }
func (s *immutableServerBuildInfo) commit() string           { return s.commitStr }
func (s *immutableServerBuildInfo) buildDate() string        { return s.buildDateStr }
func (s *immutableServerBuildInfo) platform() string         { return s.platformStr }
func (s *immutableServerBuildInfo) transport() string        { return s.transportStr }
func (s *immutableServerBuildInfo) sqlBackend() string       { return s.sqlBackendStr }
func (s *immutableServerBuildInfo) providerRegistry() string { return s.providerRegistryStr }
func (s *immutableServerBuildInfo) mode() string             { return s.modeStr }

// NewServerBuildInfo composes build-time identifiers and runtime values into a
// single value carried by the backend. Fields are written exactly once here.
// The returned interface is unexported; callers pass it straight into the
// backend constructors and never read individual fields outside this package.
//
// `mode` is the server's mode string (read_only, safe, delete_safe, full_access).
// The back-compat `is_read_only` flag on server_info is derived by ServerInfo()
// from this value.
func NewServerBuildInfo(
	bi buildinfo.BuildInfo,
	transport, sqlBackend, providerRegistry, mode string,
) serverBuildInfo { //nolint:revive // intentional: unexported return for data-carrier rule
	return &immutableServerBuildInfo{
		versionStr:          bi.GetSemVersion(),
		commitStr:           bi.GetShortCommitSHA(),
		buildDateStr:        bi.GetDate(),
		platformStr:         bi.GetPlatform(),
		transportStr:        transport,
		sqlBackendStr:       sqlBackend,
		providerRegistryStr: providerRegistry,
		modeStr:             mode,
	}
}

// StackqlInterrogator builds StackQL SQL strings for the metadata tools.
type StackqlInterrogator interface {
	GetShowProviders(dto.HierarchyInput, string) (string, error)
	GetShowServices(dto.HierarchyInput, string) (string, error)
	GetShowResources(dto.HierarchyInput, string) (string, error)
	GetShowMethods(dto.HierarchyInput) (string, error)
	GetDescribeMethod(dto.HierarchyInput) (string, error)
	GetQueryJSON(dto.QueryJSONInput) (string, error)
	GetRegistryList(provider string) (string, error)
	GetRegistryPull(provider, version string) (string, error)
}

type simpleStackqlInterrogator struct{}

func NewSimpleStackqlInterrogator() StackqlInterrogator {
	return &simpleStackqlInterrogator{}
}

// checkHierarchyIdentifiers stops a second statement riding in on an
// interpolated hierarchy identifier, and a provider escaping the document root.
func checkHierarchyIdentifiers(hI dto.HierarchyInput) error {
	if strings.ContainsAny(hI.Provider, forbiddenProviderCharacters) || strings.Contains(hI.Provider, "..") {
		return fmt.Errorf("forbidden characters in provider")
	}
	for _, identifier := range []string{hI.Provider, hI.Service, hI.Resource, hI.Method} {
		if strings.ContainsAny(identifier, forbiddenIdentifierCharacters) {
			return fmt.Errorf("forbidden characters in provider, service, resource or method")
		}
	}
	return nil
}

func (s *simpleStackqlInterrogator) GetShowProviders(_ dto.HierarchyInput, likeStr string) (string, error) {
	sb := strings.Builder{}
	sb.WriteString("SHOW PROVIDERS")
	if likeStr != "" {
		sb.WriteString(" LIKE '")
		sb.WriteString(likeStr)
		sb.WriteString("'")
	}
	return sb.String(), nil
}

func (s *simpleStackqlInterrogator) GetShowServices(hI dto.HierarchyInput, likeStr string) (string, error) {
	if hI.Provider == "" {
		return "", fmt.Errorf("provider not specified")
	}
	if err := checkHierarchyIdentifiers(hI); err != nil {
		return "", err
	}
	sb := strings.Builder{}
	sb.WriteString("SHOW SERVICES IN ")
	sb.WriteString(hI.Provider)
	if likeStr != "" {
		sb.WriteString(" LIKE '")
		sb.WriteString(likeStr)
		sb.WriteString("'")
	}
	return sb.String(), nil
}

func (s *simpleStackqlInterrogator) GetShowResources(hI dto.HierarchyInput, likeString string) (string, error) {
	if hI.Provider == "" || hI.Service == "" {
		return "", fmt.Errorf("provider and / or service not specified")
	}
	if err := checkHierarchyIdentifiers(hI); err != nil {
		return "", err
	}
	sb := strings.Builder{}
	sb.WriteString("SHOW RESOURCES IN ")
	sb.WriteString(hI.Provider)
	sb.WriteString(".")
	sb.WriteString(hI.Service)
	if likeString != "" {
		sb.WriteString(" LIKE '")
		sb.WriteString(likeString)
		sb.WriteString("'")
	}
	return sb.String(), nil
}

func (s *simpleStackqlInterrogator) GetShowMethods(hI dto.HierarchyInput) (string, error) {
	if hI.Provider == "" || hI.Service == "" || hI.Resource == "" {
		return "", fmt.Errorf("provider, service and / or resource not specified")
	}
	if err := checkHierarchyIdentifiers(hI); err != nil {
		return "", err
	}
	sb := strings.Builder{}
	sb.WriteString("SHOW METHODS IN ")
	sb.WriteString(hI.Provider)
	sb.WriteString(".")
	sb.WriteString(hI.Service)
	sb.WriteString(".")
	sb.WriteString(hI.Resource)
	return sb.String(), nil
}

func (s *simpleStackqlInterrogator) GetDescribeMethod(hI dto.HierarchyInput) (string, error) {
	if hI.Provider == "" || hI.Service == "" || hI.Resource == "" || hI.Method == "" {
		return "", fmt.Errorf("provider, service, resource and / or method not specified")
	}
	if err := checkHierarchyIdentifiers(hI); err != nil {
		return "", err
	}
	if hI.Depth < 0 || hI.Depth > 32 {
		return "", fmt.Errorf("depth must be between 1 and 32")
	}
	// Preserve discovery of host-native relations, which have no provider schema graph.
	if strings.EqualFold(hI.Provider, "stackql_preview") {
		if hI.Depth > 1 || hI.Path != "" || hI.ParamType != "" || hI.IncludeGlobal {
			return "", fmt.Errorf("schema drill-down requires a document-backed provider")
		}
		extended := ""
		if hI.Descriptions {
			extended = " EXTENDED"
		}
		// Quote each segment: a method (or service, or resource) may be named
		// after a keyword such as `list`, which the parser rejects bare in
		// this position. A quoted identifier parses as a plain identifier,
		// and doubling an embedded quote keeps the statement well formed.
		quoteIdent := func(value string) string {
			return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
		}
		return fmt.Sprintf("DESCRIBE METHOD%s %s.%s.%s.%s", extended, quoteIdent(hI.Provider), quoteIdent(hI.Service), quoteIdent(hI.Resource), quoteIdent(hI.Method)), nil
	}
	quote := func(value string) string {
		return "'" + strings.ReplaceAll(strings.ReplaceAll(value, "\\", "\\\\"), "'", "''") + "'"
	}
	query := "SELECT * FROM stackql_preview.metadata.method_fields WHERE provider = " + quote(hI.Provider) + " AND service = " + quote(hI.Service) + " AND resource = " + quote(hI.Resource) + " AND method = " + quote(hI.Method)
	if hI.Depth != 0 {
		query += " AND depth = " + strconv.Itoa(hI.Depth)
	}
	if hI.Path != "" {
		query += " AND path = " + quote(hI.Path)
	}
	if hI.ParamType != "" {
		query += " AND param_type = " + quote(hI.ParamType)
	}
	if hI.Descriptions {
		query += " AND descriptions = 'true'"
	}
	if hI.IncludeGlobal {
		query += " AND include_global = 'true'"
	}
	return query, nil
}

func (s *simpleStackqlInterrogator) GetQueryJSON(qI dto.QueryJSONInput) (string, error) {
	if qI.SQL == "" {
		return "", fmt.Errorf("no SQL provided")
	}
	return qI.SQL, nil
}

func (s *simpleStackqlInterrogator) GetRegistryList(provider string) (string, error) {
	if provider != "" && strings.ContainsAny(provider, forbiddenIdentifierCharacters) {
		return "", fmt.Errorf("forbidden characters in provider")
	}
	sb := strings.Builder{}
	sb.WriteString("REGISTRY LIST")
	if provider != "" {
		sb.WriteString(" ")
		sb.WriteString(provider)
	}
	sb.WriteString(";")
	return sb.String(), nil
}

func (s *simpleStackqlInterrogator) GetRegistryPull(provider, version string) (string, error) {
	if provider == "" {
		return "", fmt.Errorf("provider not specified")
	}
	if strings.ContainsAny(provider, forbiddenIdentifierCharacters) ||
		strings.ContainsAny(version, forbiddenIdentifierCharacters) {
		return "", fmt.Errorf("forbidden characters in provider or version")
	}
	sb := strings.Builder{}
	sb.WriteString("REGISTRY PULL ")
	sb.WriteString(provider)
	if version != "" {
		sb.WriteString(" ")
		sb.WriteString(version)
	}
	sb.WriteString(";")
	return sb.String(), nil
}

type stackqlMCPService struct {
	txnOrchestrator transaction.Orchestrator
	interrogator    StackqlInterrogator
	handlerCtx      handler.HandlerContext
	logger          *logrus.Logger
	serverInfo      serverBuildInfo
	// envFile is the path re-sourced by reload_credentials
	// (issue #688); empty means none configured.
	envFile string
}

func NewStackqlMCPBackendService(
	txnOrchestrator transaction.Orchestrator,
	handlerCtx handler.HandlerContext,
	logger *logrus.Logger,
	serverInfo serverBuildInfo,
	envFile string,
) (mcp_server.Backend, error) {
	if logger == nil {
		logger = logrus.New()
		logger.SetLevel(logrus.InfoLevel)
	}
	if handlerCtx == nil {
		return nil, fmt.Errorf("handler context is nil")
	}
	if txnOrchestrator == nil {
		return nil, fmt.Errorf("transaction orchestrator is nil")
	}
	return &stackqlMCPService{
		txnOrchestrator: txnOrchestrator,
		interrogator:    NewSimpleStackqlInterrogator(),
		logger:          logger,
		handlerCtx:      handlerCtx,
		serverInfo:      serverInfo,
		envFile:         envFile,
	}, nil
}

// modeReadOnly is the on-wire mode string equivalent to the historical
// `read_only: true` flag.  Duplicated here (rather than importing
// pkg/mcp_server/policy) to keep this internal package free of cross-package
// dependencies on the public MCP surface.
const modeReadOnly = "read_only"

func (b *stackqlMCPService) Ping(_ context.Context) error {
	return nil
}

func (b *stackqlMCPService) Close() error {
	return nil
}

func (b *stackqlMCPService) ServerInfo(_ context.Context, _ any) (dto.ServerInfoOutput, error) {
	mode := b.serverInfo.mode()
	return dto.ServerInfoOutput{
		Version:          b.serverInfo.version(),
		Commit:           b.serverInfo.commit(),
		BuildDate:        b.serverInfo.buildDate(),
		Platform:         b.serverInfo.platform(),
		Transport:        b.serverInfo.transport(),
		SQLBackend:       b.serverInfo.sqlBackend(),
		ProviderRegistry: b.serverInfo.providerRegistry(),
		Mode:             mode,
		ReadOnly:         mode == modeReadOnly,
	}, nil
}

func (b *stackqlMCPService) RunQueryJSON(ctx context.Context, input dto.QueryJSONInput) (dto.QueryResultDTO, error) {
	q, qErr := b.interrogator.GetQueryJSON(input)
	if qErr != nil {
		return dto.QueryResultDTO{}, qErr
	}
	rows, messages, extractErr := b.withContext(ctx).extractQueryResults(q, input.RowLimit)
	if extractErr != nil {
		return dto.QueryResultDTO{}, extractErr
	}
	return dto.QueryResultDTO{Rows: rows, Messages: messages}, nil
}

func (b *stackqlMCPService) runPreprocessedQueryJSON(ctx context.Context, query string, rowLimit int) ([]map[string]interface{}, error) {
	// Metadata tools (SHOW / DESCRIBE / EXPLAIN) keep their rows-only shape;
	// per-statement messages surface only through RunQueryJSON.
	results, _, extractErr := b.withContext(ctx).extractQueryResults(query, rowLimit)
	if extractErr != nil {
		return nil, extractErr
	}
	return results, nil
}

// upstreamStatusCodeRegex matches the status code fragments Omni embeds in
// upstream response error strings, eg "HTTP response error.  Status code 403.",
// "Response error.  Status code 429." and "http response status code: 503".
var upstreamStatusCodeRegex = regexp.MustCompile(`(?i)status(?: code)?:?\s*(\d{3})`) //nolint:gochecknoglobals // compiled once

// isRetryableHTTPStatus classifies upstream statuses for MCP clients:
// 408 / 429 / 5xx are worth retrying, other 4xx are not (issue #670).
func isRetryableHTTPStatus(status int) bool {
	return status == http.StatusRequestTimeout ||
		status == http.StatusTooManyRequests ||
		status >= http.StatusInternalServerError
}

// Credential resolution fails before any HTTP request and carries no upstream status.
func isCredentialResolutionError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "credentials error") ||
		strings.Contains(msg, "references empty string") ||
		strings.Contains(msg, "custom credentials cannot be used")
}

// queryProviderName extracts the provider of the first provider-qualified
// table or method in the statement; error decoration only, "" when unknown.
func queryProviderName(query string) string {
	stmt, err := sqlparser.Parse(query)
	if err != nil {
		return ""
	}
	rv := ""
	//nolint:errcheck // the visitor never errors
	sqlparser.Walk(func(node sqlparser.SQLNode) (bool, error) {
		if rv != "" {
			return false, nil
		}
		switch n := node.(type) {
		case *sqlparser.Exec:
			rv = internaldto.ResolveMethodTerminalHeirarchyIdentifiers(n.MethodName).GetProviderStr()
		case sqlparser.TableName:
			rv = internaldto.ResolveResourceTerminalHeirarchyIdentifiers(n).GetProviderStr()
		}
		return true, nil
	}, stmt)
	return rv
}

// classifyBackendError decorates a statement error for the MCP surface:
// upstream HTTP statuses get a {"http_status", "retryable"} prefix (issue
// #670), credential resolution failures name the recovery sequence (issue
// #688), anything else keeps the historical prefix.
func classifyBackendError(err error, providerName string) error {
	match := upstreamStatusCodeRegex.FindStringSubmatch(err.Error())
	if match == nil {
		if isCredentialResolutionError(err) {
			scope := ""
			if providerName != "" {
				scope = fmt.Sprintf(" for provider '%s'", providerName)
			}
			return fmt.Errorf(
				"credential resolution failed%s (%w) - fix the configured env file, "+
					"call reload_credentials, then retry",
				scope,
				err,
			)
		}
		return fmt.Errorf("failed to extract query results: %w", err)
	}
	status, convErr := strconv.Atoi(match[1])
	if convErr != nil {
		return fmt.Errorf("failed to extract query results: %w", err)
	}
	return fmt.Errorf(
		`upstream http error: {"http_status": %d, "retryable": %t}: %w`,
		status,
		isRetryableHTTPStatus(status),
		err,
	)
}

// ExecQuery returns {messages, timestamp}: messages is the orchestrator's
// per-statement message list (eg "The operation was despatched successfully"),
// timestamp is the wall-clock dispatch time.  The reverse-proxy backend
// returns a different shape ({timestamp, rows_affected?, last_insert_id?})
// because it goes through database/sql Exec instead of the orchestrator.
// Robot assertions that target both backends must rely only on `timestamp`.
func (b *stackqlMCPService) ExecQuery(ctx context.Context, query string) (map[string]any, error) {
	return b.withContext(ctx).execQuery(query)
}

func (b *stackqlMCPService) ValidateQuery(ctx context.Context, query string) ([]map[string]any, error) {
	explainQuery, err := explainStatement(query)
	if err != nil {
		return nil, err
	}
	return b.runPreprocessedQueryJSON(ctx, explainQuery, unlimitedRowLimit)
}

// explainStatement wraps query in EXPLAIN for validate_select_query, which every
// mode allows, so the composed text must parse as exactly one EXPLAIN.  The
// explicit format keeps the parser off its EXPLAIN <table> (DESCRIBE)
// alternative, which otherwise rejects a leading WITH, and leaves no room for
// an ANALYZE prefix.
func explainStatement(query string) (string, error) {
	explainQuery := "EXPLAIN FORMAT = TRADITIONAL " + query
	stmt, err := sqlparser.Parse(explainQuery)
	if err != nil {
		return "", err
	}
	if _, isExplain := stmt.(*sqlparser.Explain); !isExplain {
		return "", fmt.Errorf("validate_select_query accepts a single SELECT, INSERT, UPDATE or DELETE statement")
	}
	return explainQuery, nil
}

func (b *stackqlMCPService) execQuery(query string) (map[string]any, error) {
	rv := map[string]any{}
	r, _, ok := b.applyQuery(query)
	if !ok {
		return rv, fmt.Errorf("failed to extract query results")
	}
	messages := []string{}
	var rows []map[string]interface{}
	for _, resp := range r {
		if respErr := resp.GetError(); respErr != nil {
			return rv, classifyBackendError(respErr, queryProviderName(query))
		}
		messages = append(messages, resp.GetMessages()...)
		if stream := resp.GetSQLResult(); stream != nil {
			var err error
			rows, _, err = drainSQLRowStream(stream, rows, 0, unlimitedRowLimit)
			if closeErr := stream.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return rv, classifyBackendError(err, queryProviderName(query))
			}
		}
	}
	if len(rows) > 0 {
		rv["rows"] = rows
	}
	rv["messages"] = messages
	rv["timestamp"] = nowTimestamp()
	return rv, nil
}

// MCP needs upstream failures as structured tool errors.
type strictHandlerContext struct{ handler.HandlerContext }

func (h strictHandlerContext) GetRuntimeContext() runtimedto.RuntimeCtx {
	runtime := h.HandlerContext.GetRuntimeContext()
	runtime.StrictUpstreamErrors = true
	return runtime
}
func (h strictHandlerContext) Clone() handler.HandlerContext {
	return strictHandlerContext{h.HandlerContext.Clone()}
}

func (h strictHandlerContext) NewClientContext() handler.HandlerContext {
	return strictHandlerContext{h.HandlerContext.NewClientContext()}
}

func (b *stackqlMCPService) getUpdatedHandlerCtx(
	query string,
) (handler.HandlerContext, *statementMessageCapture, error) {
	clonedCtx := b.handlerCtx.Clone()
	clonedCtx.SetRawQuery(query)
	// The engine writes per-statement diagnostics (eg upstream 404 bodies for
	// reads presented as empty tables) to the context's OutErrFile.  Tee the
	// clone's writer through a bounded capture so those diagnostics can be
	// attributed to exactly this statement; the operator-visible stream is
	// unchanged.  Clone() copies the writer field by value, so this never
	// leaks to the parent context or to concurrent statements.
	capture := newStatementMessageCapture()
	if existing := clonedCtx.GetOutErrFile(); existing != nil {
		clonedCtx.SetOutErrFile(io.MultiWriter(existing, capture))
	} else {
		clonedCtx.SetOutErrFile(capture)
	}
	return strictHandlerContext{clonedCtx}, capture, nil
}

func (b *stackqlMCPService) applyQuery(query string) ([]internaldto.ExecutorOutput, *statementMessageCapture, bool) {
	updatedCtx, capture, ctxErr := b.getUpdatedHandlerCtx(query)
	if ctxErr != nil {
		return nil, nil, false
	}
	r, ok := b.txnOrchestrator.ProcessQueryOrQueries(updatedCtx)
	return r, capture, ok
}

//nolint:gocognit // single bounded drain loop plus error classification
func (b *stackqlMCPService) extractQueryResults(
	query string,
	rowLimit int,
) ([]map[string]interface{}, []string, error) {
	r, capture, ok := b.applyQuery(query)
	if !ok {
		return nil, nil, fmt.Errorf("failed to extract query results")
	}
	// Initialise as empty (not nil) so a zero-row result survives downstream
	// JSON-array schema validation on QueryResultDTO.Rows.  This pairs with
	// fix 1 (returning ok regardless of len(rv)) so empty results render as
	// "**no results**" rather than failing extraction.
	rv := []map[string]interface{}{}
	rowCount := 0
	var respMessages []string
	for _, resp := range r {
		if respErr := resp.GetError(); respErr != nil {
			// Propagate the statement error (with upstream HTTP status
			// classification where available) rather than collapsing it
			// into an indistinct empty result (issue #670).
			return nil, nil, classifyBackendError(respErr, queryProviderName(query))
		}
		respMessages = append(respMessages, resp.GetMessages()...)
		// PrepareResultSet emits a nil SQLResult when RowMap is empty (eg
		// REGISTRY LIST against an empty registry).  That's a zero-row
		// result, not an extraction failure: skip the stream and continue.
		sqlRowStream := resp.GetSQLResult()
		if sqlRowStream == nil {
			continue
		}
		var drainErr error
		rv, rowCount, drainErr = drainSQLRowStream(sqlRowStream, rv, rowCount, rowLimit)
		if drainErr != nil {
			return nil, nil, classifyBackendError(drainErr, queryProviderName(query))
		}
	}
	return rv, capture.drain(respMessages), nil
}

// drainSQLRowStream reads `stream` to EOF (or until rowLimit is reached),
// appending each batch's rows and propagating stream errors.  A positive
// rowLimit caps the total number of rows retained, including when a single
// batch (or the batch delivered alongside EOF) overshoots it.
func drainSQLRowStream(
	stream sqldata.ISQLResultStream,
	rv []map[string]interface{},
	rowCount, rowLimit int,
) ([]map[string]interface{}, int, error) {
	for {
		row, err := stream.Read()
		if err == io.EOF {
			if row != nil {
				rv, rowCount = appendRowsWithinLimit(rv, row.ToArr(), rowCount, rowLimit)
			}
			return rv, rowCount, nil
		}
		if err != nil {
			return rv, rowCount, err
		}
		if row == nil {
			return rv, rowCount, fmt.Errorf("result stream returned no batch before EOF")
		}
		rv, rowCount = appendRowsWithinLimit(rv, row.ToArr(), rowCount, rowLimit)
		if rowLimit > 0 && rowCount >= rowLimit {
			return rv, rowCount, nil
		}
	}
}

// appendRowsWithinLimit appends `batch` to `rv`, truncating the batch so the
// running total never exceeds a positive rowLimit.
func appendRowsWithinLimit(
	rv []map[string]interface{},
	batch []map[string]interface{},
	rowCount, rowLimit int,
) ([]map[string]interface{}, int) {
	if rowLimit > 0 {
		remaining := rowLimit - rowCount
		if remaining < 0 {
			remaining = 0
		}
		if len(batch) > remaining {
			batch = batch[:remaining]
		}
	}
	return append(rv, render.ScalarRows(batch)...), rowCount + len(batch)
}

func (b *stackqlMCPService) DescribeMethod(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetDescribeMethod(hI)
	if qErr != nil {
		return nil, qErr
	}
	return b.runPreprocessedQueryJSON(ctx, q, unlimitedRowLimit)
}

func (b *stackqlMCPService) ListProviders(ctx context.Context) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowProviders(dto.HierarchyInput{}, "")
	if qErr != nil {
		return nil, qErr
	}
	return b.runPreprocessedQueryJSON(ctx, q, unlimitedRowLimit)
}

func (b *stackqlMCPService) ListServices(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowServices(hI, "")
	if qErr != nil {
		return nil, qErr
	}
	return b.runPreprocessedQueryJSON(ctx, q, hI.RowLimit)
}

func (b *stackqlMCPService) ListResources(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowResources(hI, "")
	if qErr != nil {
		return nil, qErr
	}
	return b.runPreprocessedQueryJSON(ctx, q, hI.RowLimit)
}

func (b *stackqlMCPService) ListMethods(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowMethods(hI)
	if qErr != nil {
		return nil, qErr
	}
	return b.runPreprocessedQueryJSON(ctx, q, hI.RowLimit)
}

func (b *stackqlMCPService) ListRegistry(ctx context.Context, input dto.RegistryInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetRegistryList(input.Provider)
	if qErr != nil {
		return nil, qErr
	}
	return b.runPreprocessedQueryJSON(ctx, q, unlimitedRowLimit)
}

func (b *stackqlMCPService) PullProvider(ctx context.Context, input dto.RegistryInput) (map[string]any, error) {
	q, qErr := b.interrogator.GetRegistryPull(input.Provider, input.Version)
	if qErr != nil {
		return nil, qErr
	}
	return b.ExecQuery(ctx, q)
}

func (b *stackqlMCPService) withContext(ctx context.Context) *stackqlMCPService {
	cloned := *b
	cloned.handlerCtx = b.handlerCtx.NewClientContext()
	cloned.handlerCtx.SetExecutionContext(transportContext(ctx))
	return &cloned
}

func transportContext(ctx context.Context) context.Context {
	if mcp_server.IsHTTPCall(ctx) && !accessmanagement.Remote(ctx) {
		ctx = accessmanagement.WithEvidence(ctx, authentication.Evidence{})
		if info := auth.TokenInfoFromContext(ctx); info != nil && info.UserID != "" {
			ctx = accessmanagement.WithOAuthSubject(ctx, info.UserID, info.Expiration)
		}
	}
	return ctx
}
