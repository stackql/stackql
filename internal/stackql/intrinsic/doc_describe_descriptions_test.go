package intrinsic

import (
	"maps"
	"testing"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
)

type testField struct {
	name, typ, desc string
	props           []omnisdk.FieldSchema
}

func (f testField) Name() string                       { return f.name }
func (f testField) WireName() string                   { return f.name }
func (f testField) Type() string                       { return f.typ }
func (f testField) Format() string                     { return "" }
func (f testField) Required() bool                     { return false }
func (f testField) Description() string                { return f.desc }
func (f testField) Enum() []string                     { return nil }
func (f testField) Properties() []omnisdk.FieldSchema  { return f.props }
func (f testField) Items() (omnisdk.FieldSchema, bool) { return nil, false }

// testSignature is a SchemaMethodSignature: response row schema available.
type testSignature struct {
	columns []string
	types   map[string]omnisdk.ColumnType
	row     omnisdk.FieldSchema
	hasRow  bool
}

func (s testSignature) Method() string                             { return "select" }
func (s testSignature) Params() []omnisdk.ParamSignature           { return nil }
func (s testSignature) Columns() []string                          { return s.columns }
func (s testSignature) ColumnTypes() map[string]omnisdk.ColumnType { return s.types }
func (s testSignature) TakesBody() bool                            { return false }
func (s testSignature) BodySchema() (omnisdk.FieldSchema, bool)    { return nil, false }
func (s testSignature) RowSchema() (omnisdk.FieldSchema, bool)     { return s.row, s.hasRow }

// plainSignature is a MethodSignature alone: no row schema to read.
type plainSignature struct {
	columns []string
	types   map[string]omnisdk.ColumnType
}

func (s plainSignature) Method() string                             { return "select" }
func (s plainSignature) Params() []omnisdk.ParamSignature           { return nil }
func (s plainSignature) Columns() []string                          { return s.columns }
func (s plainSignature) ColumnTypes() map[string]omnisdk.ColumnType { return s.types }
func (s plainSignature) TakesBody() bool                            { return false }

// DESCRIBE EXTENDED lists the description the response schema carries for
// each column, matched to the column by position (#993).
func TestDescribeColumnsCarriesDescriptions(t *testing.T) {
	sig := testSignature{
		columns: []string{"regions_with_capacity_available", "id"},
		types: map[string]omnisdk.ColumnType{
			"regions_with_capacity_available": {Type: "array"},
			"id":                              {Type: "string"},
		},
		row: testField{props: []omnisdk.FieldSchema{
			testField{name: "RegionsWithCapacityAvailable", typ: "array", desc: "The regions in which this instance type has capacity."},
			testField{name: "id", typ: "string", desc: "Unique function id"},
		}},
		hasRow: true,
	}
	got := map[string]string{}
	types := map[string]string{}
	for _, col := range describeColumns(sig) {
		got[col.name] = col.description
		types[col.name] = col.dataType
	}
	if want := map[string]string{
		"regions_with_capacity_available": "The regions in which this instance type has capacity.",
		"id":                              "Unique function id",
	}; !maps.Equal(got, want) {
		t.Errorf("descriptions: %v, want %v", got, want)
	}
	if want := map[string]string{"regions_with_capacity_available": "array", "id": "string"}; !maps.Equal(types, want) {
		t.Errorf("types: %v, want %v", types, want)
	}
}

func TestDescribeColumnsWithoutRowSchema(t *testing.T) {
	sig := plainSignature{
		columns: []string{"id"},
		types:   map[string]omnisdk.ColumnType{"id": {Type: "string"}},
	}
	cols := describeColumns(sig)
	if len(cols) != 1 || cols[0].name != "id" || cols[0].description != "" || cols[0].dataType != "string" {
		t.Errorf("columns: %+v", cols)
	}
	// a row schema that isn't available leaves the descriptions empty too
	cols = describeColumns(testSignature{columns: []string{"id"}, types: sig.types})
	if len(cols) != 1 || cols[0].description != "" {
		t.Errorf("columns without row schema: %+v", cols)
	}
}
