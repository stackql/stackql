package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgtype"
	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/iqlutil"
	"github.com/stackql/stackql/internal/stackql/logging"
	"github.com/stackql/stackql/internal/stackql/psqlwire"

	"github.com/olekukonko/tablewriter"
	"github.com/stackql/psql-wire/pkg/sqldata"
)

const (
	errorKey               string = "error"
	stderrPressentationStr string = "stderr"
)

type IOutputWriter interface {
	Write(sqldata.ISQLResultStream) error
	WriteError(error, string) error
}

// documentedOutputFormats are the formats named in the --output flag help.
const documentedOutputFormats string = "json | jsonl | table | csv | text | otel"

// ValidateFormat reports whether format names a writer GetOutputWriter can
// produce. Without it an unusable value only surfaces once the query has run
// and a writer is built, and the command still exits successfully.
func ValidateFormat(format string) error {
	switch strings.ToLower(format) {
	case constants.JSONStr,
		"jsonl",
		"ndjson",
		otelFormatStr,
		constants.TableStr,
		constants.CSVStr,
		constants.TextStr,
		constants.PrettyTextStr:
		return nil
	}
	return fmt.Errorf("output format '%s' is not supported, must be (%s)", format, documentedOutputFormats)
}

func writeStderrError(writer io.Writer, err error) error {
	_, e := fmt.Fprintln(writer, err.Error())
	return e
}

func GetOutputWriter(
	writer io.Writer,
	errWriter io.Writer,
	outputCtx internaldto.OutputContext,
) (IOutputWriter, error) {
	if errWriter == nil {
		errWriter = os.Stdout
	}
	ci := pgtype.NewConnInfo()
	switch strings.ToLower(outputCtx.RuntimeContext.OutputFormat) {
	case constants.JSONStr:
		jsonWriter := NewJSONWriter(writer, errWriter)
		return jsonWriter, nil
	case "jsonl", "ndjson":
		jsonlWriter := NewJSONLWriter(writer, errWriter)
		return jsonlWriter, nil
	case otelFormatStr:
		return NewOTelWriter(writer, errWriter, outputCtx.Query, outputCtx.StartTime), nil
	case constants.TableStr:
		tablewriter := TableWriter{
			AbstractTabularWriter{
				ci:        ci,
				outputCtx: outputCtx,
			},
			writer,
			errWriter,
		}
		return &tablewriter, nil
	case constants.CSVStr:
		csvwriter := CSVWriter{
			AbstractTabularWriter{
				ci:        ci,
				outputCtx: outputCtx,
			},
			writer,
			errWriter,
		}
		return &csvwriter, nil
	case constants.TextStr:
		rawWriter := RawWriter{
			AbstractTabularWriter{
				ci:        ci,
				outputCtx: outputCtx,
			},
			writer,
			errWriter,
		}
		return &rawWriter, nil
	case constants.PrettyTextStr:
		prettyWriter := PrettyWriter{
			AbstractTabularWriter{
				ci:        ci,
				outputCtx: outputCtx,
			},
			writer,
			errWriter,
		}
		return &prettyWriter, nil
	}
	return nil, fmt.Errorf(
		"unable to create output writer for output format = '%s'",
		outputCtx.RuntimeContext.OutputFormat)
}

type JSONWriter struct {
	writer    io.Writer
	errWriter io.Writer
}

type JSONLWriter struct {
	writer    io.Writer
	errWriter io.Writer
}

type writeFlusher interface {
	Flush() error
}

func NewJSONWriter(writer io.Writer, errWriter io.Writer) IOutputWriter {
	return &JSONWriter{
		writer:    writer,
		errWriter: errWriter,
	}
}

func NewJSONLWriter(writer io.Writer, errWriter io.Writer) IOutputWriter {
	return &JSONLWriter{
		writer:    writer,
		errWriter: errWriter,
	}
}

type AbstractTabularWriter struct {
	ci        *pgtype.ConnInfo
	outputCtx internaldto.OutputContext
}

type TableWriter struct {
	AbstractTabularWriter
	writer    io.Writer
	errWriter io.Writer
}

type CSVWriter struct {
	AbstractTabularWriter
	writer    io.Writer
	errWriter io.Writer
}

type RawWriter struct {
	AbstractTabularWriter
	writer    io.Writer
	errWriter io.Writer
}

type PrettyWriter struct {
	AbstractTabularWriter
	writer    io.Writer
	errWriter io.Writer
}

// writeRecord publishes a fully encoded record before the next record is read.
func writeRecord(w io.Writer, record []byte) error {
	n, err := w.Write(record)
	if err != nil {
		return err
	}
	if n != len(record) {
		return io.ErrShortWrite
	}
	if flusher, ok := w.(writeFlusher); ok {
		return flusher.Flush()
	}
	return nil
}

