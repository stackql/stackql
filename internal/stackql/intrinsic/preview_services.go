package intrinsic

// Two further services sit alongside "audit" under stackql_preview:
// "dynamic_graph" for a query wired across several exchanges, and "iac" for an
// idempotent converge run. Both are deliberately thin. A predicate carries the
// specification, omnisdk does the work, and the rows it yields stream through
// the same cursor a single-method select already uses.
//
// They are gated behind the same opt-in as the document-driven providers,
// because that is what they read: documents straight from disk, with none of
// the registry's curation behind them.

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/util"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"gopkg.in/yaml.v2"
)

const (
	dynamicGraphService = "dynamic_graph"
	iacService          = "iac"
)

const (
	graphRelation    = "query"
	convergeRelation = "run"
	destroyRelation  = "destroy"
	ledgerRelation   = "ledger"
	planRelation     = "plan"
	recoverRelation  = "recover"
)

const (
	dynamicGraphTitle = "queries wired across several document-declared exchanges"
	iacTitle          = "idempotent converge runs and destroys, and the blueprints that render a run"
)

const (
	specPredicate          = "spec"
	collectionPredicate    = "collection"
	blueprintPredicate     = "blueprint"
	resourcesPredicate     = "resources"
	resourcesFilePredicate = "resources_file"
	statePredicate         = "state"
	runIDPredicate         = "run_id"
)

// previewService canonicalises one of the extended stackql_preview services, or
// reports false. Orchestration requires opt-in; read-only discovery does not.
func previewService(providerName, serviceStr, currentProvider string) (string, bool) {
	resolved := strings.TrimSpace(resolveProvider(providerName, currentProvider))
	if !strings.EqualFold(resolved, ProviderName) {
		return "", false
	}
	// Read-only discovery is available to ordinary MCP clients without IaC opt-in.
	if strings.EqualFold(strings.TrimSpace(serviceStr), "metadata") {
		return "metadata", true
	}
	if !previewCfg.getUnstableEnabled() {
		return "", false
	}
	switch trimmed := strings.TrimSpace(serviceStr); {
	case strings.EqualFold(trimmed, dynamicGraphService):
		return dynamicGraphService, true
	case strings.EqualFold(trimmed, "metadata"):
		return "metadata", true
	case strings.EqualFold(trimmed, iacService):
		return iacService, true
	default:
		return "", false
	}
}

// appendPreviewServices adds the extended services to a SHOW SERVICES listing.
// Read-only metadata is always available; orchestration services retain their opt-in.
func appendPreviewServices(rows map[string]map[string]interface{}, extended bool) {
	services := []struct{ name, title string }{}
	if previewCfg.getUnstableEnabled() {
		services = append(services,
			struct{ name, title string }{dynamicGraphService, dynamicGraphTitle},
			struct{ name, title string }{iacService, iacTitle})
	}
	services = append(services, struct{ name, title string }{"metadata", "bounded method schema discovery"})
	for i, svc := range services {
		row := map[string]interface{}{
			"id":    fmt.Sprintf("%s:%s", svc.name, ProviderVersion),
			"name":  svc.name,
			"title": svc.title,
		}
		if extended {
			row["description"] = svc.title
			row["version"] = ProviderVersion
			row["preferred"] = nil
		}
		rows[fmt.Sprintf("%06d", i+2)] = row //nolint:mnd // audit already holds 000001
	}
}

// registryRoot is the provider-document root omnisdk resolves addresses
// against. It is the directory holding "<provider>/<version>/provider.yaml",
// which is where stackql's own document root keeps them.
func registryRoot(ctx queryContext) string {
	runtime := ctx.GetRuntimeContext()
	prefix := "src"
	var cfg omnisdk.RegistryConfig
	if err := yaml.Unmarshal([]byte(runtime.RegistryRaw), &cfg); err == nil && cfg.SrcPrefix != nil {
		prefix = *cfg.SrcPrefix
	}
	root := filepath.Join(localDocRoot(runtime), prefix)
	if host, ok := ctx.(interface{ DocumentRegistry(string) string }); ok {
		return host.DocumentRegistry(root)
	}
	return root
}

// popPredicate takes a predicate out of the parameter map. What remains after
// every control predicate is popped is the run's scope, which rides through to
// omnisdk untouched.
func popPredicate(params map[string]string, key string) string {
	value := params[key]
	delete(params, key)
	return value
}

