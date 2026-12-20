package bundle_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/bundle"
	"github.com/stackql/stackql/internal/stackql/datasource/sql_datasource"
	"github.com/stackql/stackql/internal/stackql/dbmsinternal"
	"github.com/stackql/stackql/internal/stackql/garbagecollector"
	"github.com/stackql/stackql/internal/stackql/kstore"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sql_system"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
	"github.com/stackql/stackql/internal/stackql/tablenamespace"
	"github.com/stackql/stackql/internal/stackql/typing"
	"github.com/stackql/stackql/pkg/txncounter"
)

// Distinct non-nil doubles, so each getter must return its own instance.
type gcDouble struct {
	garbagecollector.GarbageCollector
}
type namespaceDouble struct{ tablenamespace.Collection }
type engineDouble struct{ sqlengine.SQLEngine }
type routerDouble struct{ dbmsinternal.Router }
type storeDouble struct{ kstore.KStore }
type counterDouble struct{ txncounter.Manager }
type typingDouble struct{ typing.Config }
type sessionDouble struct{ dto.SessionContext }
type sourceDouble struct{ sql_datasource.SQLDataSource }

type systemDouble struct {
	sql_system.SQLSystem
	formatter sqlparser.NodeFormatter
}

func (s *systemDouble) GetASTFormatter() sqlparser.NodeFormatter { return s.formatter }

type formatterGetter interface {
	GetASTFormatter() sqlparser.NodeFormatter
}

func newSystem() *systemDouble {
	return &systemDouble{formatter: func(buf *sqlparser.TrackedBuffer, _ sqlparser.SQLNode) {
		buf.WriteString("formatted")
	}}
}

func TestNewBundleReturnsSuppliedDependencies(t *testing.T) {
	gc, namespaces, engine := &gcDouble{}, &namespaceDouble{}, &engineDouble{}
	router, store, counter := &routerDouble{}, &storeDouble{}, &counterDouble{}
	typCfg, session, system := &typingDouble{}, &sessionDouble{}, newSystem()
	auth := map[string]*dto.AuthCtx{"widgets": {Type: "bearer"}}
	sources := map[string]sql_datasource.SQLDataSource{"primary": &sourceDouble{}}

	b := bundle.NewBundle(gc, namespaces, engine, system, router, store, counter, auth, sources, typCfg, session)

	checks := []struct {
		name      string
		got, want interface{}
	}{
		{"GetGC", b.GetGC(), gc},
		{"GetNamespaceCollection", b.GetNamespaceCollection(), namespaces},
		{"GetSQLEngine", b.GetSQLEngine(), engine},
		{"GetSQLSystem", b.GetSQLSystem(), system},
		{"GetDBMSInternalRouter", b.GetDBMSInternalRouter(), router},
		{"GetTxnStore", b.GetTxnStore(), store},
		{"GetTxnCounterManager", b.GetTxnCounterManager(), counter},
		{"GetTypingConfig", b.GetTypingConfig(), typCfg},
		{"GetSessionContext", b.GetSessionContext(), session},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s() = %v, want the supplied instance %v", check.name, check.got, check.want)
		}
	}
	if !reflect.DeepEqual(b.GetAuthContexts(), auth) {
		t.Errorf("GetAuthContexts() = %#v, want %#v", b.GetAuthContexts(), auth)
	}
	if got := b.GetSQLDataSources()["primary"]; got != sources["primary"] {
		t.Errorf("GetSQLDataSources()[primary] = %v, want the supplied source", got)
	}
}

func TestNewBundleKeepsSQLSystemFormatter(t *testing.T) {
	b := bundle.NewBundle(nil, nil, nil, newSystem(), nil, nil, nil, nil, nil, nil, nil)

	getter, ok := b.(formatterGetter)
	if !ok {
		t.Fatalf("NewBundle() returned %T, which does not expose GetASTFormatter", b)
	}
	formatter := getter.GetASTFormatter()
	if formatter == nil {
		t.Fatal("GetASTFormatter() = nil, want the SQL system formatter")
	}
	buf := sqlparser.NewTrackedBuffer(nil)
	formatter(buf, nil)
	if got := buf.String(); got != "formatted" {
		t.Errorf("formatter wrote %q, want %q", got, "formatted")
	}
}

func TestBundleStandardStreams(t *testing.T) {
	b := bundle.NewBundle(nil, nil, nil, newSystem(), nil, nil, nil, nil, nil, nil, nil)

	if w, ok := b.GetStdOut(); ok || w != nil {
		t.Fatalf("initial GetStdOut() = (%v, %v), want (nil, false)", w, ok)
	}
	if w, ok := b.GetStdErr(); ok || w != nil {
		t.Fatalf("initial GetStdErr() = (%v, %v), want (nil, false)", w, ok)
	}

	var stdout, stderr, replacement bytes.Buffer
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

	b.WithStdOut(&replacement)
	if w, _ := b.GetStdOut(); w != &replacement {
		t.Errorf("GetStdOut() after override = %v, want the replacement writer", w)
	}
	if w, _ := b.GetStdErr(); w != &stderr {
		t.Errorf("GetStdErr() changed when only stdout was overridden")
	}
}
