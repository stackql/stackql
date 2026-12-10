// Package render produces text renderings of tool results for MCP clients.
package render

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

const noResults = "**no results**"

// Text content render formats (issue #669).  Markdown is the historical
// default; JSON renders the same DTO carried in structuredContent as compact
// JSON so text-only MCP consumers get a machine-readable payload.
const (
	FormatMarkdown = "markdown"
	FormatJSON     = "json"
)

// IsLegalFormat reports whether the supplied format name is supported.
// The empty string is legal and means "use the default".
func IsLegalFormat(format string) bool {
	switch format {
	case "", FormatMarkdown, FormatJSON:
		return true
	default:
		return false
	}
}

// JSONValue renders any value as compact JSON for text content.  Row sets
// pass through UnwrapRows first so database/sql nullable wrappers serialise
// as their scalar payloads rather than {Valid, ...} envelopes.
func JSONValue(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, fmt.Sprintf("failed to marshal: %v", err))
	}
	return string(b)
}

// UnwrapRows returns a copy of `rows` with database/sql nullable wrappers
// collapsed to their scalar payloads (see unwrap).
func UnwrapRows(rows []map[string]any) []map[string]any {
	return mapRows(rows, unwrap)
}

// ScalarRows is UnwrapRows for structured payloads: an invalid wrapper (SQL
// NULL) becomes nil, so it serialises as JSON null.
func ScalarRows(rows []map[string]any) []map[string]any {
	return mapRows(rows, func(v any) any {
		if isNullWrapper(v) {
			return nil
		}
		return unwrap(v)
	})
}

func mapRows(rows []map[string]any, value func(any) any) []map[string]any {
	clean := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		cleanRow := make(map[string]any, len(row))
		for k, v := range row {
			cleanRow[k] = value(v)
		}
		clean = append(clean, cleanRow)
	}
	return clean
}

// isNullWrapper reports whether v is a database/sql nullable wrapper holding NULL.
func isNullWrapper(v any) bool {
	rv, ok := nullableStruct(v)
	return ok && !rv.FieldByName("Valid").Bool()
}

// nullableStruct returns the struct behind v when it is shaped like a
// database/sql nullable wrapper (a struct with a bool Valid field).
func nullableStruct(v any) (reflect.Value, bool) {
	if v == nil {
		return reflect.Value{}, false
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Ptr { //nolint:govet // Keep the explicit kind check for readability.
		if rv.IsNil() {
			return reflect.Value{}, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	validField := rv.FieldByName("Valid")
	if !validField.IsValid() || validField.Kind() != reflect.Bool {
		return reflect.Value{}, false
	}
	return rv, true
}

// unwrap normalises database/sql nullable wrappers (sql.NullString, NullBool,
// NullInt64, NullInt32, NullFloat64, NullByte, NullTime, the generic sql.Null[T])
// down to their scalar payload before formatting.  Anything else is returned
// unchanged, except a nil pointer, which becomes nil.  Invalid wrappers
// collapse to "" so cells render empty rather than as the typed zero value.
func unwrap(v any) any {
	if v == nil {
		return nil
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return nil
	}
	rv, ok := nullableStruct(v)
	if !ok {
		return v
	}
	if !rv.FieldByName("Valid").Bool() {
		return ""
	}
	return firstNonValidField(rv)
}

// cellValue is unwrap for markdown output: nil (eg SQL NULL) renders as an
// empty cell rather than "<nil>".
func cellValue(v any) any {
	u := unwrap(v)
	if u == nil {
		return ""
	}
	return u
}

// firstNonValidField returns the first exported struct field whose name is not
// "Valid".  Split out of unwrap to keep gocognit complexity low.
func firstNonValidField(rv reflect.Value) any {
	for i := 0; i < rv.NumField(); i++ {
		if rv.Type().Field(i).Name != "Valid" {
			return rv.Field(i).Interface()
		}
	}
	return rv.Interface()
}

// RenderMessagesBlock renders engine-emitted per-statement messages (eg
// upstream provider diagnostics) as a labelled markdown block.  Empty input
// renders as "" so statements without messages produce unchanged output.
func RenderMessagesBlock(messages []string) string {
	if len(messages) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("**messages**\n")
	for _, m := range messages {
		sb.WriteString("\n- ")
		sb.WriteString(m)
	}
	return sb.String()
}

// RenderTableWithMessages renders rows exactly as RenderTable does, appending
// a labelled messages block when the statement produced engine messages.
func RenderTableWithMessages(rows []map[string]any, messages []string) string {
	base := RenderTable(rows)
	block := RenderMessagesBlock(messages)
	if block == "" {
		return base
	}
	return strings.TrimRight(base, "\n") + "\n\n" + block + "\n"
}

// RenderTable renders a uniform multi-row result set as a markdown table.
// Column order is stable: the union of keys across all rows, sorted alphabetically.
func RenderTable(rows []map[string]any) string {
	if len(rows) == 0 {
		return noResults
	}
	columns := unionColumns(rows)
	var sb strings.Builder
	sb.WriteString(headerRow(columns))
	sb.WriteString("\n")
	sb.WriteString(separatorRow(len(columns)))
	sb.WriteString("\n")
	for _, row := range rows {
		sb.WriteString(dataRow(columns, row))
		sb.WriteString("\n")
	}
	return sb.String()
}

// RenderKV renders sparse / single-record / mixed-shape results as labelled records.
func RenderKV(title string, records []map[string]any) string {
	var sb strings.Builder
	if title != "" {
		sb.WriteString("# ")
		sb.WriteString(title)
		sb.WriteString("\n\n")
	}
	if len(records) == 0 {
		sb.WriteString(noResults)
		return sb.String()
	}
	for i, rec := range records {
		sb.WriteString(fmt.Sprintf("## Record %d\n\n", i+1))
		keys := sortedKeys(rec)
		for _, k := range keys {
			sb.WriteString(fmt.Sprintf("%s: %v\n", k, cellValue(rec[k])))
		}
		if i < len(records)-1 {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

func unionColumns(rows []map[string]any) []string {
	seen := map[string]struct{}{}
	for _, r := range rows {
		for k := range r {
			seen[k] = struct{}{}
		}
	}
	cols := make([]string, 0, len(seen))
	for k := range seen {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	return cols
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func headerRow(columns []string) string {
	var sb strings.Builder
	for _, c := range columns {
		sb.WriteString(fmt.Sprintf("| %s ", c))
	}
	sb.WriteString("|")
	return sb.String()
}

func separatorRow(n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		sb.WriteString("|---")
	}
	sb.WriteString("|")
	return sb.String()
}

func dataRow(columns []string, row map[string]any) string {
	var sb strings.Builder
	for _, c := range columns {
		v, ok := row[c]
		if !ok {
			sb.WriteString("|  ")
			continue
		}
		sb.WriteString(fmt.Sprintf("| %v ", cellValue(v)))
	}
	sb.WriteString("|")
	return sb.String()
}