// streamPlan opens a plan and hands its cursor to the caller. Without a
// declared schema, it takes the columns from the first row.
func streamPlan(
	ctx queryContext,
	plan omnisdk.Plan,
	relation string,
	exprs sqlparser.SelectExprs,
	declaredColumns ...column,
) internaldto.ExecutorOutput {
	var columns []column
	if len(declaredColumns) > 0 {
		var err error
		columns, err = projection(exprs, declaredColumns)
		if err != nil {
			return internaldto.NewErroneousExecutorOutput(err)
		}
	}
	rows, openErr := plan.Open(executionContext(ctx))
	if openErr != nil {
		return internaldto.NewErroneousExecutorOutput(openErr)
	}
	if relation == convergeRelation {
		rows = &iacRows{Rows: rows}
	}
	input := previewCfg
	stream := &rowStream{
		rows:          rows,
		batchSize:     input.getBatchSize(),
		flushInterval: input.getFlushInterval(),
		table:         sqldata.NewSQLTable(0, relation),
		typCfg:        ctx.GetTypingConfig(),
		projection:    exprs,
		columns:       columns,
	}
	primed, readErr := newPrimedStream(stream)
	if readErr != nil {
		return internaldto.NewErroneousExecutorOutput(readErr)
	}
	return internaldto.NewExecutorOutput(primed, nil, nil, nil, nil)
}

// previewArgs assembles the SDK arguments both services need: the scope left
// over after the control predicates, the credential for the cloud in play, the
// backend tuning, and the backend's SQL dialect.
func previewArgs(ctx queryContext, cloud string, params map[string]string) (omnisdk.Args, error) {
	verifier, err := documentVerifier(ctx.GetRuntimeContext())
	if err != nil {
		return omnisdk.Args{}, err
	}
	dialect, err := backendDialect(ctx)
	if err != nil {
		return omnisdk.Args{}, err
	}
	input := previewCfg
	upstream, err := dto.GetUpstreamErrorCfg(ctx.GetRuntimeContext().UpstreamErrorCfgRaw)
	if err != nil {
		return omnisdk.Args{}, err
	}
	policy := newReadErrorPolicy(ctx, upstream.HTTP)
	args, err := providerSessionArgs(ctx)
	if err != nil {
		return omnisdk.Args{}, err
	}
	args.DocumentVerifier = verifier
	args.Params = params
	args.AuthByProvider, err = providerAuthByProvider(ctx, cloud)
	if err != nil {
		return omnisdk.Args{}, err
	}
	args.Endpoint = input.getEndpoint()
	args.InsecureSkipTLSVerify = input.getInsecureSkipTLSVerify() || ctx.GetRuntimeContext().AllowInsecure
	args.Dialect = dialect.catalogue()
	args.ResponseSelectionErrors = policy
	args.HTTPObserver = newHTTPDiagnostics(policy.writer, ctx.GetRuntimeContext().HTTPLogEnabled)
	args.LegacyPagination = true
	args.LegacyXMLValues = true
	args.LegacyResponseTransforms = true
	args.HTTPReadErrors = policy
	args.StrictResponseSelection = true
	args.Tuning = omnisdk.Tuning{
		RequestTimeout:   apiRequestTimeout(ctx),
		PageLimit:        ctx.GetRuntimeContext().HTTPPageLimit,
		MaxResponseBytes: int64(ctx.GetRuntimeContext().HTTPMaxResponseBytes),
	}
	if err = configureCaller(ctx, &args); err != nil {
		return omnisdk.Args{}, err
	}
	return args, nil
}

// previewSelectFunc routes a SELECT over an extended preview relation.
func previewSelectFunc(
	ctx queryContext,
	node *sqlparser.Select,
	service, resource string,
) (func() internaldto.ExecutorOutput, bool) {
	if service == "metadata" {
		return methodSchemaSelect(ctx, node, resource)
	}
	if service == dynamicGraphService {
		return dynamicSelectFunc(ctx, node, resource)
	}
	return iacSelectFunc(ctx, node, resource)
}

// previewPredicates reads a select's WHERE clause as the flat equality map both
// services take, refusing anything the streaming path cannot honour.
func previewPredicates(
	node *sqlparser.Select,
	relation string,
) (map[string]string, func() internaldto.ExecutorOutput) {
	if unsupported := unsupportedClauses(node); len(unsupported) > 0 {
		return nil, refuse(fmt.Errorf(
			"relation '%s' streams its rows, so %s cannot be applied; remove %s from the query",
			relation, strings.Join(unsupported, ", "), pluralClause(len(unsupported))))
	}
	params, bad := equalityPredicates(node.Where)
	if len(bad) > 0 {
		return nil, refuse(fmt.Errorf(
			"relation '%s' streams its rows, so only equality predicates are applied; "+
				"%s cannot be honoured",
			relation, strings.Join(bad, ", ")))
	}
	return params, nil
}

