package intrinsic

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq/oid"
	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/iqlerror"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

const methodPredicate = "method"

const defaultBatchSize = 100

const defaultFlushInterval = 50 * time.Millisecond

func relationName(path string) string {
	return strings.ReplaceAll(path, ".", "_")
}

func requiredParamNames(method omnisdk.Method) []string {
	var names []string
	for _, param := range method.Params {
		if param.Required {
			names = append(names, param.Name)
		}
	}
	return names
}

func dataTables(ctx queryContext) ([]table, error) {
	resources, err := omnisdk.Default().Resources(clientCall(ctx), ".*")
	if err != nil {
		return nil, fmt.Errorf("intrinsic: cannot read omnisdk catalog: %w", err)
	}
	out := make([]table, 0, len(resources))
	for _, resource := range resources {
		out = append(out, dataTable(resource))
	}
	return out, nil
}

func dataTable(resource omnisdk.Resource) table {
	return table{
		service:     auditService,
		name:        relationName(resource.Path),
		description: resource.Summary,
		columns:     schemaColumns(resource.Schema),
	}
}

func schemaColumns(schema map[string]any) []column {
	required, ok := schema["required"].([]string)
	if !ok {
		return nil
	}
	properties, _ := schema["properties"].(map[string]any)
	cols := make([]column, 0, len(required))
	for _, name := range required {
		property, _ := properties[name].(map[string]any)
		cols = append(cols, column{name: name, dataType: schemaTypeOf(property)})
	}
	return cols
}

func lookupDataRelation(ctx queryContext, name string) (omnisdk.Resource, bool) {
	resources, err := omnisdk.Default().Resources(clientCall(ctx), ".*")
	if err != nil {
		return omnisdk.Resource{}, false
	}
	for _, resource := range resources {
		if strings.EqualFold(name, relationName(resource.Path)) {
			return resource, true
		}
	}
	return omnisdk.Resource{}, false
}

func pickMethod(call omnisdk.ClientContext, resourcePath string, params map[string]string) (omnisdk.Method, error) {
	methods, err := omnisdk.Default().Methods(call, resourcePath)
	if err != nil {
		return omnisdk.Method{}, err
	}
	if explicit, ok := params[methodPredicate]; ok {
		for _, method := range methods {
			if strings.EqualFold(method.Path, explicit) || strings.EqualFold(lastSegment(method.Path), explicit) {
				return method, nil
			}
		}
		return omnisdk.Method{}, fmt.Errorf(
			"intrinsic: resource '%s' has no method '%s'", resourcePath, explicit)
	}
	var satisfied []omnisdk.Method
	for _, method := range methods {
		if satisfiedBy(method, params) {
			satisfied = append(satisfied, method)
		}
	}
	switch len(satisfied) {
	case 1:
		return satisfied[0], nil
	case 0:
		return omnisdk.Method{}, fmt.Errorf(
			"intrinsic: no method of '%s' has its required parameters supplied; run SHOW METHODS IN %s.%s.%s",
			resourcePath, ProviderName, auditService, relationName(resourcePath))
	default:
		return omnisdk.Method{}, fmt.Errorf(
			"intrinsic: several methods of '%s' are satisfiable (%s); disambiguate with %s = '<name>'",
			resourcePath, strings.Join(methodPaths(satisfied), ", "), methodPredicate)
	}
}

func satisfiedBy(method omnisdk.Method, params map[string]string) bool {
	for _, name := range requiredParamNames(method) {
		if params[name] == "" {
			return false
		}
	}
	return true
}

func methodPaths(methods []omnisdk.Method) []string {
	out := make([]string, 0, len(methods))
	for _, method := range methods {
		out = append(out, method.Path)
	}
	return out
}

func lastSegment(path string) string {
	if idx := strings.LastIndex(path, "."); idx >= 0 {
		return path[idx+1:]
	}
	return path
}

// apiRequestTimeout preserves the CLI zero value as an explicit disable.
func apiRequestTimeout(ctx queryContext) time.Duration {
	seconds := ctx.GetRuntimeContext().APIRequestTimeout
	if seconds == 0 {
		return -1
	}
	return time.Duration(seconds) * time.Second
}

