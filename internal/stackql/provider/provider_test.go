package provider_test

import (
	"errors"
	"testing"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"

	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/provider"
	"github.com/stackql/stackql/internal/stackql/registry"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sql_system"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
)

type stubTable struct {
	sqlengine.SQLExternalTable
	name string
}

func (t stubTable) GetName() string { return t.name }

type stubDoc struct {
	registry.ProviderDocument
	name   string
	tables map[string]sqlengine.SQLExternalTable
	err    error
}

func (d stubDoc) GetName() string { return d.name }
func (d stubDoc) ExternalTables() (map[string]sqlengine.SQLExternalTable, error) {
	return d.tables, d.err
}

type stubRegistry struct {
	registry.RegistryAPI
	doc                 registry.ProviderDocument
	err                 error
	gotName, gotVersion string
}

func (r *stubRegistry) LoadProviderByName(name, version string) (registry.ProviderDocument, error) {
	r.gotName, r.gotVersion = name, version
	return r.doc, r.err
}

type stubSystem struct {
	sql_system.SQLSystem
	err        error
	registered []string
}

func (s *stubSystem) RegisterExternalTable(conn string, table sqlengine.SQLExternalTable) error {
	s.registered = append(s.registered, conn+"/"+table.GetName())
	return s.err
}

func newProvider(t *testing.T, doc stubDoc, sys *stubSystem) provider.IProvider {
	t.Helper()
	prov, err := provider.GenerateProvider(dto.RuntimeCtx{}, "acme", "v9.8.7", &stubRegistry{doc: doc}, sys)
	if err != nil {
		t.Fatalf("GenerateProvider: %v", err)
	}
	return prov
}

func TestGenerateProvider(t *testing.T) {
	reg := &stubRegistry{doc: stubDoc{name: "acme"}}
	prov, err := provider.GenerateProvider(dto.RuntimeCtx{}, "acme", "v9.8.7", reg, &stubSystem{})
	if err != nil {
		t.Fatalf("GenerateProvider: %v", err)
	}
	if reg.gotName != "acme" || reg.gotVersion != "v9.8.7" {
		t.Fatalf("registry called with %q, %q", reg.gotName, reg.gotVersion)
	}
	if got := prov.GetProviderString(); got != "acme" {
		t.Fatalf("GetProviderString = %q", got)
	}
	doc, err := prov.GetProvider()
	if err != nil || doc.GetName() != "acme" {
		t.Fatalf("GetProvider = %v, %v", doc, err)
	}
}

func TestGenerateProviderLoadError(t *testing.T) {
	want := errors.New("load failed")
	prov, err := provider.GenerateProvider(
		dto.RuntimeCtx{}, "acme", "v1", &stubRegistry{err: want}, &stubSystem{})
	if !errors.Is(err, want) || prov != nil {
		t.Fatalf("got %v, %v", prov, err)
	}
}

func TestPersistStaticExternalSQLDataSource(t *testing.T) {
	sys := &stubSystem{}
	tables := map[string]sqlengine.SQLExternalTable{"k": stubTable{name: "tbl1"}}
	prov := newProvider(t, stubDoc{name: "acme", tables: tables}, sys)
	if err := prov.PersistStaticExternalSQLDataSource(dto.RuntimeCtx{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sys.registered) != 1 || sys.registered[0] != "acme/tbl1" {
		t.Fatalf("registered = %v", sys.registered)
	}
}

func TestPersistStaticExternalSQLDataSourceErrors(t *testing.T) {
	docErr := errors.New("tables failed")
	regErr := errors.New("register failed")
	one := map[string]sqlengine.SQLExternalTable{"k": stubTable{name: "tbl1"}}
	tests := []struct {
		name string
		doc  stubDoc
		sys  *stubSystem
		want error
	}{
		{"tables error", stubDoc{name: "acme", err: docErr}, &stubSystem{}, docErr},
		{"register error", stubDoc{name: "acme", tables: one}, &stubSystem{err: regErr}, regErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newProvider(t, tt.doc, tt.sys).PersistStaticExternalSQLDataSource(dto.RuntimeCtx{})
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
	sys := &stubSystem{}
	err := newProvider(t, stubDoc{name: "acme"}, sys).PersistStaticExternalSQLDataSource(dto.RuntimeCtx{})
	if err == nil {
		t.Fatal("expected error for empty external tables")
	}
	if len(sys.registered) != 0 {
		t.Fatalf("registered = %v", sys.registered)
	}
}

func TestShowAuthNilAuthCtx(t *testing.T) {
	meta, err := newProvider(t, stubDoc{name: "acme"}, &stubSystem{}).ShowAuth(providerCall(t), nil)
	if meta != nil || err == nil || err.Error() != constants.NotAuthenticatedShowStr {
		t.Fatalf("got %v, %v", meta, err)
	}
}

func newAuthCtx(authType, envVar, filePath string) *dto.AuthCtx {
	ac := &dto.AuthCtx{}
	ac.Type = authType
	ac.Username = "alice"
	ac.KeyEnvVar = envVar
	ac.KeyFilePath = filePath
	return ac
}

func TestShowAuth(t *testing.T) {
	prov := newProvider(t, stubDoc{name: "acme"}, &stubSystem{})
	tests := []struct {
		name       string
		ac         *dto.AuthCtx
		wantSource string
	}{
		{"env var source", newAuthCtx("null_auth", "ACME_KEY", ""), "credentialsenvvar:ACME_KEY"},
		{"file source", newAuthCtx("null_auth", "", "/tmp/acme.key"), "credentialsfilepath:/tmp/acme.key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			meta, err := prov.ShowAuth(providerCall(t), tt.ac)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if meta.Principal != "alice" || meta.Type != "NULL_AUTH" || meta.Source != tt.wantSource {
				t.Fatalf("got %+v", meta)
			}
		})
	}
}

func TestAuthUnknownType(t *testing.T) {
	prov := newProvider(t, stubDoc{name: "acme"}, &stubSystem{})
	ac := newAuthCtx("bogus", "ACME_KEY", "")
	if err := prov.CheckCredentialFile(providerCall(t), ac); err == nil {
		t.Fatal("CheckCredentialFile: expected error for unknown auth type")
	}
	if meta, err := prov.ShowAuth(providerCall(t), ac); err == nil || meta != nil {
		t.Fatalf("ShowAuth: got %v, %v", meta, err)
	}
}

func TestCheckCredentialFileNullAuth(t *testing.T) {
	prov := newProvider(t, stubDoc{name: "acme"}, &stubSystem{})
	if err := prov.CheckCredentialFile(providerCall(t), newAuthCtx("null_auth", "ACME_KEY", "")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func providerCall(t *testing.T) omnisdk.ClientContext {
	t.Helper()
	f := omnisdk.NewClientContextFactory(omnisdk.ClientOptions{TrustedLocal: true})
	c, e := f.NewCall(t.Context(), omnisdk.CallBinding{Tenant: "test", Subject: "test", Issuer: "test", Method: "test"})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