func (jw *JSONWriter) Write(res sqldata.ISQLResultStream) error {
	prefix := byte('[')
	for {
		result, readErr := res.Read()
		if result != nil {
			for _, row := range result.ToArr() {
				encoded, err := json.Marshal(row)
				if err != nil {
					return errors.Join(err, jw.finish(prefix))
				}
				record := append([]byte{prefix}, encoded...)
				if writeErr := writeRecord(jw.writer, record); writeErr != nil {
					return writeErr
				}
				prefix = ','
			}
		}
		if readErr != nil {
			closeErr := jw.finish(prefix)
			if errors.Is(readErr, io.EOF) {
				return closeErr
			}
			return errors.Join(readErr, closeErr)
		}
	}
}

func (jw *JSONWriter) finish(prefix byte) error {
	if prefix == '[' {
		// Preserve the existing representation of an empty result.
		return writeRecord(jw.writer, []byte("null"))
	}
	return writeRecord(jw.writer, []byte("]"))
}

func (jw *JSONWriter) writeRows(rows []map[string]interface{}) error {
	encoded, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return writeRecord(jw.writer, encoded)
}

func (jw *JSONWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(jw.errWriter, err)
	}
	rows := make([]map[string]interface{}, 0, 1)
	rows = append(rows,
		map[string]interface{}{
			errorKey: err.Error(),
		},
	)
	return jw.writeRows(rows)
}

