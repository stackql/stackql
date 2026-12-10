package mcpbackend //nolint:testpackage // exercise unexported helpers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// Issue #951: SQL NULL must surface as nil (JSON null), not as the scanned
// type's zero value ("", false, 0).
func TestReverseProxyQuery_NullValuesAreNil(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []*sqlmock.Column{
		sqlmock.NewColumn("s").OfType("TEXT", "").Nullable(true),
		sqlmock.NewColumn("b").OfType("BOOL", false).Nullable(true),
		sqlmock.NewColumn("i").OfType("INT4", int64(0)).Nullable(true),
	}
	mock.ExpectQuery("SELECT").WillReturnRows(
		mock.NewRowsWithColumnDefinition(cols...).
			AddRow(nil, nil, nil).
			AddRow("x", true, int64(7)),
	)

	b := &stackqlMCPReverseProxyService{db: db}
	rows, err := b.query(context.Background(), "SELECT s, b, i FROM t", unlimitedRowLimit)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	got, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	const want = `[{"b":null,"i":null,"s":null},{"b":true,"i":7,"s":"x"}]`
	if string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

// validate_select_query is open in every mode, so only a single EXPLAIN may
// reach the database: CTEs (recursive included) are explained, and anything
// that does not parse as one EXPLAIN is refused before any query is sent.
func TestReverseProxyValidateQuery_OnlyExplainReachesDatabase(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()
	b := &stackqlMCPReverseProxyService{db: db}

	for _, sql := range []string{
		"WITH a AS (SELECT 1 AS n) SELECT n FROM a",
		"WITH RECURSIVE t(n) AS (SELECT 1 AS n UNION ALL SELECT n + 1 AS n FROM t WHERE n < 4) SELECT n FROM t",
	} {
		mock.ExpectQuery("EXPLAIN FORMAT = TRADITIONAL " + sql).
			WillReturnRows(sqlmock.NewRows([]string{"valid"}).AddRow(true))
		if _, err := b.ValidateQuery(context.Background(), sql); err != nil {
			t.Errorf("ValidateQuery(%q): %v", sql, err)
		}
	}
	for _, sql := range []string{
		"WITH f AS (SELECT 1) DELETE FROM t WHERE id = 1",
		"SELECT 1; DELETE FROM t WHERE id = 1",
		"ANALYZE SELECT 1",
		"SHOW PROVIDERS",
		"EXEC p.s.r.m @id = 'x'",
	} {
		_, err := b.ValidateQuery(context.Background(), sql)
		if err == nil || strings.Contains(err.Error(), "was not expected") {
			t.Errorf("ValidateQuery(%q): expected refusal before any query, got %v", sql, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}