// relationAddress names an extended preview relation the way a caller wrote it.
func relationAddress(service, resource string) string {
	return fmt.Sprintf("%s.%s.%s", ProviderName, service, resource)
}

// showPreviewFunc answers SHOW for the extended preview services.
func showPreviewFunc(
	ctx queryContext,
	node *sqlparser.Show,
	currentProvider string,
	extended bool,
) (func() internaldto.ExecutorOutput, bool) {
	switch strings.ToUpper(strings.TrimSpace(node.Type)) {
	case "RESOURCES":
		service, isPreview := previewService(
			node.OnTable.Qualifier.GetRawVal(), node.OnTable.Name.GetRawVal(), currentProvider)
		if !isPreview {
			return nil, false
		}
		return func() internaldto.ExecutorOutput {
			return showPreviewResources(ctx, service, extended)
		}, true
	case "METHODS":
		service, isPreview := previewService(
			node.OnTable.QualifierSecond.GetRawVal(),
			node.OnTable.Qualifier.GetRawVal(), currentProvider)
		if !isPreview {
			return nil, false
		}
		resource := strings.ToLower(node.OnTable.Name.GetRawVal())
		return func() internaldto.ExecutorOutput { return showPreviewMethods(ctx, service, resource, extended) }, true
	}
	return nil, false
}

func showPreviewResources(
	ctx queryContext, service string, extended bool) internaldto.ExecutorOutput {
	tables := previewTables(service)
	rows := make(map[string]map[string]interface{}, len(tables))
	for i, tbl := range tables {
		row := map[string]interface{}{
			"id":   relationAddress(service, tbl.name),
			"name": tbl.name,
		}
		if extended {
			row["description"] = tbl.description
		}
		rows[fmt.Sprintf("%06d", i)] = row
	}
	return prepare(ctx, util.GetResourcesHeader(extended), rows, util.DefaultRowSort)
}

func showPreviewMethods(ctx queryContext, service, resource string, extended bool) internaldto.ExecutorOutput {
	columnOrder := []string{"MethodName", "RequiredParams", "SQLVerb"}
	if extended {
		columnOrder = append(columnOrder, "description")
	}
	methods := []relationMethod{{
		name: selectMethodName, sqlVerb: "SELECT", description: "select-only intrinsic method",
	}}
	if service == iacService {
		switch resource {
		case convergeRelation:
			methods = []relationMethod{
				{
					name: convergeRelation, sqlVerb: "INSERT",
					requiredParams: []string{"collection", "one of blueprint/resources/resources_file"},
					description:    "converge a collection",
				},
				{
					name: destroyRelation, sqlVerb: "DELETE", requiredParams: []string{"collection"},
					description: "destroy resources in a collection",
				},
			}
		case recoverRelation:
			methods = []relationMethod{{
				name: recoverRelation, sqlVerb: "UPDATE",
				requiredParams: []string{"collection", "resource_key", "version", "outcome"},
				description:    "record a verified pending outcome",
			}}
		case planRelation:
			methods = []relationMethod{
				{
					name: "preview", sqlVerb: "SELECT", requiredParams: []string{"collection", "resources"},
					description: "preview desired-state changes",
				},
				{
					name: "apply", sqlVerb: "INSERT", requiredParams: []string{"collection", "change_set"},
					description: "apply a reviewed change set",
				},
			}
		case ledgerRelation:
			methods[0].requiredParams = []string{"collection"}
		default:
			methods = nil
		}
	}
	rows := make(map[string]map[string]interface{}, len(methods))
	for i, method := range methods {
		row := map[string]interface{}{
			"MethodName": method.name, "RequiredParams": strings.Join(method.requiredParams, ", "), "SQLVerb": method.sqlVerb,
		}
		if extended {
			row["description"] = method.description
		}
		rows[fmt.Sprintf("%06d", i)] = row
	}
	return prepare(ctx, columnOrder, rows, util.DefaultRowSort)
}

