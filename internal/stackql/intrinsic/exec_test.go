package intrinsic //nolint:testpackage // Exercises unexported execFunc via GenerateStreamFunc.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

func setupExecShowResultsProvider(t *testing.T, handler http.HandlerFunc) *stagingTestCtx {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	reg := t.TempDir()
	provDir := filepath.Join(reg, "src", "demo", "v00.00.00000")
	if err := os.MkdirAll(provDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"provider.yaml": "name: demo\nversion: v00.00.00000\nproviderServices:\n  instances:\n    id: instances:v00.00.00000\n    name: instances\n    preferred: true\n    service:\n      $ref: instances.yaml\n",
		"instances.yaml": fmt.Sprintf(`openapi: 3.0.0
servers:
  - url: %s
paths:
  /api/v1/instance-operations/restart:
    post:
      operationId: restart
      responses:
        '200':
          content:
            application/json:
              schema:
                type: object
                properties:
                  data:
                    type: object
                    properties:
                      restarted_instances:
                        type: array
                        items:
                          type: object
                          properties:
                            id:
                              type: string
                            status:
                              type: string
components:
  x-stackQL-resources:
    instances:
      id: demo.instances.instances
      name: instances
      methods:
        restart:
          operation:
            $ref: '#/paths/~1api~1v1~1instance-operations~1restart/post'
          response:
            mediaType: application/json
            openAPIDocKey: '200'
            objectKey: $.data.restarted_instances
`, srv.URL),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(provDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := newStagingTestCtx(t, srv.URL)
	ctx.runtime.RegistryRaw = `{"url":"file:` + filepath.ToSlash(filepath.Join(reg, "registry")) + `","verifyConfig":{"nopVerify":true}}`
	return ctx
}

func readExecResultStream(t *testing.T, stream sqldata.ISQLResultStream) ([]string, [][]interface{}) {
	t.Helper()
	var cols []string
	var rows [][]interface{}
	for {
		res, readErr := stream.Read()
		if res != nil {
			if len(cols) == 0 {
				for _, col := range res.GetColumns() {
					cols = append(cols, col.GetName())
				}
			}
			for _, row := range res.GetRows() {
				rows = append(rows, row.GetRowDataNaive())
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			t.Fatalf("stream read error: %v", readErr)
		}
	}
	return cols, rows
}

func TestExecShowResultsReturnsRows(t *testing.T) {
	ctx := setupExecShowResultsProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"restarted_instances":[{"id":"0000000000000000000000000000a001","status":"restarting"}]}}`))
	})

	stmt, err := sqlparser.Parse("EXEC /*+ SHOWRESULTS */ stackql_unstable_demo.instances.instances.restart")
	if err != nil {
		t.Fatal(err)
	}
	fn, handled := GenerateStreamFunc(ctx, stmt)
	if !handled {
		t.Fatal("expected EXEC to be handled by intrinsic")
	}
	out := fn()
	if out.GetError() != nil {
		t.Fatalf("unexpected error: %v", out.GetError())
	}
	stream := out.GetSQLResult()
	if stream == nil {
		t.Fatalf("expected SQL result stream for EXEC /*+ SHOWRESULTS */, got nil (messages=%v)", out.GetMessages())
	}
	defer stream.Close()

	cols, rows := readExecResultStream(t, stream)
	if len(rows) != 1 {
		t.Fatalf("got %d rows (%v), want 1", len(rows), rows)
	}
	wantCols := "[id status]"
	if fmt.Sprint(cols) != wantCols {
		t.Fatalf("cols = %v, want %s", cols, wantCols)
	}
	wantRow := "[0000000000000000000000000000a001 restarting]"
	if fmt.Sprint(rows[0]) != wantRow {
		t.Fatalf("row[0] = %v, want %s", rows[0], wantRow)
	}
}

func TestExecWithoutShowResultsReturnsSuccessMessage(t *testing.T) {
	ctx := setupExecShowResultsProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"restarted_instances":[{"id":"0000000000000000000000000000a001","status":"restarting"}]}}`))
	})

	stmt, err := sqlparser.Parse("EXEC stackql_unstable_demo.instances.instances.restart")
	if err != nil {
		t.Fatal(err)
	}
	fn, handled := GenerateStreamFunc(ctx, stmt)
	if !handled {
		t.Fatal("expected EXEC to be handled by intrinsic")
	}
	out := fn()
	if out.GetError() != nil {
		t.Fatalf("unexpected error: %v", out.GetError())
	}
	if out.GetSQLResult() != nil {
		t.Fatal("expected nil SQL result stream without SHOWRESULTS")
	}
	if msgs := out.GetMessages(); len(msgs) != 1 || msgs[0] != mutationSuccessMessage {
		t.Fatalf("messages = %v, want [%q]", msgs, mutationSuccessMessage)
	}
}

func TestExecShowResultsEmptyResponsePreservesColumns(t *testing.T) {
	ctx := setupExecShowResultsProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"restarted_instances":[]}}`))
	})

	stmt, err := sqlparser.Parse("EXEC /*+ SHOWRESULTS */ stackql_unstable_demo.instances.instances.restart")
	if err != nil {
		t.Fatal(err)
	}
	fn, handled := GenerateStreamFunc(ctx, stmt)
	if !handled {
		t.Fatal("expected EXEC to be handled by intrinsic")
	}
	out := fn()
	if out.GetError() != nil {
		t.Fatalf("unexpected error: %v", out.GetError())
	}
	stream := out.GetSQLResult()
	if stream == nil {
		t.Fatal("expected non-nil SQL result stream for empty SHOWRESULTS")
	}
	defer stream.Close()

	var cols []string
	for _, col := range stream.GetColumns() {
		cols = append(cols, col.GetName())
	}
	wantCols := "[id status]"
	if fmt.Sprint(cols) != wantCols {
		t.Fatalf("cols = %v, want %s", cols, wantCols)
	}
}
