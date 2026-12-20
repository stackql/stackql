package sqlmachinery_test

import (
	"database/sql"
	"testing"

	"github.com/stackql/stackql/internal/stackql/sqlmachinery"
	_ "modernc.org/sqlite" // register the in-memory driver used below
)

var (
	_ sqlmachinery.Querier     = (*sql.DB)(nil)
	_ sqlmachinery.Querier     = (*sql.Tx)(nil)
	_ sqlmachinery.ExecQuerier = (*sql.DB)(nil)
	_ sqlmachinery.ExecQuerier = (*sql.Tx)(nil)
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open an in-memory database: %v", err)
	}
	// An in-memory database is private to its connection.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func exec(t *testing.T, execQuerier sqlmachinery.ExecQuerier, query string, args ...interface{}) sql.Result {
	t.Helper()
	res, err := execQuerier.Exec(query, args...)
	if err != nil {
		t.Fatalf("exec %q failed: %v", query, err)
	}
	return res
}

func countRows(t *testing.T, querier sqlmachinery.Querier) int {
	t.Helper()
	rows, err := querier.Query("SELECT COUNT(*) FROM t")
	if err != nil {
		t.Fatalf("unexpected query error: %v", err)
	}
	defer rows.Close()
	var count int
	for rows.Next() {
		if err = rows.Scan(&count); err != nil {
			t.Fatalf("unexpected scan error: %v", err)
		}
	}
	if err = rows.Err(); err != nil {
		t.Fatalf("unexpected rows error: %v", err)
	}
	return count
}

func TestExecQuerierRunsStatementsWithArguments(t *testing.T) {
	var eq sqlmachinery.ExecQuerier = openDB(t)
	exec(t, eq, "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT)")
	res := exec(t, eq, "INSERT INTO t (id, name) VALUES (?, ?)", 1, "one")
	affected, err := res.RowsAffected()
	if err != nil {
		t.Fatalf("unexpected error reading rows affected: %v", err)
	}
	if affected != 1 {
		t.Errorf("expected 1 row affected, got %d", affected)
	}
}

func TestExecQuerierReportsErrors(t *testing.T) {
	var eq sqlmachinery.ExecQuerier = openDB(t)
	if _, err := eq.Exec("NOT VALID SQL"); err == nil {
		t.Error("expected an error for invalid SQL")
	}
}

func TestQuerierReturnsRows(t *testing.T) {
	db := openDB(t)
	exec(t, db, "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT)")
	exec(t, db, "INSERT INTO t (id, name) VALUES (1, 'one'), (2, 'two'), (3, 'three')")

	var q sqlmachinery.Querier = db
	rows, err := q.Query("SELECT id, name FROM t WHERE id >= ? ORDER BY id", 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var (
			id   int
			name string
		)
		if err = rows.Scan(&id, &name); err != nil {
			t.Fatalf("unexpected scan error: %v", err)
		}
		names = append(names, name)
	}
	if err = rows.Err(); err != nil {
		t.Fatalf("unexpected rows error: %v", err)
	}
	if len(names) != 2 || names[0] != "two" || names[1] != "three" {
		t.Errorf("expected [two three], got %v", names)
	}
}

func TestQuerierReportsErrors(t *testing.T) {
	var q sqlmachinery.Querier = openDB(t)
	rows, err := q.Query("SELECT * FROM missing_table")
	if err == nil {
		defer rows.Close()
		t.Errorf("expected an error for a missing table, got rows with error %v", rows.Err())
	}
}

func TestTransactionSatisfiesBothInterfaces(t *testing.T) {
	db := openDB(t)
	exec(t, db, "CREATE TABLE t (id INTEGER PRIMARY KEY)")

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("unexpected error beginning a transaction: %v", err)
	}
	var eq sqlmachinery.ExecQuerier = tx
	exec(t, eq, "INSERT INTO t (id) VALUES (1)")
	if count := countRows(t, tx); count != 1 {
		t.Errorf("expected the transaction to see its own insert, got count %d", count)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatalf("unexpected rollback error: %v", err)
	}

	var after int
	if err = db.QueryRow("SELECT COUNT(*) FROM t").Scan(&after); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if after != 0 {
		t.Errorf("expected the rollback to discard the insert, got count %d", after)
	}
}
