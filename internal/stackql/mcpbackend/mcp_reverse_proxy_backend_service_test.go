package mcpbackend //nolint:testpackage // exercise unexported helpers

import (
	"context"
	"encoding/json"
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
