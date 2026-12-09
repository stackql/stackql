package util //nolint:testpackage // exercise unexported helpers

import (
	"io"
	"testing"

	"github.com/lib/pq/oid"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stackql/stackql/internal/stackql/typing"
)

func TestPrepareResultSetPreservesEmptySchema(t *testing.T) {
	cfg, err := typing.NewTypingConfig("sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	payload := internaldto.NewPrepareResultSetDTO(nil, nil, []string{"alias", "name"}, nil, nil, nil, cfg)
	payload.ColumnOIDs = []oid.Oid{oid.T_int4, oid.T_text}
	output := PrepareResultSet(payload)
	if output.GetError() != nil {
		t.Fatal(output.GetError())
	}
	stream := output.GetSQLResult()
	for range 2 {
		columns := stream.GetColumns()
		if len(columns) != 2 || columns[0].GetName() != "alias" ||
			columns[0].GetObjectID() != uint32(oid.T_int4) || columns[1].GetName() != "name" {
			t.Fatalf("unexpected columns: %v", columns)
		}
	}
	result, err := stream.Read()
	if err != io.EOF || result == nil || len(result.GetRows()) != 0 {
		t.Fatalf("expected a schema-bearing zero-row result and EOF, got %v, %v", result, err)
	}
}

// Issue 974: consumers close the stream (eg SubmitQuery on cancellation) even
// though PrepareResultSet already closed it; that must not panic.
func TestPrepareResultSetStreamToleratesRepeatedClose(t *testing.T) {
	cfg, err := typing.NewTypingConfig("sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	stream := PrepareResultSet(
		internaldto.NewPrepareResultSetDTO(nil, nil, []string{"name"}, nil, nil, nil, cfg),
	).GetSQLResult()
	for range 2 {
		if closeErr := stream.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
}

func mustParse(t *testing.T, sql string) sqlparser.Statement {
	t.Helper()
	stmt, err := sqlparser.Parse(sql)
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}
	return stmt
}

func TestExtractSQLNodeParams_ScalarOnlyIsSingleSet(t *testing.T) {
	stmt := mustParse(t, "delete from t where project = 'p1' and firewall = 'f1'")
	got, err := ExtractSQLNodeParams(stmt, nil)
	if err != nil {
		t.Fatalf("ExtractSQLNodeParams: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected a single parameter set, got %d", len(got))
	}
	if got[0]["project"] != "p1" || got[0]["firewall"] != "f1" {
		t.Errorf("unexpected parameter set: %v", got[0])
	}
}

func TestExtractSQLNodeParams_InListFansOutPerElement(t *testing.T) {
	// Issue #683: each IN-list element yields its own parameter set, with the
	// scalar parameters replicated into every set.
	stmt := mustParse(t, "delete from t where project = 'p1' and firewall in ('f1', 'f2', 'f3')")
	got, err := ExtractSQLNodeParams(stmt, nil)
	if err != nil {
		t.Fatalf("ExtractSQLNodeParams: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 parameter sets, got %d: %v", len(got), got)
	}
	seen := map[string]bool{}
	for _, row := range got {
		if row["project"] != "p1" {
			t.Errorf("scalar param not replicated: %v", row)
		}
		fw, isStr := row["firewall"].(string)
		if !isStr {
			t.Fatalf("firewall element not a string: %v", row["firewall"])
		}
		seen[fw] = true
	}
	for _, want := range []string{"f1", "f2", "f3"} {
		if !seen[want] {
			t.Errorf("missing parameter set for element %q; got %v", want, seen)
		}
	}
}

func TestExtractSQLNodeParams_MultipleInListsProduceCartesianProduct(t *testing.T) {
	stmt := mustParse(t, "delete from t where a in ('a1', 'a2') and b in ('b1', 'b2')")
	got, err := ExtractSQLNodeParams(stmt, nil)
	if err != nil {
		t.Fatalf("ExtractSQLNodeParams: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("expected 4 parameter sets (2x2 product), got %d: %v", len(got), got)
	}
	combos := map[string]bool{}
	for _, row := range got {
		combos[row["a"].(string)+"/"+row["b"].(string)] = true
	}
	for _, want := range []string{"a1/b1", "a1/b2", "a2/b1", "a2/b2"} {
		if !combos[want] {
			t.Errorf("missing combination %q; got %v", want, combos)
		}
	}
}

func TestExtractSQLNodeParams_NotInIsNotFannedOut(t *testing.T) {
	// NOT IN remains a client-side filter: it must not multiply parameter sets.
	stmt := mustParse(t, "delete from t where project = 'p1' and firewall not in ('f1', 'f2')")
	got, err := ExtractSQLNodeParams(stmt, nil)
	if err != nil {
		t.Fatalf("ExtractSQLNodeParams: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected a single parameter set for NOT IN, got %d", len(got))
	}
	if _, present := got[0]["firewall"]; present {
		t.Errorf("NOT IN must not supply the parameter, got %v", got[0])
	}
}

func TestTransformSQLRawParameters_JSONFuncExprPassesThrough(t *testing.T) {
	// Issue #700: JSON() values must survive to the request preparator for
	// query param transposition; other FuncExprs are still discarded here.
	jsonFunc := &sqlparser.FuncExpr{Name: sqlparser.NewColIdent("JSON")}
	wrappedJSONFunc := &sqlparser.FuncExpr{Name: sqlparser.NewColIdent("json")}
	otherFunc := &sqlparser.FuncExpr{Name: sqlparser.NewColIdent("strftime")}
	input := map[string]interface{}{
		"InstanceRequirements": jsonFunc,
		"WrappedRequirements":  parserutil.NewComparisonParameterMetadata(nil, wrappedJSONFunc, 0),
		"Evaluated":            otherFunc,
		"Scalar":               sqlparser.NewStrVal([]byte("x86_64")),
	}
	got, err := TransformSQLRawParameters(input, true)
	if err != nil {
		t.Fatalf("TransformSQLRawParameters: %v", err)
	}
	if got["InstanceRequirements"] != jsonFunc {
		t.Errorf("bare JSON() not passed through: %v", got["InstanceRequirements"])
	}
	if got["WrappedRequirements"] != wrappedJSONFunc {
		t.Errorf("metadata-wrapped JSON() not passed through: %v", got["WrappedRequirements"])
	}
	if _, present := got["Evaluated"]; present {
		t.Errorf("non-JSON FuncExpr must be discarded, got %v", got["Evaluated"])
	}
	if got["Scalar"] != "x86_64" {
		t.Errorf("scalar mishandled: %v", got["Scalar"])
	}
}
