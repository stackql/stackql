//nolint:testpackage // The test stream exercises the package's output writer behavior.
package output

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

type partialTableStream struct {
	sqldata.ISQLResultStream
	batch   sqldata.ISQLResult
	failure error
	read    bool
}

func (s *partialTableStream) Read() (sqldata.ISQLResult, error) {
	if !s.read {
		s.read = true
		return s.batch, nil
	}
	return nil, s.failure
}
func (s *partialTableStream) GetColumns() []sqldata.ISQLColumn { return s.batch.GetColumns() }
func (s *partialTableStream) Close() error                     { return nil }

func TestTableWriterRetainsCompletedRowsOnStreamFailure(t *testing.T) {
	failure := errors.New("continuation failed")
	table := sqldata.NewSQLTable(0, "partial")
	column := sqldata.NewSQLColumn(table, "id", 0, 25, 1024, 0, "TextFormat")
	batch := sqldata.NewSQLResult([]sqldata.ISQLColumn{column}, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{"one"})})
	stream := &partialTableStream{batch: batch, failure: failure}
	var output, stderr bytes.Buffer
	writer, err := GetOutputWriter(&output, &stderr, internaldto.OutputContext{RuntimeContext: dto.RuntimeCtx{OutputFormat: "table"}, Result: stream})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(stream); !errors.Is(err, failure) {
		t.Fatalf("stream failure = %v", err)
	}
	if !strings.Contains(output.String(), "one") || !strings.Contains(output.String(), "id") {
		t.Fatalf("completed table was discarded: %q", output.String())
	}
}

func TestCSVWriterRetainsCompletedRowsOnStreamFailure(t *testing.T) {
	failure := errors.New("continuation failed")
	table := sqldata.NewSQLTable(0, "partial")
	column := sqldata.NewSQLColumn(table, "id", 0, 25, 1024, 0, "TextFormat")
	batch := sqldata.NewSQLResult([]sqldata.ISQLColumn{column}, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{"one"})})
	stream := &partialTableStream{batch: batch, failure: failure}
	var output, stderr bytes.Buffer
	writer, err := GetOutputWriter(&output, &stderr, internaldto.OutputContext{RuntimeContext: dto.RuntimeCtx{OutputFormat: "csv", Delimiter: ","}, Result: stream})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(stream); !errors.Is(err, failure) {
		t.Fatalf("stream failure = %v", err)
	}
	if !strings.Contains(output.String(), "one") || !strings.Contains(output.String(), "id") {
		t.Fatalf("completed csv rows were discarded: %q", output.String())
	}
}

type batchedStream struct {
	sqldata.ISQLResultStream
	batches []sqldata.ISQLResult
	next    int
}

func (s *batchedStream) Read() (sqldata.ISQLResult, error) {
	if s.next >= len(s.batches) {
		return nil, io.EOF
	}
	b := s.batches[s.next]
	s.next++
	return b, nil
}
func (s *batchedStream) GetColumns() []sqldata.ISQLColumn { return s.batches[0].GetColumns() }
func (s *batchedStream) Close() error                     { return nil }

func TestCSVWriterRetainsEarlierChunksOnUndecodableChunk(t *testing.T) {
	table := sqldata.NewSQLTable(0, "partial")
	column := sqldata.NewSQLColumn(table, "id", 0, 25, 1024, 0, "TextFormat")
	cols := []sqldata.ISQLColumn{column}
	good := sqldata.NewSQLResult(cols, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{"one"})})
	// two values for a single column: decoding fails on this chunk
	bad := sqldata.NewSQLResult(cols, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{"x", "y"})})
	stream := &batchedStream{batches: []sqldata.ISQLResult{good, bad}}
	var output, stderr bytes.Buffer
	writer, err := GetOutputWriter(&output, &stderr, internaldto.OutputContext{RuntimeContext: dto.RuntimeCtx{OutputFormat: "csv", Delimiter: ","}, Result: stream})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(stream); err == nil {
		t.Fatal("expected decode error for malformed chunk")
	}
	if !strings.Contains(output.String(), "one") {
		t.Fatalf("rows from earlier chunks were discarded: %q", output.String())
	}
}

func TestTableWriterRetainsEarlierChunksOnUndecodableChunk(t *testing.T) {
	table := sqldata.NewSQLTable(0, "partial")
	column := sqldata.NewSQLColumn(table, "id", 0, 25, 1024, 0, "TextFormat")
	cols := []sqldata.ISQLColumn{column}
	good := sqldata.NewSQLResult(cols, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{"one"})})
	// two values for a single column: decoding fails on this chunk
	bad := sqldata.NewSQLResult(cols, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{"x", "y"})})
	stream := &batchedStream{batches: []sqldata.ISQLResult{good, bad}}
	var output, stderr bytes.Buffer
	writer, err := GetOutputWriter(&output, &stderr, internaldto.OutputContext{RuntimeContext: dto.RuntimeCtx{OutputFormat: "table"}, Result: stream})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(stream); err == nil {
		t.Fatal("expected decode error for malformed chunk")
	}
	if !strings.Contains(output.String(), "one") {
		t.Fatalf("rows from earlier chunks were discarded: %q", output.String())
	}
}

// eofStream delivers its only batch together with io.EOF.
type eofStream struct {
	sqldata.ISQLResultStream
	batch sqldata.ISQLResult
}

func (s *eofStream) Read() (sqldata.ISQLResult, error) { return s.batch, io.EOF }

