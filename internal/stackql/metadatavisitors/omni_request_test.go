package metadatavisitors_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stackql-labs/omnisdk/pkg/docparse/aot"
	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/metadatavisitors"
	"github.com/stackql/stackql/pkg/prettyprint"
)

// fakeParam is one declared input with its wire location and optional type.
type fakeParam struct {
	name     string
	required bool
	in       string
	typ      string
}

func (p fakeParam) Name() string   { return p.name }
func (p fakeParam) Required() bool { return p.required }
func (p fakeParam) In() string     { return p.in }
func (p fakeParam) List() bool     { return false }
func (p fakeParam) Type() string   { return p.typ }

// fakeMethod is a method signature that also carries request metadata.
type fakeMethod struct {
	params     []omnisdk.ParamSignature
	body       aot.Schema
	inputNames map[string]string
}

func (m fakeMethod) Method() string                             { return "post" }
func (m fakeMethod) Params() []omnisdk.ParamSignature           { return slices.Clone(m.params) }
func (m fakeMethod) Columns() []string                          { return nil }
func (m fakeMethod) ColumnTypes() map[string]omnisdk.ColumnType { return nil }
func (m fakeMethod) TakesBody() bool                            { return m.body != nil }
func (m fakeMethod) RequestBodySchema() aot.Schema              { return m.body }

func (m fakeMethod) InputName(name string) string {
	if mapped, ok := m.inputNames[name]; ok {
		return mapped
	}
	return name
}

// plainMethod is a method signature with no request metadata at all.
type plainMethod struct {
	params []omnisdk.ParamSignature
}

func (m plainMethod) Method() string                             { return "get" }
func (m plainMethod) Params() []omnisdk.ParamSignature           { return slices.Clone(m.params) }
func (m plainMethod) Columns() []string                          { return nil }
func (m plainMethod) ColumnTypes() map[string]omnisdk.ColumnType { return nil }
func (m plainMethod) TakesBody() bool                            { return false }

// fakeSchema carries the optional schema declarations a document may state.
type fakeSchema struct {
	properties map[string]aot.Schema
	required   []string
	items      aot.Schema
	array      bool
	typ        string
	readOnly   bool
}

func (s fakeSchema) Property(name string) (aot.Schema, bool) {
	property, ok := s.properties[name]
	return property, ok
}

func (s fakeSchema) Properties() []string {
	names := make([]string, 0, len(s.properties))
	for name := range s.properties {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (s fakeSchema) Items() (aot.Schema, bool) { return s.items, s.array }
func (s fakeSchema) WireName() string          { return "" }

func (s fakeSchema) RequiredProperties() []string { return s.required }
func (s fakeSchema) ReadOnly() bool               { return s.readOnly }
func (s fakeSchema) Type() string                 { return s.typ }
func (s fakeSchema) Format() string               { return "" }

func newPrinter() *prettyprint.PrettyPrinter {
	return prettyprint.NewPrettyPrinter(prettyprint.NewPrettyPrintContext(false, 2, 0, "'", logrus.New()))
}

func columnNames(names ...string) sqlparser.Columns {
	columns := make(sqlparser.Columns, 0, len(names))
	for _, name := range names {
		columns = append(columns, sqlparser.NewColIdent(name))
	}
	return columns
}

func TestToOmniInsertStatementSkipsBodyAndOptionalParameters(t *testing.T) {
	method := plainMethod{params: []omnisdk.ParamSignature{
		fakeParam{name: "filter", in: aot.InQuery},
		fakeParam{name: "id", required: true, in: aot.InPath, typ: "string"},
		fakeParam{name: "limit", required: true, in: aot.InQuery, typ: "integer"},
		fakeParam{name: "payload", required: true, in: aot.InBody},
	}}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, false, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	want := "<<<jsonnet\n{\n id: << id >>,\n limit: << limit >>\n}\n>>>\nINSERT INTO %s(\nid,\nlimit\n)\nSELECT\n'{{ .id }}',\n {{ .limit }}\n;\n"
	if got != want {
		t.Fatalf("statement = %q, want %q", got, want)
	}
}

func TestToOmniInsertStatementExtendedIncludesOptionalParameters(t *testing.T) {
	method := plainMethod{params: []omnisdk.ParamSignature{
		fakeParam{name: "filter", in: aot.InQuery, typ: "string"},
		fakeParam{name: "id", required: true, in: aot.InPath, typ: "string"},
	}}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, true, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "filter,\nid") {
		t.Fatalf("extended statement should include the optional parameter, got %q", got)
	}
	if !strings.Contains(got, "'{{ .filter }}'") {
		t.Fatalf("string parameter should be delimited, got %q", got)
	}
}

func TestToOmniInsertStatementRequiredOnlyExcludesOptionalParameters(t *testing.T) {
	method := plainMethod{params: []omnisdk.ParamSignature{
		fakeParam{name: "filter", in: aot.InQuery},
		fakeParam{name: "id", required: true, in: aot.InPath},
	}}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, true, true, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "filter") {
		t.Fatalf("required-only statement should exclude the optional parameter, got %q", got)
	}
}

func TestToOmniInsertStatementUsesDeclaredInputNames(t *testing.T) {
	method := fakeMethod{
		params:     []omnisdk.ParamSignature{fakeParam{name: "widget", required: true, in: aot.InPath}},
		inputNames: map[string]string{"widget": "widget_id"},
	}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, false, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "widget_id") || strings.Contains(got, "widget,") {
		t.Fatalf("statement should use the declared input name, got %q", got)
	}
}

