package handler //nolint:testpackage // Private handler helpers and session internals are tested here.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql-labs/omnisdk/public/principal"
	lrucache "github.com/stackql/stackql-parser/go/cache"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/bundle"
	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/datasource/sql_datasource"
	"github.com/stackql/stackql/internal/stackql/intrinsic"
	"github.com/stackql/stackql/internal/stackql/registry"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sql_system"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
	"github.com/stackql/stackql/internal/stackql/tablenamespace"
	"github.com/stackql/stackql/internal/stackql/typing"
)

type stubRegistry struct {
	registry.RegistryAPI
	providers map[string]registry.ProviderDescription
}

func (r *stubRegistry) ListLocallyAvailableProviders() map[string]registry.ProviderDescription {
	return r.providers
}

type stubSQLDataSource struct {
	sql_datasource.SQLDataSource
}

type stubAccessManager struct {
	accessmanagement.Manager
	issuer string
	mode   string
}

func (m *stubAccessManager) Issuer() string { return m.issuer }
func (m *stubAccessManager) Mode() string   { return m.mode }

type stubAuthSession struct {
	authorization.Session
	p principal.Principal
}

func (s *stubAuthSession) Principal() principal.Principal              { return s.p }
func (s *stubAuthSession) Context(ctx context.Context) context.Context { return ctx }