func (jw *JSONLWriter) writeRowsFromResult(res sqldata.ISQLResultStream) error {
	for {
		result, readErr := res.Read()
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		if result != nil {
			if err := jw.writeRows(result.ToArr()); err != nil {
				return err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
	}
}

func (jw *JSONLWriter) writeRows(rows []map[string]interface{}) error {
	for _, row := range rows {
		jsonBytes, jsonErr := json.Marshal(row)
		if jsonErr != nil {
			return jsonErr
		}
		if err := writeRecord(jw.writer, append(jsonBytes, '\n')); err != nil {
			return err
		}
	}
	return nil
}

func (jw *JSONLWriter) Write(res sqldata.ISQLResultStream) error {
	return jw.writeRowsFromResult(res)
}

func (jw *JSONLWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(jw.errWriter, err)
	}
	rows := make([]map[string]interface{}, 0, 1)
	rows = append(rows,
		map[string]interface{}{
			errorKey: err.Error(),
		},
	)
	return jw.writeRows(rows)
}

func (tw *AbstractTabularWriter) getHeader(res sqldata.ISQLResult) []string {
	var headers []string
	for _, col := range res.GetColumns() {
		headers = append(headers, col.GetName())
	}
	return headers
}

func (tw *TableWriter) configureTable(table *tablewriter.Table) {
	table.SetCenterSeparator("|")
	table.SetRowLine(true)
	table.SetAutoFormatHeaders(false)
}

//nolint:gocognit // acceptable
func (tw *TableWriter) Write(res sqldata.ISQLResultStream) error {
	var isHeaderRead, hasColumns bool
	var table *tablewriter.Table
	for {
		var rowsArr [][]string
		r, err := res.Read()
		logging.GetLogger().Debugln(fmt.Sprintf("result from stream: %v", r))
		if err != nil { //nolint:nestif // acceptable
			if errors.Is(err, io.EOF) {
				if !isHeaderRead {
					header := tw.getHeader(r)
					table = tablewriter.NewWriter(tw.writer)
					table.SetHeader(header)
					hasColumns = len(header) > 0
					isHeaderRead = true //nolint:ineffassign,wastedassign // looks false positive
				}
				rowsArr, err = tabulateResults(r, tw.ci)
				for _, rs := range rowsArr {
					table.Append(rs)
				}
				if hasColumns {
					tw.configureTable(table)
					table.Render()
				}
				return err
			}
			if hasColumns {
				tw.configureTable(table)
				table.Render()
			}
			return err
		}
		if !isHeaderRead {
			header := tw.getHeader(r)
			table = tablewriter.NewWriter(tw.writer)
			table.SetHeader(header)
			hasColumns = len(header) > 0
			isHeaderRead = true
		}
		rowsArr, err = tabulateResults(r, tw.ci)
		for _, rs := range rowsArr {
			table.Append(rs)
		}
		if err != nil {
			if hasColumns {
				tw.configureTable(table)
				table.Render()
			}
			return err
		}
	}
}

func decodeRow(colz []sqldata.ISQLColumn, row sqldata.ISQLRow, ci *pgtype.ConnInfo) ([][]byte, error) {
	var retVal [][]byte
	rawRow := row.GetRowDataNaive()
	if len(rawRow) != len(colz) {
		if len(rawRow) == 0 {
			return nil, nil
		}
		return nil, fmt.Errorf("row length != column count (%d != %d)", len(rawRow), len(colz))
	}
	for i, col := range colz {
		// Text formats use the same null spelling as backend-prepared results.
		// Keep the actual value nil for JSON and wire-protocol consumers.
		if rawRow[i] == nil {
			retVal = append(retVal, []byte("null"))
			continue
		}
		b, err := psqlwire.ExtractRowElement(col, rawRow[i], ci)
		if err != nil {
			return nil, err
		}
		retVal = append(retVal, b)
	}
	return retVal, nil
}

func tabulateResults(r sqldata.ISQLResult, ci *pgtype.ConnInfo) ([][]string, error) {
	var retVal [][]string
	colz := r.GetColumns()
	for _, v := range r.GetRows() {
		rd, err := decodeRow(colz, v, ci)
		if err != nil {
			return retVal, err
		}
		if rd == nil {
			continue
		}
		var rs []string
		for _, b := range rd {
			rs = append(rs, string(b))
		}
		retVal = append(retVal, rs)
	}
	return retVal, nil
}

func formatRow(columns []sqldata.ISQLColumn, row sqldata.ISQLRow, ci *pgtype.ConnInfo) ([]string, error) {
	decoded, err := decodeRow(columns, row, ci)
	if err != nil || decoded == nil {
		return nil, err
	}
	record := make([]string, len(decoded))
	for i, value := range decoded {
		record[i] = string(value)
	}
	return record, nil
}

func writeResultBatches(res sqldata.ISQLResultStream, write func(sqldata.ISQLResult) error) error {
	for {
		result, readErr := res.Read()
		if result != nil {
			if err := write(result); err != nil {
				return err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func writeFormattedRows(result sqldata.ISQLResult, ci *pgtype.ConnInfo, write func([]string) error) error {
	columns := result.GetColumns()
	for _, raw := range result.GetRows() {
		row, decodeErr := formatRow(columns, raw, ci)
		if decodeErr != nil {
			return decodeErr
		}
		if row != nil {
			if err := write(row); err != nil {
				return err
			}
		}
	}
	return nil
}

func (tw *AbstractTabularWriter) writeRows(
	res sqldata.ISQLResultStream, writeHeader, writeRow func([]string) error,
) error {
	headerWritten := tw.outputCtx.RuntimeContext.CSVHeadersDisable
	return writeResultBatches(res, func(result sqldata.ISQLResult) error {
		if !headerWritten {
			if err := writeHeader(tw.getHeader(result)); err != nil {
				return err
			}
			headerWritten = true
		}
		return writeFormattedRows(result, tw.ci, writeRow)
	})
}

func newCSVRecordWriter(writer io.Writer, delimiter string) func([]string) error {
	var record bytes.Buffer
	encoder := csv.NewWriter(&record)
	if delimiter != "" {
		encoder.Comma, _ = utf8.DecodeRuneInString(delimiter)
	}
	return func(fields []string) error {
		if err := encoder.Write(fields); err != nil {
			return err
		}
		encoder.Flush()
		if err := encoder.Error(); err != nil {
			return err
		}
		err := writeRecord(writer, record.Bytes())
		record.Reset()
		return err
	}
}

func (csvw *CSVWriter) Write(res sqldata.ISQLResultStream) error {
	write := newCSVRecordWriter(csvw.writer, csvw.outputCtx.RuntimeContext.Delimiter)
	return csvw.writeRows(res, write, write)
}

func writeTextRecord(w io.Writer, fields []string) error {
	return writeRecord(w, []byte(strings.Join(fields, ",")+"\n"))
}

func (rw *RawWriter) Write(res sqldata.ISQLResultStream) error {
	write := func(fields []string) error { return writeTextRecord(rw.writer, fields) }
	return rw.writeRows(res, write, write)
}

func (rw *PrettyWriter) Write(res sqldata.ISQLResultStream) error {
	header := func(fields []string) error { return writeTextRecord(rw.writer, fields) }
	return rw.writeRows(res, header, func(row []string) error {
		for i, field := range row {
			if pretty, err := iqlutil.PrettyPrintSomeJSON([]byte(field)); err == nil {
				row[i] = string(pretty)
			}
		}
		return writeTextRecord(rw.writer, row)
	})
}

func (csvw *CSVWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(csvw.errWriter, err)
	}
	write := newCSVRecordWriter(csvw.writer, ",")
	if writeErr := write([]string{errorKey}); writeErr != nil {
		return writeErr
	}
	return write([]string{err.Error()})
}

func (rw *RawWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(rw.errWriter, err)
	}
	if writeErr := writeTextRecord(rw.writer, []string{errorKey}); writeErr != nil {
		return writeErr
	}
	return writeTextRecord(rw.writer, []string{err.Error()})
}

func (rw *PrettyWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(rw.errWriter, err)
	}
	if writeErr := writeTextRecord(rw.writer, []string{errorKey}); writeErr != nil {
		return writeErr
	}
	return writeTextRecord(rw.writer, []string{err.Error()})
}

func (tw *TableWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(tw.errWriter, err)
	}
	table := tablewriter.NewWriter(tw.writer)
	table.SetHeader([]string{errorKey})
	table.Append(
		[]string{
			err.Error(),
		},
	)
	tw.configureTable(table)
	table.Render()
	return nil
}