func TestToOmniInsertStatementColumnsSelectSubset(t *testing.T) {
	method := plainMethod{params: []omnisdk.ParamSignature{
		fakeParam{name: "filter", in: aot.InQuery},
		fakeParam{name: "id", required: true, in: aot.InPath},
	}}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(columnNames("id"), method, false, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "id") || strings.Contains(got, "filter") {
		t.Fatalf("statement should honour the selected columns, got %q", got)
	}
}

func TestToOmniInsertStatementColumnsMissingReturnsError(t *testing.T) {
	method := plainMethod{params: []omnisdk.ParamSignature{
		fakeParam{name: "id", required: true, in: aot.InPath},
	}}
	printer := newPrinter()
	_, err := metadatavisitors.ToOmniInsertStatement(columnNames("id", "nope", "alsonope"), method, false, false, printer, printer)
	if err == nil {
		t.Fatal("expected an error for unproducible columns")
	}
	if !strings.Contains(err.Error(), "cannot find the following columns: nope, alsonope") {
		t.Fatalf("unexpected error %q", err.Error())
	}
}

func TestToOmniInsertStatementColumnSelectedButUnavailable(t *testing.T) {
	method := plainMethod{params: []omnisdk.ParamSignature{
		fakeParam{name: "payload", required: true, in: aot.InBody},
	}}
	printer := newPrinter()
	_, err := metadatavisitors.ToOmniInsertStatement(columnNames("payload"), method, false, false, printer, printer)
	if err == nil {
		t.Fatal("expected an error for a body parameter selected as a column")
	}
	if !strings.Contains(err.Error(), "cannot find the following columns: payload") {
		t.Fatalf("unexpected error %q", err.Error())
	}
}

func TestToOmniInsertStatementBodyRequiredOnly(t *testing.T) {
	body := fakeSchema{
		properties: map[string]aot.Schema{
			"name":      fakeSchema{typ: "string"},
			"optional":  fakeSchema{typ: "string"},
			"read_only": fakeSchema{typ: "string", readOnly: true},
		},
		required: []string{"name"},
	}
	method := fakeMethod{body: body}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, false, true, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "INSERT INTO %s(\ndata__name\n)") {
		t.Fatalf("required body property should be included, got %q", got)
	}
	if strings.Contains(got, "data__optional") {
		t.Fatalf("optional body property should be excluded, got %q", got)
	}
	if strings.Contains(got, "data__read_only") {
		t.Fatalf("read-only body property should be excluded, got %q", got)
	}
}

// A required property wins over its read-only marker: the document says the
// caller must supply it, so dropping it would produce an unsatisfiable request.
func TestToOmniInsertStatementBodyRequiredReadOnlyIsIncluded(t *testing.T) {
	body := fakeSchema{
		properties: map[string]aot.Schema{
			"read_only": fakeSchema{typ: "string", readOnly: true},
		},
		required: []string{"read_only"},
	}
	method := fakeMethod{body: body}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, false, true, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "data__read_only") {
		t.Fatalf("required read-only body property should be included, got %q", got)
	}
}

func TestToOmniInsertStatementBodyExtendedIncludesOptional(t *testing.T) {
	body := fakeSchema{
		properties: map[string]aot.Schema{
			"name":     fakeSchema{typ: "string"},
			"optional": fakeSchema{typ: "string"},
		},
	}
	method := fakeMethod{body: body}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, true, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "data__optional") {
		t.Fatalf("extended statement should include the optional body property, got %q", got)
	}
}

func TestToOmniInsertStatementBodyArray(t *testing.T) {
	body := fakeSchema{
		properties: map[string]aot.Schema{
			"tags": fakeSchema{array: true, items: fakeSchema{typ: "string"}},
		},
	}
	method := fakeMethod{body: body}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, true, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "data__tags[0]") {
		t.Fatalf("array body property should be templated per element, got %q", got)
	}
}

func TestToOmniInsertStatementBodyNestedPropertiesAreBounded(t *testing.T) {
	body := fakeSchema{
		properties: map[string]aot.Schema{
			"settings": fakeSchema{properties: map[string]aot.Schema{
				"mode": fakeSchema{typ: "string"},
				"nested": fakeSchema{properties: map[string]aot.Schema{
					"deep": fakeSchema{typ: "string"},
				}},
			}},
		},
	}
	method := fakeMethod{body: body}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(nil, method, true, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "data__settings.mode") {
		t.Fatalf("nested body property should be templated, got %q", got)
	}
	if !strings.Contains(got, "{{ .data__settings.nested }}") {
		t.Fatalf("properties beyond the depth limit should collapse to a variable, got %q", got)
	}
	if strings.Contains(got, "deep") {
		t.Fatalf("properties beyond the depth limit should not be expanded, got %q", got)
	}
}

func TestToOmniInsertStatementBodyColumnsSelectSubset(t *testing.T) {
	body := fakeSchema{
		properties: map[string]aot.Schema{
			"name":   fakeSchema{typ: "string"},
			"region": fakeSchema{typ: "string"},
		},
	}
	method := fakeMethod{body: body}
	printer := newPrinter()
	got, err := metadatavisitors.ToOmniInsertStatement(columnNames("data__region"), method, true, false, printer, printer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "data__region") || strings.Contains(got, "data__name") {
		t.Fatalf("statement should honour the selected body columns, got %q", got)
	}
}
