package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgtype"
	"github.com/stackql/stackql/internal/stackql/constants"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/iqlutil"
	"github.com/stackql/stackql/internal/stackql/psqlwire"

	"github.com/olekukonko/tablewriter"
	"github.com/stackql/psql-wire/pkg/sqldata"
)

const (
	errorKey               string = "error"
	stderrPressentationStr string = "stderr"
)

// Rows written by the tabular writers when a row cannot be decoded.
const (
	partialAll    string = "all"    // every row that decodes
	partialBefore string = "before" // rows that precede it
	partialNone   string = "none"   // no rows
)

type IOutputWriter interface {
	Write(sqldata.ISQLResultStream) error
	WriteError(error, string) error
}

// documentedOutputFormats are the formats named in the --output flag help.
const documentedOutputFormats string = "json | jsonl | table | csv | text | otel"

// outputWriter builds the writer for one --output value.
type outputWriter func(io.Writer, io.Writer, internaldto.OutputContext) (IOutputWriter, error)

// outputWriters is the one list of --output values: the command line check,
// GetOutputWriter and the tests all read it, so a format added here is accepted
// and written without a second place to update.
//
//nolint:gochecknoglobals // a table, not state
var outputWriters = map[string]outputWriter{
	constants.JSONStr: func(writer io.Writer, errWriter io.Writer, _ internaldto.OutputContext) (IOutputWriter, error) {
		return newJSONWriter(writer, errWriter), nil
	},
	"jsonl": func(writer io.Writer, errWriter io.Writer, _ internaldto.OutputContext) (IOutputWriter, error) {
		return newJSONLWriter(writer, errWriter), nil
	},
	"ndjson": func(writer io.Writer, errWriter io.Writer, _ internaldto.OutputContext) (IOutputWriter, error) {
		return newJSONLWriter(writer, errWriter), nil
	},
	otelFormatStr: func(
		writer io.Writer, errWriter io.Writer, outputCtx internaldto.OutputContext,
	) (IOutputWriter, error) {
		return newOTelWriter(writer, errWriter, outputCtx.Query, outputCtx.StartTime), nil
	},
	constants.TableStr:      tabularFormatWriter(constants.TableStr),
	constants.CSVStr:        tabularFormatWriter(constants.CSVStr),
	constants.TextStr:       tabularFormatWriter(constants.TextStr),
	constants.PrettyTextStr: tabularFormatWriter(constants.PrettyTextStr),
}

func tabularFormatWriter(format string) outputWriter {
	return func(writer io.Writer, errWriter io.Writer, outputCtx internaldto.OutputContext) (IOutputWriter, error) {
		return newTabularOutputWriter(format, writer, errWriter, outputCtx)
	}
}

// Formats lists every --output value the writers accept, sorted. A test walks
// it so a format added above cannot be rejected at the command line.
func Formats() []string {
	formats := make([]string, 0, len(outputWriters))
	for format := range outputWriters {
		formats = append(formats, format)
	}
	sort.Strings(formats)
	return formats
}