func TestTextWritersRetainRowsBeforeUndecodableRow(t *testing.T) {
	table := sqldata.NewSQLTable(0, "partial")
	column := sqldata.NewSQLColumn(table, "id", 0, 25, 1024, 0, "TextFormat")
	cols := []sqldata.ISQLColumn{column}
	// the second row has two values for a single column, so decoding fails on it
	batch := sqldata.NewSQLResult(cols, 1, 0, []sqldata.ISQLRow{
		sqldata.NewSQLRow([]interface{}{"one"}),
		sqldata.NewSQLRow([]interface{}{"x", "y"}),
	})
	for _, format := range []string{"table", "csv", "text", "pptext"} {
		// midStream: the batch arrives with a nil error; otherwise it arrives with io.EOF
		for _, midStream := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/midStream=%t", format, midStream), func(t *testing.T) {
				var stream sqldata.ISQLResultStream = &batchedStream{batches: []sqldata.ISQLResult{batch}}
				if !midStream {
					stream = &eofStream{batch: batch}
				}
				var output, stderr bytes.Buffer
				writer, err := GetOutputWriter(&output, &stderr, internaldto.OutputContext{
					RuntimeContext: dto.RuntimeCtx{OutputFormat: format, Delimiter: ","},
					Result:         stream,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := writer.Write(stream); err == nil {
					t.Fatal("expected decode error for malformed row")
				}
				if !strings.Contains(output.String(), "one") {
					t.Fatalf("rows before the malformed one were discarded: %q", output.String())
				}
			})
		}
	}
}

func TestTabularWritersPartialResults(t *testing.T) {
	for _, tc := range []struct {
		partial string
		rows    []string
	}{
		{partial: "", rows: []string{"one"}},
		{partial: "before", rows: []string{"one"}},
		{partial: "none"},
		{partial: "all", rows: []string{"one", "three"}},
	} {
		for _, format := range []string{"table", "csv", "text", "pptext"} {
			t.Run(fmt.Sprintf("%s/%s", tc.partial, format), func(t *testing.T) {
				output := writePartialResults(t, format, tc.partial)
				if !strings.Contains(output, "id") {
					t.Errorf("header missing: %q", output)
				}
				for _, row := range []string{"one", "three"} {
					if strings.Contains(output, row) != slices.Contains(tc.rows, row) {
						t.Errorf("row %q: want written = %t, got %q", row, slices.Contains(tc.rows, row), output)
					}
				}
			})
		}
	}
}

func TestTabularWritersPartialNoneWithoutDecodeErrors(t *testing.T) {
	failure := errors.New("later page failed")
	for _, format := range []string{"table", "csv", "text", "pptext"} {
		for _, tc := range []struct {
			name    string
			stream  sqldata.ISQLResultStream
			rows    int
			failure error
		}{
			{
				name:   "complete",
				stream: &batchedStream{batches: []sqldata.ISQLResult{newBatchResult(t, 0, 2), newBatchResult(t, 2, 2)}},
				rows:   4,
			},
			{
				name:    "read failure",
				stream:  &partialTableStream{batch: newBatchResult(t, 0, 2), failure: failure},
				failure: failure,
			},
		} {
			t.Run(format+"/"+tc.name, func(t *testing.T) {
				var output, stderr bytes.Buffer
				writer, err := GetOutputWriter(&output, &stderr, internaldto.OutputContext{
					RuntimeContext: dto.RuntimeCtx{OutputFormat: format, Delimiter: ",", PartialResults: "none"},
					Result:         tc.stream,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := writer.Write(tc.stream); !errors.Is(err, tc.failure) {
					t.Fatalf("want error %v, got %v", tc.failure, err)
				}
				if !strings.Contains(output.String(), "id") {
					t.Errorf("header missing: %q", output.String())
				}
				var want []string
				for i := range tc.rows {
					want = append(want, fmt.Sprintf("row-%d", i))
				}
				if got := regexp.MustCompile(`row-\d`).FindAllString(output.String(), -1); !slices.Equal(got, want) {
					t.Errorf("want rows %v, got %v", want, got)
				}
			})
		}
	}
}

// writePartialResults writes rows "one", an undecodable row and, in a later
// batch, "three".
func writePartialResults(t *testing.T, format, partial string) string {
	t.Helper()
	table := sqldata.NewSQLTable(0, "partial")
	column := sqldata.NewSQLColumn(table, "id", 0, 25, 1024, 0, "TextFormat")
	cols := []sqldata.ISQLColumn{column}
	stream := &batchedStream{batches: []sqldata.ISQLResult{
		sqldata.NewSQLResult(cols, 1, 0, []sqldata.ISQLRow{
			sqldata.NewSQLRow([]interface{}{"one"}),
			sqldata.NewSQLRow([]interface{}{"x", "y"}),
		}),
		sqldata.NewSQLResult(cols, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{"three"})}),
	}}
	var output, stderr bytes.Buffer
	writer, err := GetOutputWriter(&output, &stderr, internaldto.OutputContext{
		RuntimeContext: dto.RuntimeCtx{OutputFormat: format, Delimiter: ",", PartialResults: partial},
		Result:         stream,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(stream); err == nil || !strings.Contains(err.Error(), "row length != column count") {
		t.Fatalf("expected decode error for malformed row, got %v", err)
	}
	return output.String()
}

func TestGetOutputWriterRejectsUnknownPartialResults(t *testing.T) {
	_, err := GetOutputWriter(&bytes.Buffer{}, &bytes.Buffer{}, internaldto.OutputContext{
		RuntimeContext: dto.RuntimeCtx{OutputFormat: "csv", PartialResults: "some"},
	})
	if err == nil || !strings.Contains(err.Error(), "'some'") {
		t.Fatalf("expected unsupported setting error, got %v", err)
	}
}