func previewTables(service string) []table {
	if service == "metadata" {
		return []table{{
			service: "metadata", name: "method_fields", isData: true,
			description: "bounded request and response schema discovery",
		}}
	}
	if service == dynamicGraphService {
		return []table{{
			service:     dynamicGraphService,
			name:        graphRelation,
			isData:      true,
			description: "a graph query; the '" + specPredicate + "' predicate carries its wiring",
		}}
	}
	out := []table{{
		service:     iacService,
		name:        convergeRelation,
		isData:      true,
		description: "INSERT converges a named collection and DELETE destroys its resources",
	}}
	out = append(out, table{
		service: iacService, name: recoverRelation, isData: true,
		description: "UPDATE records an operator-verified pending outcome",
	})
	out = append(out, table{
		service: iacService, name: ledgerRelation, isData: true,
		description: "read-only resource identities and phases from the collection ledger",
	})
	out = append(out, table{service: iacService, name: planRelation, isData: true,
		description: "SELECT previews changes and INSERT executes a reviewed change set"})
	return append(out, blueprintTables()...)
}

// describePreviewTableFunc answers DESCRIBE for the extended preview services.
// Blueprints describe their declared inputs. Lifecycle results use the run report.
func describePreviewTableFunc(
	ctx queryContext,
	node *sqlparser.DescribeTable,
	currentProvider string,
) (func() internaldto.ExecutorOutput, bool) {
	service, isPreview := previewService(
		node.Table.QualifierSecond.GetRawVal(),
		node.Table.Qualifier.GetRawVal(), currentProvider)
	if !isPreview {
		return nil, false
	}
	resource := node.Table.Name.GetRawVal()
	extended := isExtended(node.Extended)
	if service == iacService && strings.EqualFold(resource, planRelation) {
		return func() internaldto.ExecutorOutput {
			return describeTable(ctx, table{columns: iacPlanColumns()}, extended)
		}, true
	}
	if service == iacService && !strings.EqualFold(resource, convergeRelation) &&
		!strings.EqualFold(resource, ledgerRelation) &&
		!strings.EqualFold(resource, recoverRelation) {
		blueprint, ok := blueprintFor(resource)
		if !ok {
			return refuse(fmt.Errorf(
				"'%s.%s' has no blueprint '%s'; run SHOW RESOURCES IN %s.%s to list them",
				ProviderName, iacService, resource, ProviderName, iacService)), true
		}
		return func() internaldto.ExecutorOutput {
			return describeTable(ctx, table{columns: blueprintColumns(blueprint)}, extended)
		}, true
	}
	return refuse(fmt.Errorf(
		"relation '%s' takes a specification rather than columns; "+
			"run SHOW RESOURCES IN %s.%s for what it accepts",
		relationAddress(service, resource), ProviderName, service)), true
}

// The host owns diagnostic wording and its output stream.
type readErrorPolicy struct {
	dto.HTTPUpstreamErrorCfg
	writer io.Writer
	strict bool
	mu     sync.Mutex
}

func newReadErrorPolicy(ctx queryContext, config dto.HTTPUpstreamErrorCfg) *readErrorPolicy {
	var writer io.Writer = io.Discard
	if output, ok := ctx.(interface{ GetOutErrFile() io.Writer }); ok {
		writer = output.GetOutErrFile()
	}
	return &readErrorPolicy{
		HTTPUpstreamErrorCfg: config, writer: writer, strict: ctx.GetRuntimeContext().StrictUpstreamErrors,
	}
}

// StackQL presents absent provider resources as empty tables. This host policy
// applies only to resource reads; SDK mutation and auth exchanges remain strict.
func (p *readErrorPolicy) IsIgnored(status int) bool {
	if p.strict {
		return status == http.StatusNotFound || p.HTTPUpstreamErrorCfg.IsIgnored(status)
	}
	return status >= http.StatusBadRequest && status <= 599 || p.HTTPUpstreamErrorCfg.IsIgnored(status)
}
func (p *readErrorPolicy) IgnoredStatus(status int, body string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	diagnostic := fmt.Sprintf("http response status code: %d, response body: %s", status, body)
	if body == "" {
		diagnostic = fmt.Sprintf("http response status code: %d, response body is nil", status)
	}
	if !p.HTTPUpstreamErrorCfg.IsIgnored(status) {
		// Absence ends only this read, retaining the host's established diagnostic.
		fmt.Fprintln(p.writer, diagnostic) //nolint:errcheck // Diagnostics do not change the read result.
		return
	}
	//nolint:errcheck // Diagnostics do not change the read result.
	fmt.Fprintf(p.writer, "%s\nignoring upstream response: %d %s\n",
		diagnostic, status, strings.ToUpper(http.StatusText(status)))
}

func (p *readErrorPolicy) IgnoreMissingKey(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	//nolint:errcheck // Diagnostics do not change the read result.
	fmt.Fprintf(p.writer, "error processing response: unknown key %s\n", key)
	return true
}