// ValidateFormat reports whether format names a writer GetOutputWriter can
// produce. Without it an unusable value only surfaces once the query has run
// and a writer is built, and the command still exits successfully.
func ValidateFormat(format string) error {
	if _, ok := outputWriters[strings.ToLower(format)]; ok {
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
	format := strings.ToLower(outputCtx.RuntimeContext.OutputFormat)
	if build, ok := outputWriters[format]; ok {
		return build(writer, errWriter, outputCtx)
	}
	return nil, fmt.Errorf(
		"unable to create output writer for output format = '%s'",
		outputCtx.RuntimeContext.OutputFormat)
}

func newTabularOutputWriter(
	format string,
	writer io.Writer,
	errWriter io.Writer,
	outputCtx internaldto.OutputContext,
) (IOutputWriter, error) {
	partial := outputCtx.RuntimeContext.PartialResults
	switch partial {
	case "":
		partial = partialAll
	case partialAll, partialBefore, partialNone:
	default:
		return nil, fmt.Errorf(
			"unsupported partial results setting = '%s', must be one of (%s | %s | %s)",
			partial, partialAll, partialBefore, partialNone)
	}
	tw := tabularWriter{
		ci:        pgtype.NewConnInfo(),
		outputCtx: outputCtx,
		partial:   partial,
	}
	switch format {
	case constants.TableStr:
		return &tableWriter{tw, writer, errWriter}, nil
	case constants.CSVStr:
		return &csvWriter{tw, writer, errWriter}, nil
	case constants.TextStr:
		return &rawWriter{tw, writer, errWriter}, nil
	default:
		return &prettyWriter{tw, writer, errWriter}, nil
	}
}

type jsonWriter struct {
	writer    io.Writer
	errWriter io.Writer
}

type jsonlWriter struct {
	writer    io.Writer
	errWriter io.Writer
}

type writeFlusher interface {
	Flush() error
}

func newJSONWriter(writer io.Writer, errWriter io.Writer) IOutputWriter {
	return &jsonWriter{
		writer:    writer,
		errWriter: errWriter,
	}
}

func newJSONLWriter(writer io.Writer, errWriter io.Writer) IOutputWriter {
	return &jsonlWriter{
		writer:    writer,
		errWriter: errWriter,
	}
}

type tabularWriter struct {
	ci        *pgtype.ConnInfo
	outputCtx internaldto.OutputContext
	partial   string
}

type tableWriter struct {
	tabularWriter
	writer    io.Writer
	errWriter io.Writer
}

type csvWriter struct {
	tabularWriter
	writer    io.Writer
	errWriter io.Writer
}

type rawWriter struct {
	tabularWriter
	writer    io.Writer
	errWriter io.Writer
}

type prettyWriter struct {
	tabularWriter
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

func (jw *jsonWriter) Write(res sqldata.ISQLResultStream) error {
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

func (jw *jsonWriter) finish(prefix byte) error {
	if prefix == '[' {
		// Preserve the existing representation of an empty result.
		return writeRecord(jw.writer, []byte("null"))
	}
	return writeRecord(jw.writer, []byte("]"))
}

func (jw *jsonWriter) writeRows(rows []map[string]interface{}) error {
	encoded, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return writeRecord(jw.writer, encoded)
}

func (jw *jsonWriter) WriteError(err error, errorPresentation string) error {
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

func (jw *jsonlWriter) writeRowsFromResult(res sqldata.ISQLResultStream) error {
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

func (jw *jsonlWriter) writeRows(rows []map[string]interface{}) error {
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

func (jw *jsonlWriter) Write(res sqldata.ISQLResultStream) error {
	return jw.writeRowsFromResult(res)
}

func (jw *jsonlWriter) WriteError(err error, errorPresentation string) error {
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

func (tw *tabularWriter) getHeader(res sqldata.ISQLResult) []string {
	var headers []string
	for _, col := range res.GetColumns() {
		headers = append(headers, col.GetName())
	}
	return headers
}

func (tw *tableWriter) configureTable(table *tablewriter.Table) {
	table.SetCenterSeparator("|")
	table.SetRowLine(true)
	table.SetAutoFormatHeaders(false)
}

func (tw *tableWriter) Write(res sqldata.ISQLResultStream) error {
	var table *tablewriter.Table
	writeHeader := func(header []string) error {
		if len(header) > 0 {
			table = tablewriter.NewWriter(tw.writer)
			table.SetHeader(header)
		}
		return nil
	}
	writeRow := func(row []string) error {
		if table != nil {
			table.Append(row)
		}
		return nil
	}
	err := tw.writeTable(res, writeHeader, writeRow)
	if table != nil {
		tw.configureTable(table)
		table.Render()
	}
	return err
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

func writeFormattedRows(
	result sqldata.ISQLResult, ci *pgtype.ConnInfo, write func([]string) error, onDecodeError func(error) error,
) error {
	columns := result.GetColumns()
	for _, raw := range result.GetRows() {
		row, decodeErr := formatRow(columns, raw, ci)
		if decodeErr != nil {
			if err := onDecodeError(decodeErr); err != nil {
				return err
			}
			continue
		}
		if row != nil {
			if err := write(row); err != nil {
				return err
			}
		}
	}
	return nil
}

func (tw *tabularWriter) writeRows(
	res sqldata.ISQLResultStream, writeHeader, writeRow func([]string) error,
) error {
	if tw.outputCtx.RuntimeContext.CSVHeadersDisable {
		writeHeader = func([]string) error { return nil }
	}
	return tw.writeTable(res, writeHeader, writeRow)
}

// writeTable writes the header of the first batch and the decodable rows.
// tw.partial decides which rows are written once a row fails to decode; the
// first decode error is returned in every case.
func (tw *tabularWriter) writeTable(
	res sqldata.ISQLResultStream, writeHeader, writeRow func([]string) error,
) error {
	headerWritten := false
	var held [][]string
	var decodeErr error
	emit := writeRow
	if tw.partial == partialNone {
		emit = func(row []string) error { //nolint:unparam // must match writeRow
			held = append(held, row)
			return nil
		}
	}
	onDecodeError := func(err error) error {
		if tw.partial != partialAll {
			return err
		}
		if decodeErr == nil {
			decodeErr = err
		}
		return nil
	}
	err := writeResultBatches(res, func(result sqldata.ISQLResult) error {
		if !headerWritten {
			if err := writeHeader(tw.getHeader(result)); err != nil {
				return err
			}
			headerWritten = true
		}
		return writeFormattedRows(result, tw.ci, emit, onDecodeError)
	})
	if err = errors.Join(decodeErr, err); err != nil {
		return err
	}
	for _, row := range held {
		if err = writeRow(row); err != nil {
			return err
		}
	}
	return nil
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

func (csvw *csvWriter) Write(res sqldata.ISQLResultStream) error {
	write := newCSVRecordWriter(csvw.writer, csvw.outputCtx.RuntimeContext.Delimiter)
	return csvw.writeRows(res, write, write)
}

func writeTextRecord(w io.Writer, fields []string) error {
	return writeRecord(w, []byte(strings.Join(fields, ",")+"\n"))
}

func (rw *rawWriter) Write(res sqldata.ISQLResultStream) error {
	write := func(fields []string) error { return writeTextRecord(rw.writer, fields) }
	return rw.writeRows(res, write, write)
}

func (rw *prettyWriter) Write(res sqldata.ISQLResultStream) error {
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

func (csvw *csvWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(csvw.errWriter, err)
	}
	write := newCSVRecordWriter(csvw.writer, ",")
	if writeErr := write([]string{errorKey}); writeErr != nil {
		return writeErr
	}
	return write([]string{err.Error()})
}

func (rw *rawWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(rw.errWriter, err)
	}
	if writeErr := writeTextRecord(rw.writer, []string{errorKey}); writeErr != nil {
		return writeErr
	}
	return writeTextRecord(rw.writer, []string{err.Error()})
}

func (rw *prettyWriter) WriteError(err error, errorPresentation string) error {
	if errorPresentation == stderrPressentationStr {
		return writeStderrError(rw.errWriter, err)
	}
	if writeErr := writeTextRecord(rw.writer, []string{errorKey}); writeErr != nil {
		return writeErr
	}
	return writeTextRecord(rw.writer, []string{err.Error()})
}

func (tw *tableWriter) WriteError(err error, errorPresentation string) error {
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