func openStream(
	ctx queryContext, resourcePath string, params map[string]string,
	exprs sqlparser.SelectExprs) (*rowStream, error) {
	method, err := pickMethod(clientCall(ctx), resourcePath, params)
	if err != nil {
		return nil, err
	}
	credentials, err := providerAuthByProvider(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	input := previewCfg
	args := omnisdk.Args{
		Params:                params,
		AuthByProvider:        credentials,
		Endpoint:              input.getEndpoint(),
		InsecureSkipTLSVerify: input.getInsecureSkipTLSVerify() || ctx.GetRuntimeContext().AllowInsecure,
		Tuning: omnisdk.Tuning{
			RequestTimeout:   apiRequestTimeout(ctx),
			MaxResponseBytes: int64(ctx.GetRuntimeContext().HTTPMaxResponseBytes),
		},
		CredentialDestinations: dto.GetCredentialDestinations(ctx.GetRuntimeContext().HTTPCredentialDestinations),
	}
	if err = configureCaller(ctx, &args); err != nil {
		return nil, err
	}
	plan, err := omnisdk.Default().New(clientCall(ctx), method.Path, args)
	if err != nil {
		return nil, err
	}
	rows, err := plan.Open(clientCall(ctx))
	if err != nil {
		return nil, err
	}
	selected, projectionErr := projection(exprs, schemaColumns(method.Schema))
	if projectionErr != nil {
		return nil, projectionErr
	}
	return &rowStream{
		rows:          rows,
		columns:       selected,
		batchSize:     input.getBatchSize(),
		flushInterval: input.getFlushInterval(),
	}, nil
}

type rowStream struct {
	suppressFailedHeaders bool
	rows                  omnisdk.Rows
	batchSize             int
	flushInterval         time.Duration
	produced              chan omnisdk.Row
	producerOnce          sync.Once
	producerStop          chan struct{}
	producerErr           error
	stopOnce              sync.Once
	closeOnce             sync.Once
	columns               []column
	table                 sqldata.ISQLTable
	projection            sqlparser.SelectExprs
	outputs               []string
	emptyColumns          func() []column
	typCfg                columnFactory
	done                  bool
}

type columnFactory interface {
	GetPlaceholderColumn(table sqldata.ISQLTable, colName string, colOID oid.Oid) sqldata.ISQLColumn
}

func (rs *rowStream) Read() (sqldata.ISQLResult, error) {
	if rs.done {
		if err := rs.streamErr(); err != nil {
			return rs.errorResult(), err
		}
		return rs.result(nil), io.EOF
	}
	rs.startProducer()
	size := rs.batchSize
	if size < 1 {
		size = defaultBatchSize
	}
	batch := make([]omnisdk.Row, 0, size)
	// Block for the first row, then take whatever else has arrived within the
	// flush interval. A batch is therefore a cap, not a threshold: a result
	// smaller than the batch still reaches the caller promptly.
	row, ok := <-rs.produced
	if !ok {
		rs.done = true
		if err := rs.streamErr(); err != nil {
			return rs.errorResult(), err
		}
		return rs.result(nil), io.EOF
	}
	batch = append(batch, row)
	deadline := time.After(rs.flushIntervalOrDefault())
	for len(batch) < size {
		select {
		case next, more := <-rs.produced:
			if !more {
				rs.done = true
				if err := rs.streamErr(); err != nil {
					//nolint:nilerr // Deliver the buffered rows before reporting this error on the next read.
					return rs.result(batch), nil
				}
				return rs.result(batch), io.EOF
			}
			batch = append(batch, next)
		case <-deadline:
			return rs.result(batch), nil
		}
	}
	return rs.result(batch), nil
}

func (rs *rowStream) errorResult() sqldata.ISQLResult {
	if rs.suppressFailedHeaders {
		return nil
	}
	return rs.result(nil)
}

func (rs *rowStream) flushIntervalOrDefault() time.Duration {
	if rs.flushInterval <= 0 {
		return defaultFlushInterval
	}
	return rs.flushInterval
}

// startProducer pulls the cursor on its own goroutine, so a read can bound how
// long it waits for a batch to fill without abandoning rows already produced.
func (rs *rowStream) startProducer() {
	rs.producerOnce.Do(func() {
		rs.produced = make(chan omnisdk.Row)
		stop := rs.producerStopChannel()
		go func() {
			defer close(rs.produced)
			defer iqlerror.RecoverAsError(&rs.producerErr, "row producer")
			defer rs.rows.Close()
			for rs.rows.Next() {
				select {
				case rs.produced <- rs.rows.Row():
				case <-stop:
					return
				}
			}
		}()
	})
}

// streamErr is read only after the producer has closed rs.produced.
func (rs *rowStream) streamErr() error {
	if rs.producerErr != nil {
		return rs.producerErr
	}
	return rs.rows.Err()
}

func (rs *rowStream) resolveColumns(batch []omnisdk.Row) {
	if len(rs.columns) > 0 {
		return
	}
	if len(rs.outputs) > 0 {
		rs.columns = outputColumns(rs.outputs, batch)
		if len(batch) == 0 && len(rs.columns) == 0 && rs.emptyColumns != nil {
			rs.columns = rs.emptyColumns()
		}
		return
	}
	if len(batch) == 0 {
		return
	}
	for _, name := range sortedKeys(batch[0]) {
		rs.columns = append(rs.columns, column{name: name})
	}
	if len(rs.projection) > 0 {
		if selected, err := projection(rs.projection, rs.columns); err == nil {
			rs.columns = selected
		}
	}
}

func (rs *rowStream) result(batch []omnisdk.Row) sqldata.ISQLResult {
	rs.resolveColumns(batch)
	columns := rs.GetColumns()
	rows := make([]sqldata.ISQLRow, 0, len(batch))
	for _, row := range batch {
		values := make([]interface{}, 0, len(rs.columns))
		for _, col := range rs.columns {
			values = append(values, textValue(row[col.sourceKey()]))
		}
		rows = append(rows, sqldata.NewSQLRow(values))
	}
	return sqldata.NewSQLResult(columns, uint64(len(rows)), 0, rows)
}

func (rs *rowStream) GetColumns() []sqldata.ISQLColumn {
	columns := make([]sqldata.ISQLColumn, 0, len(rs.columns))
	for _, col := range rs.columns {
		columns = append(columns, rs.typCfg.GetPlaceholderColumn(rs.table, col.name, col.oid()))
	}
	return columns
}

// outputColumns lays the columns out in select-list order. A star is filled
// from the first row's keys that no named output claims, so it waits for a row;
// a list without one is known before any arrives.
func outputColumns(outputs []string, batch []omnisdk.Row) []column {
	named := make(map[string]bool, len(outputs))
	hasStar := false
	for _, name := range outputs {
		if name == starOutput {
			hasStar = true
			continue
		}
		named[name] = true
	}
	if hasStar && len(batch) == 0 {
		return nil
	}
	out := make([]column, 0, len(outputs))
	for _, name := range outputs {
		if name != starOutput {
			out = append(out, column{name: name})
			continue
		}
		for _, key := range sortedKeys(batch[0]) {
			if !named[key] {
				out = append(out, column{name: key})
			}
		}
	}
	return out
}

func (rs *rowStream) Write(sqldata.ISQLResult) error {
	return fmt.Errorf("intrinsic: omnisdk result stream is read-only")
}

func (rs *rowStream) producerStopChannel() chan struct{} {
	rs.stopOnce.Do(func() { rs.producerStop = make(chan struct{}) })
	return rs.producerStop
}

func (rs *rowStream) Close() error {
	stop := rs.producerStopChannel()
	rs.closeOnce.Do(func() { close(stop) })
	return rs.rows.Close()
}

func sortedKeys(row omnisdk.Row) []string {
	keys := make([]string, 0, len(row))
	for key := range row {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func selectFunc(
	ctx queryContext,
	node *sqlparser.Select,
	currentProvider string,
) (func() internaldto.ExecutorOutput, bool) {
	prepared, relations, execErr := prepareExecRelations(ctx, node)
	if execErr != nil {
		return refuse(execErr), true
	}
	if len(relations) > 0 {
		return docSelectFunc(ctx, prepared, currentProvider, relations)
	}
	if execute, handled := storedSelectFunc(ctx, node, currentProvider); handled {
		return execute, true
	}
	if isDoc, err := fromDocProviders(node.From, currentProvider); isDoc {
		if err != nil {
			return refuse(err), true
		}
		return docSelectFunc(ctx, node, currentProvider)
	}
	if len(node.From) != 1 {
		return nil, false
	}
	aliased, ok := node.From[0].(*sqlparser.AliasedTableExpr)
	if !ok {
		return nil, false
	}
	tableName, ok := aliased.Expr.(sqlparser.TableName)
	if !ok {
		return nil, false
	}
	if service, isPreview := previewService(tableName.QualifierSecond.GetRawVal(),
		tableName.Qualifier.GetRawVal(), currentProvider); isPreview {
		return previewSelectFunc(ctx, node, service, tableName.Name.GetRawVal())
	}
	if !strings.EqualFold(tableName.Qualifier.GetRawVal(), auditService) ||
		!IsProvider(resolveProvider(tableName.QualifierSecond.GetRawVal(), currentProvider)) {
		return nil, false
	}
	resource, ok := lookupDataRelation(ctx, tableName.Name.GetRawVal())
	if !ok {
		return nil, false
	}
	if unsupported := unsupportedClauses(node); len(unsupported) > 0 {
		return func() internaldto.ExecutorOutput {
			return internaldto.NewErroneousExecutorOutput(fmt.Errorf(
				"relation '%s.%s.%s' streams its rows, so %s cannot be applied; remove %s from the query",
				ProviderName, auditService, relationName(resource.Path),
				strings.Join(unsupported, ", "), pluralClause(len(unsupported))))
		}, true
	}
	_, projectionErr := projection(node.SelectExprs, schemaColumns(resource.Schema))
	if projectionErr != nil {
		return func() internaldto.ExecutorOutput {
			return internaldto.NewErroneousExecutorOutput(fmt.Errorf(
				"relation '%s.%s.%s' streams its rows: %w",
				ProviderName, auditService, relationName(resource.Path), projectionErr))
		}, true
	}
	params, badPredicates := equalityPredicates(node.Where)
	if len(badPredicates) > 0 {
		return func() internaldto.ExecutorOutput {
			return internaldto.NewErroneousExecutorOutput(fmt.Errorf(
				"relation '%s.%s.%s' streams its rows, so only equality predicates are applied; "+
					"%s cannot be honoured",
				ProviderName, auditService, relationName(resource.Path),
				strings.Join(badPredicates, ", ")))
		}, true
	}
	return func() internaldto.ExecutorOutput {
		stream, err := openStream(ctx, resource.Path, params, node.SelectExprs)
		if err != nil {
			return internaldto.NewErroneousExecutorOutput(err)
		}
		stream.table = sqldata.NewSQLTable(0, relationName(resource.Path))
		stream.typCfg = ctx.GetTypingConfig()
		primed, readErr := newPrimedStream(stream)
		if readErr != nil {
			return internaldto.NewErroneousExecutorOutput(readErr)
		}
		return internaldto.NewExecutorOutput(primed, nil, nil, nil, nil)
	}, true
}

// unsupportedClauses names the parts of a select that the streaming path cannot
// honour. Rows never reach the SQL backend, so anything the backend would have
// applied has to be refused rather than quietly dropped.
func unsupportedClauses(node *sqlparser.Select) []string {
	var out []string
	if len(node.OrderBy) > 0 {
		out = append(out, "ORDER BY")
	}
	if len(node.GroupBy) > 0 {
		out = append(out, "GROUP BY")
	}
	if node.Having != nil {
		out = append(out, "HAVING")
	}
	if node.Distinct {
		out = append(out, "DISTINCT")
	}
	if node.Limit != nil {
		out = append(out, "LIMIT")
	}
	return out
}

// projection resolves the select list against the relation's columns. A star
// selects them all; named columns are emitted in the order asked for. Anything
// else - an aggregate, a function, a literal - needs the SQL backend, which
// streamed rows never reach, so it is refused rather than quietly dropped.
func projection(exprs sqlparser.SelectExprs, available []column) ([]column, error) {
	if len(exprs) == 1 {
		if _, isStar := exprs[0].(*sqlparser.StarExpr); isStar {
			return available, nil
		}
	}
	byName := make(map[string]column, len(available))
	for _, col := range available {
		byName[strings.ToLower(col.name)] = col
	}
	out := make([]column, 0, len(exprs))
	for _, expr := range exprs {
		aliased, isAliased := expr.(*sqlparser.AliasedExpr)
		if !isAliased {
			return nil, fmt.Errorf("'%s' cannot be applied to a streamed relation", sqlparser.String(expr))
		}
		colName, isCol := aliased.Expr.(*sqlparser.ColName)
		if !isCol {
			return nil, fmt.Errorf("'%s' cannot be applied to a streamed relation", sqlparser.String(expr))
		}
		found, ok := byName[strings.ToLower(colName.Name.GetRawVal())]
		if !ok {
			return nil, fmt.Errorf("column '%s' does not exist", colName.Name.GetRawVal())
		}
		if alias := aliased.As.GetRawVal(); alias != "" {
			found.name = alias
			found.sourceName = colName.Name.GetRawVal()
		}
		out = append(out, found)
	}
	return out, nil
}

func pluralClause(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

func equalityPredicates(where *sqlparser.Where) (map[string]string, []string) {
	params := map[string]string{}
	var bad []string
	if where == nil {
		return params, bad
	}
	var walk func(expr sqlparser.Expr)
	walk = func(expr sqlparser.Expr) {
		switch node := expr.(type) {
		case *sqlparser.AndExpr:
			walk(node.Left)
			walk(node.Right)
		case *sqlparser.ComparisonExpr:
			col, isCol := node.Left.(*sqlparser.ColName)
			val, isVal := node.Right.(*sqlparser.SQLVal)
			if !isCol || !isVal || node.Operator != sqlparser.EqualStr {
				bad = append(bad, sqlparser.String(expr))
				return
			}
			params[col.Name.GetRawVal()] = string(val.Val)
		default:
			bad = append(bad, sqlparser.String(expr))
		}
	}
	walk(where.Expr)
	return params, bad
}

type relationMethod struct {
	name           string
	description    string
	requiredParams []string
	sqlVerb        string
}

func (t table) methods(ctx queryContext) []relationMethod {
	viewMethod := []relationMethod{{
		name:        selectMethodName,
		description: "select-only intrinsic method",
	}}
	resource, ok := lookupDataRelation(ctx, t.name)
	if !ok {
		return viewMethod
	}
	sdkMethods, err := omnisdk.Default().Methods(clientCall(ctx), resource.Path)
	if err != nil {
		return viewMethod
	}
	out := make([]relationMethod, 0, len(sdkMethods))
	for _, method := range sdkMethods {
		out = append(out, relationMethod{
			name:           lastSegment(method.Path),
			description:    method.Summary,
			requiredParams: requiredParamNames(method),
		})
	}
	return out
}

func (t table) methodColumns(ctx queryContext, methodName string) ([]column, bool) {
	resource, ok := lookupDataRelation(ctx, t.name)
	if !ok {
		return nil, false
	}
	sdkMethods, err := omnisdk.Default().Methods(clientCall(ctx), resource.Path)
	if err != nil {
		return nil, false
	}
	for _, method := range sdkMethods {
		if strings.EqualFold(lastSegment(method.Path), methodName) ||
			strings.EqualFold(method.Path, methodName) {
			return schemaColumns(method.Schema), true
		}
	}
	return nil, false
}

var cloudProviders = map[string]string{ //nolint:gochecknoglobals // fixed mapping
	"aws":    "aws",
	"google": "google",
	"gcp":    "google",
	"azure":  "azure",
}

// providerAuthContext is the stackql auth context for the cloud behind a
// resource. It carries both the credentials and the tuning values.
func providerAuthContext(ctx queryContext, resourcePath string) *dto.AuthCtx {
	cloud, _, _ := strings.Cut(resourcePath, ".")
	providerName := authProviderName(cloud)
	authCtx, err := ctx.GetAuthContext(providerName)
	if err != nil {
		return nil
	}
	// Passing the document's own auth would bypass its alternatives; omnisdk picks among them.
	if host, ok := ctx.(interface{ DocumentSelectsAuth(string) bool }); ok && host.DocumentSelectsAuth(providerName) {
		return nil
	}
	return authCtx
}

func authProviderName(cloud string) string {
	cloud = strings.TrimPrefix(cloud, UnstablePrefix)
	if providerName, ok := cloudProviders[cloud]; ok {
		return providerName
	}
	// A document-driven provider is addressed by its own stackql name.
	return cloud
}

func providerAuthByProvider(ctx queryContext, cloud string) (map[string]*omnisdk.Auth, error) {
	if providerAddress(ctx, cloud) != cloud {
		return map[string]*omnisdk.Auth{}, nil
	}
	authCtx := providerAuthContext(ctx, cloud)
	if authCtx == nil {
		return map[string]*omnisdk.Auth{}, nil
	}
	credential := sessionAuth(ctx, authCtx)
	if authCtx.OAuthSession != nil {
		bearer, err := authCtx.OAuthSession.Auth(omnisdk.ClientFromContext(credentialDestinations(ctx, cloud)))
		if err != nil {
			return nil, err
		}
		credential = &bearer
	} else if authCtx.UsesInteractiveOAuth() || strings.EqualFold(authCtx.Type, dto.AuthAzureDeviceCode) {
		return nil, fmt.Errorf("OAuth sign-in required; run AUTH LOGIN %s INTERACTIVE", authProviderName(cloud))
	}
	return map[string]*omnisdk.Auth{authProviderName(cloud): credential}, nil
}

func omnisdkAuth(authCtx *dto.AuthCtx) *omnisdk.Auth { return dto.OmniAuth(authCtx) }

type primedStream struct {
	inner    *rowStream
	first    sqldata.ISQLResult
	firstErr error
	replayed bool
}

func newPrimedStream(inner *rowStream) (sqldata.ISQLResultStream, error) {
	first, err := inner.Read()
	if err != nil && !errors.Is(err, io.EOF) && (first == nil || len(first.GetColumns()) == 0) {
		inner.Close() //nolint:errcheck // the read error is the one worth reporting
		return nil, err
	}
	return &primedStream{inner: inner, first: first, firstErr: err}, nil
}

func (ps *primedStream) Read() (sqldata.ISQLResult, error) {
	if !ps.replayed {
		ps.replayed = true
		if ps.firstErr != nil && !errors.Is(ps.firstErr, io.EOF) {
			return ps.first, nil
		}
		return ps.first, ps.firstErr
	}
	if ps.firstErr != nil && !errors.Is(ps.firstErr, io.EOF) {
		return ps.inner.result(nil), ps.firstErr
	}
	return ps.inner.Read()
}

func (ps *primedStream) GetColumns() []sqldata.ISQLColumn {
	if ps.first == nil {
		return nil
	}
	return ps.first.GetColumns()
}

func (ps *primedStream) Write(sqldata.ISQLResult) error {
	return fmt.Errorf("intrinsic: omnisdk result stream is read-only")
}

func (ps *primedStream) Close() error {
	return ps.inner.Close()
}

func (c column) reportedType() string {
	switch c.dataType {
	case "":
		return columnType
	case "boolean":
		return "bool"
	case "unknown":
		return ""
	default:
		return c.dataType
	}
}

func (c column) oid() oid.Oid {
	return oid.T_text
}

func schemaTypeOf(property map[string]any) string {
	if lossless, ok := property["x-omnisdk-lossless"].(bool); ok && lossless {
		switch format, _ := property["format"].(string); format {
		case "int32", "int64":
			return "integer"
		case "float", "double":
			return "number"
		}
	}
	switch declared := property["type"].(type) {
	case string:
		return declared
	case []any:
		for _, member := range declared {
			if name, isString := member.(string); isString && name != "null" {
				return name
			}
		}
	}
	return ""
}

func textValue(value any) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case json.Number:
		return typed.String()
	case map[string]any, []any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprintf("%v", typed)
		}
		return string(encoded)
	default:
		return fmt.Sprintf("%v", typed)
	}
}

// backendInput carries the tunables for a streaming run. It is read once, at
// construction, and only read thereafter.
type backendInput interface {
	getRecursiveRowsAhead() int
	getRecursiveBatchSize() int
	getBatchSize() int
	getEndpoint() string
	getFlushInterval() time.Duration
	getInsecureSkipTLSVerify() bool
	getUnstableEnabled() bool
	getIaCStateRoot() string
}

type standardBackendInput struct {
	recursiveRowsAhead    int
	recursiveBatchSize    int
	batchSize             int
	endpoint              string
	flushInterval         time.Duration
	insecureSkipTLSVerify bool
	unstableEnabled       bool
	iacStateRoot          string
}

// previewCfg is the parsed --preview argument. Cobra binds the raw string in
// internal/stackql/cmd, which calls Init exactly once; nothing else writes it.
//
//nolint:gochecknoglobals // set once from the CLI, read thereafter
var previewCfg = newBackendInput(previewCfgDTO{})

// CfgRawKey is the CLI argument that configures this provider's backend.
const CfgRawKey = "preview"

// previewCfgDTO is the wire shape of the --preview argument. Endpoint accepts
// either form omnisdk does: a base URL for every service, or an object of
// service to override. Both ride through as the string omnisdk parses.
type previewCfgDTO struct {
	RecursiveRowsAhead    int             `json:"recursiveRowsAhead"`
	BatchSize             int             `json:"batchSize"`
	FlushInterval         string          `json:"flushInterval"`
	Endpoint              json.RawMessage `json:"endpoint"`
	InsecureSkipTLSVerify bool            `json:"insecureSkipTLSVerify"`
	Unstable              bool            `json:"unstable"`
	// IaCStateRoot is the directory every stackql_preview.iac ledger lives
	// under. A query's 'state' predicate names a directory inside it, never
	// one outside, so where state is written stays the operator's choice.
	// Collections naming the same directory share its ledger, each under its
	// own collection key.
	IaCStateRoot string `json:"iacStateRoot"`
}

func (c previewCfgDTO) endpoint() string {
	if len(c.Endpoint) == 0 {
		return ""
	}
	var asURL string
	if err := json.Unmarshal(c.Endpoint, &asURL); err == nil {
		return asURL
	}
	return string(c.Endpoint)
}

// Init records the --preview argument. It is called once, from cmd, before any
// query runs.
func Init(raw string) {
	var cfg previewCfgDTO
	if strings.TrimSpace(raw) != "" {
		//nolint:errcheck // a malformed argument leaves the defaults in place
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	previewCfg = newBackendInput(cfg)
}

func newBackendInput(cfg previewCfgDTO) backendInput {
	rv := &standardBackendInput{
		recursiveRowsAhead:    cfg.RecursiveRowsAhead,
		recursiveBatchSize:    1,
		batchSize:             defaultBatchSize,
		endpoint:              cfg.endpoint(),
		flushInterval:         defaultFlushInterval,
		insecureSkipTLSVerify: cfg.InsecureSkipTLSVerify,
		unstableEnabled:       cfg.Unstable,
		iacStateRoot:          strings.TrimSpace(cfg.IaCStateRoot),
	}
	if cfg.BatchSize > 0 {
		rv.batchSize = cfg.BatchSize
		rv.recursiveBatchSize = cfg.BatchSize
	}
	if parsed, err := time.ParseDuration(cfg.FlushInterval); err == nil && parsed > 0 {
		rv.flushInterval = parsed
	}
	return rv
}

func (b *standardBackendInput) getRecursiveRowsAhead() int { return b.recursiveRowsAhead }

func (b *standardBackendInput) getRecursiveBatchSize() int { return b.recursiveBatchSize }

func (b *standardBackendInput) getBatchSize() int { return b.batchSize }

func (b *standardBackendInput) getEndpoint() string { return b.endpoint }

func (b *standardBackendInput) getFlushInterval() time.Duration { return b.flushInterval }

func (b *standardBackendInput) getInsecureSkipTLSVerify() bool { return b.insecureSkipTLSVerify }

func (b *standardBackendInput) getUnstableEnabled() bool { return b.unstableEnabled }

func (b *standardBackendInput) getIaCStateRoot() string { return b.iacStateRoot }

// sourceKey is the row key a column reads from: its own name, unless an alias
// renamed it.
func (c column) sourceKey() string {
	if c.sourceName != "" {
		return c.sourceName
	}
	return c.name
}
