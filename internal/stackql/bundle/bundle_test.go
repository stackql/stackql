package bundle

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/datasource/sql_datasource"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sql_system"
)

type formatterSQLSystem struct {
	sql_system.SQLSystem
}

func (formatterSQLSystem) GetASTFormatter() sqlparser.NodeFormatter {
	return nil
}

func TestNewBundleWiresDependencies(t *testing.T) {
	auth := map[string]*dto.AuthCtx{"auth": {}}
	sources := map[string]sql_datasource.SQLDataSource{}
	system := formatterSQLSystem{}

	b := NewBundle(nil, nil, nil, system, nil, nil, nil, auth, sources, nil, nil)

	if got := b.GetGC(); got != nil {
		t.Fatalf("GetGC() = %v, want nil", got)
	}
	if got := b.GetNamespaceCollection(); got != nil {
		t.Fatalf("GetNamespaceCollection() = %v, want nil", got)
	}
	if got := b.GetDBMSInternalRouter(); got != nil {
		t.Fatalf("GetDBMSInternalRouter() = %v, want nil", got)
	}
	if got := b.GetSQLEngine(); got != nil {
		t.Fatalf("GetSQLEngine() = %v, want nil", got)
	}
	if got := b.GetSQLSystem(); got != system {
		t.Fatalf("GetSQLSystem() did not return the configured system")
	}
	if got := b.GetTxnCounterManager(); got != nil {
		t.Fatalf("GetTxnCounterManager() = %v, want nil", got)
	}
	if got := b.GetTxnStore(); got != nil {
		t.Fatalf("GetTxnStore() = %v, want nil", got)
	}
	if got := b.GetTypingConfig(); got != nil {
		t.Fatalf("GetTypingConfig() = %v, want nil", got)
	}
	if got := b.GetSessionContext(); got != nil {
		t.Fatalf("GetSessionContext() = %v, want nil", got)
	}
	if !reflect.DeepEqual(b.GetAuthContexts(), auth) {
		t.Fatalf("GetAuthContexts() = %#v, want %#v", b.GetAuthContexts(), auth)
	}
	if !reflect.DeepEqual(b.GetSQLDataSources(), sources) {
		t.Fatalf("GetSQLDataSources() = %#v, want %#v", b.GetSQLDataSources(), sources)
	}

	concrete, ok := b.(*simpleBundle)
	if !ok {
		t.Fatalf("NewBundle() returned %T, want *simpleBundle", b)
	}
	if got := concrete.GetASTFormatter(); got != nil {
		t.Fatalf("GetASTFormatter() = %v, want nil", got)
	}
}

func TestBundleStandardStreams(t *testing.T) {
	b := NewBundle(nil, nil, nil, formatterSQLSystem{}, nil, nil, nil, nil, nil, nil, nil)

	if w, ok := b.GetStdOut(); ok || w != nil {
		t.Fatalf("initial GetStdOut() = (%v, %v), want (nil, false)", w, ok)
	}
	if w, ok := b.GetStdErr(); ok || w != nil {
		t.Fatalf("initial GetStdErr() = (%v, %v), want (nil, false)", w, ok)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if got := b.WithStdOut(&stdout); got != b {
		t.Fatalf("WithStdOut() changed the bundle instance")
	}
	if got := b.WithStdErr(&stderr); got != b {
		t.Fatalf("WithStdErr() changed the bundle instance")
	}

	if w, ok := b.GetStdOut(); !ok || w != &stdout {
		t.Fatalf("GetStdOut() = (%v, %v), want configured buffer and true", w, ok)
	}
	if w, ok := b.GetStdErr(); !ok || w != &stderr {
		t.Fatalf("GetStdErr() = (%v, %v), want configured buffer and true", w, ok)
	}
}