func newRealBundle(t *testing.T, dir string) bundle.Bundle {
	t.Helper()
	sqlRaw := `{"dsn":"file:` + filepath.ToSlash(filepath.Join(dir, "handler.db")) + `"}`
	sqlCfg, err := dto.GetSQLBackendCfg(sqlRaw)
	if err != nil {
		t.Fatalf("GetSQLBackendCfg() error: %v", err)
	}
	engine, err := sqlengine.NewSQLEngine(sqlengine.Config{DBEngine: sqlCfg.DBEngine, DSN: sqlCfg.GetDSN()})
	if err != nil {
		t.Fatalf("NewSQLEngine() error: %v", err)
	}
	db, err := engine.GetDB()
	if err != nil {
		t.Fatalf("GetDB() error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	typCfg, err := typing.NewTypingConfig(sqlCfg.GetSQLDialect())
	if err != nil {
		t.Fatalf("NewTypingConfig() error: %v", err)
	}
	sqlSys, err := sql_system.NewSQLSystem(engine, "%", sqlCfg, map[string]*dto.AuthCtx{}, typCfg, "")
	if err != nil {
		t.Fatalf("NewSQLSystem() error: %v", err)
	}
	ns, err := tablenamespace.NewStandardTableNamespaceCollection(nil, engine)
	if err != nil {
		t.Fatalf("NewStandardTableNamespaceCollection() error: %v", err)
	}
	sessCtx, err := dto.NewSessionContext("")
	if err != nil {
		t.Fatalf("NewSessionContext() error: %v", err)
	}
	return bundle.NewBundle(
		nil, ns, engine, sqlSys, nil, nil, nil,
		map[string]*dto.AuthCtx{},
		map[string]sql_datasource.SQLDataSource{"local_ds": &stubSQLDataSource{}},
		typCfg, sessCtx,
	)
}

func newRealHandlerCtx(t *testing.T, localReader bool) (*standardHandlerContext, *bytes.Buffer) {
	t.Helper()
	const cacheCap = 8
	dir := t.TempDir()
	b := newRealBundle(t, dir)
	var errBuf bytes.Buffer
	b = b.WithStdOut(io.Discard).WithStdErr(&errBuf)
	rt := dto.RuntimeCtx{
		ApplicationFilesRootPath: dir,
		RegistryRaw:              `{"url":"file:` + filepath.ToSlash(dir) + `","verifyConfig":{"nopVerify":true}}`,
		ProviderStr:              "aws",
		ExportAlias:              "exp",
		ErrorPresentation:        "stderr",
		LocalReader:              localReader,
	}
	hc, err := NewHandlerCtx("SELECT 1", rt, lrucache.NewLRUCache(cacheCap), b, "v1.2.3")
	if err != nil {
		t.Fatalf("NewHandlerCtx() error: %v", err)
	}
	return hc.(*standardHandlerContext), &errBuf
}

func TestNewHandlerCtx_QueryAndConfigAccessors(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	hc.SetDefaultHTTPClient(&http.Client{})
	hc.SetStrictUpstreamErrors(true)
	if !hc.IsStrictUpstreamErrors() {
		t.Fatal("expected strict upstream errors true")
	}
	if hc.GetStacqklSemver() != "v1.2.3" {
		t.Fatalf("semver = %q", hc.GetStacqklSemver())
	}
	hc.SetExportNamespace("custom")
	if hc.GetExportNamespace() != "custom" {
		t.Fatalf("export namespace = %q", hc.GetExportNamespace())
	}
	hc.SetCurrentProvider("google")
	if hc.GetCurrentProvider() != "google" {
		t.Fatalf("current provider = %q", hc.GetCurrentProvider())
	}
	hc.SetRawQuery("SELECT 2")
	hc.SetQuery("SELECT 2")
	now := time.Now()
	hc.SetQueryStartTime(now)
	if hc.GetRawQuery() != "SELECT 2" || hc.GetQuery() != "SELECT 2" || !hc.GetQueryStartTime().Equal(now) {
		t.Fatal("query metadata mismatch")
	}
}

func TestNewHandlerCtx_RuntimeAndInfraAccessors(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	hc.SetTxnCounterMgr(nil)
	hc.SetOutErrFile(io.Discard)
	hc.SetCaller(nil)
	hc.SetClientFactory(hc.ClientFactory())

	if hc.GetTypingConfig() == nil || hc.GetRuntimeContext().ProviderStr != "aws" || hc.GetProviders() == nil {
		t.Fatal("core accessors returned nil/unexpected")
	}
	if hc.GetRegistry() == nil || hc.GetErrorPresentation() != "stderr" || hc.GetOutfile() == nil || hc.GetOutErrFile() == nil {
		t.Fatal("io/registry accessors returned unexpected values")
	}
	if hc.GetLRUCache() == nil || hc.GetSQLEngine() == nil || hc.GetSQLSystem() == nil || hc.GetDrmConfig() == nil {
		t.Fatal("engine/system/drm accessors returned nil")
	}
	if hc.GetGarbageCollector() != nil || hc.GetTxnCounterMgr() != nil || hc.GetTxnStore() != nil {
		t.Fatal("expected nil gc/txnCounter/txnStore")
	}
	if hc.GetFormatter() == nil || hc.GetASTFormatter() == nil || hc.GetNamespaceCollection() == nil {
		t.Fatal("formatter/namespace accessors returned nil")
	}
	if hc.GetPGInternalRouter() != nil || hc.GetDBMSInternalRouter() != nil {
		t.Fatal("expected nil routers")
	}
}

func TestNewHandlerCtx_LocalReaderAndDefaultStreams(t *testing.T) {
	const cacheCap = 4
	dir := t.TempDir()
	b := newRealBundle(t, dir)
	rt := dto.RuntimeCtx{
		ApplicationFilesRootPath: dir,
		RegistryRaw:              `{"url":"file:` + filepath.ToSlash(dir) + `","verifyConfig":{"nopVerify":true}}`,
	}
	hc, err := NewHandlerCtx("", rt, lrucache.NewLRUCache(cacheCap), b, "v0.0.1")
	if err != nil {
		t.Fatalf("NewHandlerCtx(default streams) error: %v", err)
	}
	if hc.GetOutfile() == nil || hc.GetOutErrFile() == nil {
		t.Fatal("expected default stdout/stderr writers")
	}
	rt.LocalReader = true
	if _, err := NewHandlerCtx("", rt, lrucache.NewLRUCache(cacheCap), b, "v0.0.1"); err == nil {
		t.Fatal("NewHandlerCtx(localReader, empty policy) = nil, want error")
	}
}

func TestHandlerCtx_SessionLevelsAndProviders(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	if err := hc.UpdateIsolationLevel(constants.ReadCommittedStr); err != nil {
		t.Fatalf("UpdateIsolationLevel() error: %v", err)
	}
	_ = hc.GetIsolationLevel()
	if err := hc.UpdateRollbackType(constants.ReadCommittedStr); err != nil {
		t.Fatalf("UpdateRollbackType() error: %v", err)
	}
	_ = hc.GetRollbackType()

	if err := hc.DeleteProvider(""); err == nil {
		t.Fatal("DeleteProvider(empty) = nil, want error")
	}
	if err := hc.DeleteProvider("googleapis.com"); err == nil {
		t.Fatal("DeleteProvider(missing googleapis.com) = nil, want error")
	}
	hc.providers["google"] = nil
	if err := hc.DeleteProvider("googleapis.com"); err != nil {
		t.Fatalf("DeleteProvider(googleapis.com) error: %v", err)
	}

	if _, err := hc.GetProvider(intrinsic.ProviderName); err == nil {
		t.Fatal("GetProvider(intrinsic, empty registry) = nil, want error")
	}
	hc.providers["cached_p"] = nil
	if prov, err := hc.GetProvider("cached_p"); err != nil || prov != nil {
		t.Fatalf("GetProvider(cached_p) = (%v, %v), want (nil, nil)", prov, err)
	}
	if _, err := hc.GetProvider("nonexistent_prov"); err == nil {
		t.Fatal("GetProvider(nonexistent) = nil, want error")
	}
	if _, ok := hc.GetSQLDataSource("local_ds"); !ok {
		t.Fatal("expected local_ds SQLDataSource")
	}
}

func TestHandlerCtx_SupportedProvidersAndMaps(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	hc.registry = &stubRegistry{
		providers: map[string]registry.ProviderDescription{
			"googleapis.com": {Versions: []string{"v0.1.0", "v0.2.0"}},
			"broken":         {Versions: nil},
		},
	}
	plain, err := hc.GetSupportedProviders(false)
	if err != nil {
		t.Fatalf("GetSupportedProviders(false) error: %v", err)
	}
	if plain["google"]["version"] == "" || plain["local_ds"]["name"] != "local_ds" {
		t.Fatalf("unexpected plain provider map: %v", plain)
	}
	hc.authContexts["google"] = &dto.AuthCtx{AuthConfig: omnisdk.AuthConfig{Type: "api_key"}}
	ext, err := hc.GetSupportedProviders(true)
	if err != nil {
		t.Fatalf("GetSupportedProviders(true) error: %v", err)
	}
	if ext["google"]["selected_auth"] != "api_key" {
		t.Fatalf("selected_auth = %v, want api_key", ext["google"]["selected_auth"])
	}
	if !strings.Contains(ext["broken"]["version"].(string), "could not infer latest version") {
		t.Fatalf("expected error version string, got %v", ext["broken"]["version"])
	}
	if m := getProviderMapExtended("x", registry.ProviderDescription{Versions: []string{"v1.0.0"}}, "bearer"); m["selected_auth"] != "bearer" {
		t.Fatalf("getProviderMapExtended mismatch: %v", m)
	}
}

func TestHandlerCtx_LogHTTPResponseMap(t *testing.T) {
	hc, errBuf := newRealHandlerCtx(t, false)
	hc.LogHTTPResponseMap(nil)
	if !strings.Contains(errBuf.String(), "not present") {
		t.Fatalf("expected nil log message, got %q", errBuf.String())
	}
	errBuf.Reset()
	hc.runtimeContext.HTTPLogEnabled = true
	hc.LogHTTPResponseMap(map[string]interface{}{"k": "v"})
	if !strings.Contains(errBuf.String(), `"k": "v"`) {
		t.Fatalf("expected json log, got %q", errBuf.String())
	}
	errBuf.Reset()
	hc.LogHTTPResponseMap(map[string]interface{}{"ch": make(chan int)})
	if !strings.Contains(errBuf.String(), "colud not be marshalled") {
		t.Fatalf("expected marshal error log, got %q", errBuf.String())
	}
	errBuf.Reset()
	hc.LogHTTPResponseMap("plain")
	if !strings.Contains(errBuf.String(), "plain") {
		t.Fatalf("expected default log, got %q", errBuf.String())
	}
}

func TestHandlerCtx_AuthHelpersAndTransform(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	hc.updateAuthContextIfNotExists("aws", &dto.AuthCtx{AuthConfig: omnisdk.AuthConfig{Type: "bearer"}}, true)
	hc.updateAuthContextIfNotExists("aws", &dto.AuthCtx{AuthConfig: omnisdk.AuthConfig{Type: "api_key"}}, false)
	if !hc.DocumentSelectsAuth("aws") {
		t.Fatal("expected DocumentSelectsAuth(aws) true")
	}
	if got, err := hc.GetAuthContext("aws"); err != nil || got.Type != "bearer" {
		t.Fatalf("GetAuthContext(aws) = (%v, %v)", got, err)
	}
	hc.ReplaceAuthContext("", &dto.AuthCtx{AuthConfig: omnisdk.AuthConfig{Type: "basic"}})
	if hc.DocumentSelectsAuth("aws") {
		t.Fatal("expected ReplaceAuthContext to clear docAuthProviders")
	}
	hc.updateAuthContextIfNotExists("doc_p", &dto.AuthCtx{AuthConfig: omnisdk.AuthConfig{Type: "null_auth"}}, true)
	hc.InvalidateAuthContexts("other")
	if !hc.DocumentSelectsAuth("doc_p") {
		t.Fatal("expected doc_p retained when invalidating other")
	}
	hc.InvalidateAuthContexts("")
	if hc.DocumentSelectsAuth("doc_p") {
		t.Fatal("expected doc_p removed when invalidating all")
	}
	if transformOpenapiStackqlAuthToLocal(nil) != nil {
		t.Fatal("expected nil auth transform")
	}
	src := &omnisdk.ProviderAuth{
		AuthConfig: omnisdk.AuthConfig{Type: "oauth2", TokenURL: "https://override.test"},
		Successor:  &omnisdk.ProviderAuth{AuthConfig: omnisdk.AuthConfig{Type: "api_key"}},
	}
	got := transformOpenapiStackqlAuthToLocal(src)
	if got.TokenURL != "" || got.Successor == nil || got.Successor.Type != "api_key" {
		t.Fatalf("unexpected transform result: %+v", got)
	}
}

func TestProviderSession_TuningParamsAndCloneAuth(t *testing.T) {
	hc := sessionTestHandler()
	if _, err := providerConfigName([]string{"a", "b"}); err == nil {
		t.Fatal("expected arity error")
	}
	if _, err := providerConfigName([]string{"bad/name"}); err == nil {
		t.Fatal("expected invalid identifier error")
	}
	if err := hc.SetConfigAtPath("tuning_by_provider.google", map[string]interface{}{"max_concurrent": 2}, ""); err != nil {
		t.Fatalf("setProviderTuning error: %v", err)
	}
	if err := hc.SetConfigAtPath("tuning_by_provider.google", nil, ""); err != nil {
		t.Fatalf("clear providerTuning error: %v", err)
	}
	if err := hc.SetConfigAtPath("params_by_provider.google", map[string]string{"project": "p1"}, ""); err != nil {
		t.Fatalf("setProviderParams error: %v", err)
	}
	if params := hc.ProviderBindingParams("google.compute.instances"); params["project"] != "p1" {
		t.Fatalf("ProviderBindingParams = %v, want project=p1", params)
	}
	if err := hc.SetConfigAtPath("params_by_provider.google", nil, ""); err != nil {
		t.Fatalf("clear providerParams error: %v", err)
	}
	if cloneSessionAuth(nil) != nil {
		t.Fatal("expected nil cloneSessionAuth")
	}
	cloned := cloneSessionAuth(&omnisdk.Auth{
		Scopes:    []string{"s1"},
		TLS:       &omnisdk.TLS{InsecureSkipVerify: true},
		Successor: &omnisdk.Auth{Scopes: []string{"s2"}},
	})
	if cloned.Scopes[0] != "s1" || !cloned.TLS.InsecureSkipVerify || cloned.Successor.Scopes[0] != "s2" {
		t.Fatalf("cloneSessionAuth mismatch: %+v", cloned)
	}
}

func TestProviderTransaction_Lifecycle(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	factory := omnisdk.NewClientContextFactory(omnisdk.ClientOptions{TrustedLocal: true})
	hc.SetClientFactory(factory)
	call, err := factory.NewCall(context.Background(), omnisdk.CallBinding{Issuer: "test", Subject: "test", Method: "test", Tenant: "test"})
	if err != nil {
		t.Fatal(err)
	}
	hc.SetExecutionContext(call)
	if err := hc.configureProviderTransaction([]string{"transaction"}, map[string]any{}, "global"); err == nil {
		t.Fatal("expected session scope error")
	}
	if err := hc.configureProviderTransaction([]string{"transaction", "extra"}, nil, "session"); err == nil {
		t.Fatal("expected single-object error")
	}
	if err := hc.configureProviderTransaction([]string{"transaction"}, map[string]any{}, "session"); err == nil {
		t.Fatal("expected missing collection error")
	}
	cfg := map[string]any{"collection": "sql"}
	if err := hc.configureProviderTransaction([]string{"transaction"}, cfg, "session"); err != nil {
		t.Fatalf("configureProviderTransaction() error: %v", err)
	}
	if _, _, ok := hc.ProviderTransaction(); ok {
		t.Fatal("expected no active transaction")
	}
	if err := hc.configureProviderTransaction([]string{"transaction"}, nil, "session"); err != nil {
		t.Fatalf("clear transaction config error: %v", err)
	}
	if err := hc.BeginProviderTransaction(context.Background()); err != nil {
		t.Fatalf("BeginProviderTransaction() error: %v", err)
	}
	if err := hc.BeginProviderTransaction(context.Background()); err == nil {
		t.Fatal("expected nested transaction error")
	}
	if _, _, ok := hc.ProviderTransaction(); !ok {
		t.Fatal("expected active transaction")
	}
	if err := hc.configureProviderTransaction([]string{"transaction"}, nil, "session"); err == nil {
		t.Fatal("expected frozen config error while active")
	}
	hc.ClearProviderTransaction()
	if _, _, ok := hc.ProviderTransaction(); ok {
		t.Fatal("expected cleared transaction")
	}
}

func TestResolveVariableIdentifiers_AndHelpers(t *testing.T) {
	if _, err := identifierParts("a.b.c.d.e"); err == nil {
		t.Fatal("expected >4 components error")
	}
	if _, err := identifierParts("a..b"); err == nil {
		t.Fatal("expected empty component error")
	}
	tbl, err := tableIdentifier("p.s.r")
	if err != nil || tbl.QualifierSecond.GetRawVal() != "p" || tbl.Name.GetRawVal() != "r" {
		t.Fatalf("tableIdentifier = (%+v, %v)", tbl, err)
	}

	vars := map[string]any{"tbl": "my_tbl", "col": "my_col", "alias": "my_alias"}
	stmt, err := sqlparser.Parse("SELECT IDENTIFIER('a.b'), $tbl.id FROM $tbl AS $alias")
	if err != nil {
		t.Fatal(err)
	}
	if err := resolveVariableIdentifiers(stmt, vars); err != nil {
		t.Fatalf("resolveVariableIdentifiers() error: %v", err)
	}
	updStmt, err := sqlparser.Parse("UPDATE my_tbl SET $col = 'v'")
	if err != nil {
		t.Fatal(err)
	}
	if err := resolveVariableIdentifiers(updStmt, vars); err != nil {
		t.Fatalf("resolveVariableIdentifiers(UPDATE) error: %v", err)
	}
	badStmt, err := sqlparser.Parse("SELECT IDENTIFIER(123) FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if err := resolveVariableIdentifiers(badStmt, vars); err == nil {
		t.Fatal("expected IDENTIFIER error for non-string arg")
	}
	missingStmt, err := sqlparser.Parse("SELECT * FROM $missing")
	if err != nil {
		t.Fatal(err)
	}
	if err := resolveVariableIdentifiers(missingStmt, vars); err == nil {
		t.Fatal("expected undefined variable error")
	}
}

func TestVariables_RecursiveMaterializeAndErrors(t *testing.T) {
	hc := sessionTestHandler()
	if hc.RecursiveMaterialize() {
		t.Fatal("expected RecursiveMaterialize default false")
	}
	if err := hc.setSessionVariable("variables", json.RawMessage(`true`)); err == nil {
		t.Fatal("expected explicit name error")
	}
	if err := hc.setSessionVariable("variables.flag", "not-raw"); err == nil {
		t.Fatal("expected scalar raw message error")
	}
	if err := hc.setSessionVariable("variables.recursive_materialize", json.RawMessage(`"yes"`)); err == nil {
		t.Fatal("expected boolean type error")
	}
	if err := hc.setSessionVariable("variables.recursive_materialize", json.RawMessage(`true`)); err != nil {
		t.Fatalf("setSessionVariable(recursive_materialize) error: %v", err)
	}
	if !hc.RecursiveMaterialize() {
		t.Fatal("expected RecursiveMaterialize true")
	}
	if err := hc.setSessionVariable("variables.recursive_materialize", nil); err != nil {
		t.Fatalf("clear variable error: %v", err)
	}
	if hc.RecursiveMaterialize() {
		t.Fatal("expected RecursiveMaterialize false after clear")
	}
}

func TestBeginCall_Variants(t *testing.T) {
	hc := sessionTestHandler()
	hc.clientFactory = nil
	if _, err := BeginCall(hc, context.Background()); err == nil {
		t.Fatal("expected missing factory error")
	}
	hc.clientFactory = omnisdk.NewClientContextFactory(omnisdk.ClientOptions{TrustedLocal: true})
	if _, err := BeginCall(hc, context.Background()); err != nil {
		t.Fatalf("BeginCall(local) error: %v", err)
	}
	remoteCtx := accessmanagement.WithEvidence(context.Background(), authentication.Evidence{})
	if _, err := BeginCall(hc, remoteCtx); err != nil {
		t.Fatalf("BeginCall(remote anon) error: %v", err)
	}
	oauthCtx := accessmanagement.WithOAuthSubject(remoteCtx, "oauth-user", time.Now().Add(time.Hour))
	if _, err := BeginCall(hc, oauthCtx); err != nil {
		t.Fatalf("BeginCall(remote oauth) error: %v", err)
	}
	hc.accessManager = &stubAccessManager{issuer: "iss", mode: "jwt"}
	hc.caller = nil
	if _, err := BeginCall(hc, context.Background()); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("BeginCall(manager, nil caller) = %v, want ErrDenied", err)
	}
	alice, err := principal.NewPrincipal("alice", nil, nil)
	if err != nil {
		t.Fatalf("NewPrincipal() error: %v", err)
	}
	hc.caller = &stubAuthSession{p: alice}
	if _, err := BeginCall(hc, context.Background()); err != nil {
		t.Fatalf("BeginCall(manager, caller) error: %v", err)
	}
}

func TestHandler_AdditionalEdgePaths(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	if _, err := GetRegistry(hc.runtimeContext); err != nil {
		t.Fatalf("GetRegistry() error: %v", err)
	}
	if _, err := hc.GetAuthContext(""); err == nil {
		t.Fatal("GetAuthContext(default missing) = nil, want error")
	}
	if got := hc.selectedAuth("missing_prov"); got != "" {
		t.Fatalf("selectedAuth(missing_prov) = %q, want empty", got)
	}
	if err := hc.SetConfigAtPath("secret_store", nil, ""); err != nil {
		t.Fatalf("clear secret_store error: %v", err)
	}
	if err := hc.SetConfigAtPath("isolation_level", "ReadCommitted", ""); err == nil {
		t.Fatal("expected invalid isolation_level error")
	}
	if err := hc.SetConfigAtPath("unknown_top.sub", "x", ""); err == nil {
		t.Fatal("expected unsupported system error")
	}
	if _, err := composeSystemSearchPath(""); err == nil {
		t.Fatal("expected composeSystemSearchPath error for empty path")
	}
	if sp, err := composeSystemSearchPath("only_one"); err != nil || sp.GetSystem() != "only_one" || sp.GetRemainder() != "" {
		t.Fatalf("composeSystemSearchPath(only_one) = (%+v, %v)", sp, err)
	}
	if sp, err := composeSystemSearchPath("sys.rest.item"); err != nil || sp.GetSystem() != "sys" || sp.GetRemainder() != "rest.item" {
		t.Fatalf("composeSystemSearchPath(sys.rest.item) = (%+v, %v)", sp, err)
	}
}

func TestAuthConfig_AndVariablesExtra(t *testing.T) {
	hc, _ := newRealHandlerCtx(t, false)
	if err := hc.setAuthContextAtPath("", map[string]any{}, ""); err == nil {
		t.Fatal("expected auth requires provider error")
	}
	if err := hc.SetConfigAtPath("auth.aws", "not-an-object", ""); err == nil {
		t.Fatal("expected auth object error")
	}
	if err := hc.setAuthContextAtPath("aws.type", "bearer", "local"); err != nil {
		t.Fatalf("setAuthContextAtPath(aws.type, local) error: %v", err)
	}
	if err := hc.SetConfigAtPath("auth.aws.aws_profile", "dev", ""); err != nil {
		t.Fatalf("set auth.aws.aws_profile error: %v", err)
	}
	if err := hc.SetConfigAtPath("auth.aws", nil, ""); err != nil {
		t.Fatalf("clear auth.aws error: %v", err)
	}

	plainStmt, err := sqlparser.Parse("SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	if err := hc.ResolveVariables(plainStmt); err != nil {
		t.Fatalf("ResolveVariables(plain) error: %v", err)
	}
	rmStmt, err := sqlparser.Parse("SELECT $variables.recursive_materialize")
	if err != nil {
		t.Fatal(err)
	}
	if err := hc.ResolveVariables(rmStmt); err != nil {
		t.Fatalf("ResolveVariables(recursive_materialize) error: %v", err)
	}
	secStmt, err := sqlparser.Parse("SELECT $auth.aws.credentials")
	if err != nil {
		t.Fatal(err)
	}
	if err := hc.ResolveVariables(secStmt); err == nil {
		t.Fatal("expected secret variable dereference disabled error")
	}
}

func TestResolveVariableIdentifiers_Errors(t *testing.T) {
	vars := map[string]any{"bad": 123}
	for _, q := range []string{
		"SELECT IDENTIFIER('a', 'b') FROM t",
		"SELECT IDENTIFIER('a..b') FROM t",
		"SELECT * FROM $bad",
		"UPDATE t SET $bad = 'v'",
		"SELECT * FROM t AS $bad",
	} {
		stmt, err := sqlparser.Parse(q)
		if err != nil {
			t.Fatalf("Parse(%q) error: %v", q, err)
		}
		if err := resolveVariableIdentifiers(stmt, vars); err == nil {
			t.Fatalf("resolveVariableIdentifiers(%q) = nil, want error", q)
		}
	}
}
