package input_data_staging //nolint:revive,stylecheck,testpackage // exercise result preparation

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stackql/stackql/internal/stackql/drm"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/sql_system"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
	"github.com/stackql/stackql/internal/stackql/typing"
)

type stubSQLSystem struct {
	sql_system.SQLSystem
}

func (stubSQLSystem) GetSQLEngine() sqlengine.SQLEngine { return nil }

type stubPreparedStatementCtx struct {
	drm.PreparedStatementCtx
}

type recordingDRMConfig struct {
	drm.Config
	payloads []map[string]interface{}
	err      error
}

func (c *recordingDRMConfig) GetSQLSystem() sql_system.SQLSystem { return stubSQLSystem{} }

func (c *recordingDRMConfig) ExecuteInsertDML(
	_ sqlengine.SQLEngine,
	_ drm.PreparedStatementCtx,
	payload map[string]interface{},
	_ string,
) (sql.Result, error) {
	c.payloads = append(c.payloads, payload)
	return nil, c.err
}

func mustTypingConfig(t *testing.T) typing.Config {
	t.Helper()
	cfg, err := typing.NewTypingConfig("sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func prepare(
	t *testing.T, mockRows *sqlmock.Rows, drmCfg drm.Config, insertCtx drm.PreparedStatementCtx,
) internaldto.ExecutorOutput {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT").WillReturnRows(mockRows)
	rows, err := db.Query("SELECT id, name FROM t")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rows.Close() })
	return NewNaiveNativeResultSetPreparator(rows, drmCfg, mustTypingConfig(t), insertCtx).PrepareNativeResultSet()
}

func idNameRows() *sqlmock.Rows {
	return sqlmock.NewRowsWithColumnDefinition(
		sqlmock.NewColumn("id").OfType("BIGINT", int64(0)),
		sqlmock.NewColumn("name").OfType("TEXT", ""),
	)
}

func assertErrorSchema(t *testing.T, output internaldto.ExecutorOutput) {
	t.Helper()
	columns := output.GetSQLResult().GetColumns()
	if len(columns) != 1 || columns[0].GetName() != "error" {
		t.Fatalf("expected a single 'error' column, got %v", columns)
	}
}

func TestNativeEmptyResultPreservesSchema(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRowsWithColumnDefinition(
		sqlmock.NewColumn("alias").OfType("TEXT", ""),
	))
	rows, err := db.Query("SELECT name AS alias WHERE false")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rows.Close() })
	cfg, err := typing.NewTypingConfig("sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	output := NewNaiveNativeResultSetPreparator(rows, nil, cfg, nil).PrepareNativeResultSet()
	if output.GetError() != nil {
		t.Fatal(output.GetError())
	}
	stream := output.GetSQLResult()
	columns := stream.GetColumns()
	if len(columns) != 1 || columns[0].GetName() != "alias" {
		t.Fatalf("unexpected columns: %v", columns)
	}
	result, err := stream.Read()
	if err != io.EOF || result == nil || len(result.GetRows()) != 0 {
		t.Fatalf("expected zero rows and EOF, got %v, %v", result, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNativeNilRows(t *testing.T) {
	output := NewNaiveNativeResultSetPreparator(nil, nil, mustTypingConfig(t), nil).PrepareNativeResultSet()
	if err := output.GetError(); err != nil {
		t.Fatal(err)
	}
	assertErrorSchema(t, output)
}

func TestNativeRowsAreReturnedAndInserted(t *testing.T) {
	drmCfg := &recordingDRMConfig{}
	output := prepare(t, idNameRows().AddRow(int64(1), "a").AddRow(int64(2), nil), drmCfg, stubPreparedStatementCtx{})
	if err := output.GetError(); err != nil {
		t.Fatal(err)
	}
	result, err := output.GetSQLResult().Read()
	if err != io.EOF {
		t.Fatalf("expected EOF, got %v", err)
	}
	if len(result.GetRows()) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(result.GetRows()))
	}
	var inserted [][]string
	for _, p := range drmCfg.payloads {
		inserted = append(inserted, []string{fmt.Sprint(p["id"]), fmt.Sprint(p["name"])})
	}
	if want := [][]string{{"1", "a"}, {"2", "<nil>"}}; !reflect.DeepEqual(inserted, want) {
		t.Fatalf("inserted %v, want %v", inserted, want)
	}
}

func TestNativeRowsWithoutInsertContext(t *testing.T) {
	drmCfg := &recordingDRMConfig{}
	output := prepare(t, idNameRows().AddRow(int64(1), "a"), drmCfg, nil)
	if err := output.GetError(); err != nil {
		t.Fatal(err)
	}
	if len(drmCfg.payloads) != 0 {
		t.Fatalf("expected no inserts, got %v", drmCfg.payloads)
	}
}

func TestNativeErrors(t *testing.T) {
	errInsert := errors.New("insert failed")

	t.Run("scan", func(t *testing.T) {
		output := prepare(t, idNameRows().AddRow("not a number", "a"), nil, nil)
		if output.GetError() == nil {
			t.Fatal("expected a scan error")
		}
		assertErrorSchema(t, output)
	})
	t.Run("insert", func(t *testing.T) {
		drmCfg := &recordingDRMConfig{err: errInsert}
		output := prepare(t, idNameRows().AddRow(int64(1), "a").AddRow(int64(2), "b"), drmCfg, stubPreparedStatementCtx{})
		if !errors.Is(output.GetError(), errInsert) {
			t.Fatalf("expected %v, got %v", errInsert, output.GetError())
		}
		if len(drmCfg.payloads) != 1 {
			t.Fatalf("expected to stop after the first insert, got %d", len(drmCfg.payloads))
		}
		assertErrorSchema(t, output)
	})
	t.Run("iteration", func(t *testing.T) {
		errRow := errors.New("connection lost")
		output := prepare(t, idNameRows().AddRow(int64(1), "a").AddRow(int64(2), "b").RowError(1, errRow), nil, nil)
		if !errors.Is(output.GetError(), errRow) {
			t.Fatalf("expected %v, got %v", errRow, output.GetError())
		}
	})
}

func TestGetRowDictLengthMismatch(t *testing.T) {
	if _, err := getRowDict([]string{"id", "name"}, []any{1}); err == nil {
		t.Fatal("expected an error when columns and values differ in length")
	}
}

func TestNativeClosedRows(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT").WillReturnRows(idNameRows())
	rows, err := db.Query("SELECT id, name FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if err = rows.Close(); err != nil { //nolint:sqlclosecheck // the test needs closed rows
		t.Fatal(err)
	}
	output := NewNaiveNativeResultSetPreparator(rows, nil, mustTypingConfig(t), nil).PrepareNativeResultSet()
	if output.GetError() == nil {
		t.Fatal("expected an error for closed rows")
	}
	assertErrorSchema(t, output)
}
