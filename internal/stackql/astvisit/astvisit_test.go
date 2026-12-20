package astvisit_test

import (
	"reflect"
	"sort"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/astanalysis/annotatedast"
	"github.com/stackql/stackql/internal/stackql/astvisit"
)

// These tests run serially: the parameter visitor increments a package-level ordinal
// counter, so visiting from parallel tests is a data race under -race.

func annotate(t *testing.T, query string) (sqlparser.Statement, annotatedast.AnnotatedAst) {
	t.Helper()
	stmt, err := sqlparser.Parse(query)
	if err != nil {
		t.Fatalf("parse %q: %v", query, err)
	}
	aa, err := annotatedast.NewAnnotatedAst(nil, stmt)
	if err != nil {
		t.Fatalf("annotate %q: %v", query, err)
	}
	return stmt, aa
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestTableExtractAstVisitor(t *testing.T) {
	tests := []struct {
		name        string
		query       string
		wantTables  string
		wantCount   int
		wantAliases []string
	}{
		{
			name:        "single table without alias",
			query:       "select a from google.compute.instances where project = 'p'",
			wantTables:  `"google.compute.instances"`,
			wantCount:   1,
			wantAliases: []string{},
		},
		{
			name:        "single table with alias",
			query:       "select i.name from google.compute.instances i",
			wantTables:  `"google.compute.instances" as i`,
			wantCount:   1,
			wantAliases: []string{"i"},
		},
		{
			name:        "join of two aliased tables",
			query:       "select a.x, b.y from aws.ec2.volumes a inner join aws.ec2.instances b on a.id = b.id",
			wantTables:  `"aws.ec2.volumes" as a, "aws.ec2.instances" as b`,
			wantCount:   2,
			wantAliases: []string{"a", "b"},
		},
		{
			name:        "select without a table reads from dual",
			query:       "select 1",
			wantTables:  `"dual"`,
			wantCount:   1,
			wantAliases: []string{},
		},
		{
			name:        "derived table keeps its alias",
			query:       "select x.n from (select name as n from google.compute.disks where project = 'p') x",
			wantTables:  `(select name as n from "google.compute.disks" where project = 'p') as x`,
			wantCount:   1,
			wantAliases: []string{"x"},
		},
		{
			name:        "union collects the tables of each side",
			query:       "select a from google.compute.instances union select b from aws.ec2.volumes",
			wantTables:  `"google.compute.instances", "aws.ec2.volumes"`,
			wantCount:   2,
			wantAliases: []string{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stmt, aa := annotate(t, tc.query)
			v := astvisit.NewTableExtractAstVisitor(aa)
			if err := stmt.Accept(v); err != nil {
				t.Fatalf("visit failed: %v", err)
			}
			if got := len(v.GetTables()); got != tc.wantCount {
				t.Fatalf("table count: got %d, want %d", got, tc.wantCount)
			}
			if got := sqlparser.String(v.GetTables()); got != tc.wantTables {
				t.Fatalf("tables: got %s, want %s", got, tc.wantTables)
			}
			if got := sortedKeys(v.GetAliasMap()); !reflect.DeepEqual(got, tc.wantAliases) {
				t.Fatalf("aliases: got %v, want %v", got, tc.wantAliases)
			}
		})
	}
}

func TestExtractParamsFromWhereClause(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantParams []string
	}{
		{
			name:       "equality conditions joined with and",
			query:      "select a from google.compute.instances where project = 'p' and zone = 'z'",
			wantParams: []string{"project", "zone"},
		},
		{
			name:       "table alias qualifiers are kept",
			query:      "select i.name from google.compute.instances i where i.project = 'p' or i.zone = 'z'",
			wantParams: []string{"i.project", "i.zone"},
		},
		{
			name:       "only the where clause of a join is read",
			query:      "select a.x from aws.ec2.volumes a inner join aws.ec2.instances b on a.id = b.id where a.region = 'us-east-1'",
			wantParams: []string{"a.region"},
		},
		{
			name:       "in and like conditions",
			query:      "select a from google.compute.instances where project in ('p','q') and zone like 'us%'",
			wantParams: []string{"project", "zone"},
		},
		{
			name:       "constants only have no parameters",
			query:      "select 1 where 2 = 2",
			wantParams: []string{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stmt, aa := annotate(t, tc.query)
			sel, ok := stmt.(*sqlparser.Select)
			if !ok {
				t.Fatalf("expected a select, got %T", stmt)
			}
			params := astvisit.ExtractParamsFromWhereClause(aa, sel.Where)
			if got := sortedKeys(params.GetStringified()); !reflect.DeepEqual(got, tc.wantParams) {
				t.Fatalf("params: got %v, want %v", got, tc.wantParams)
			}
			stored, found := aa.GetWhereParamMapsEntry(sel.Where)
			if !found || stored == nil {
				t.Fatal("the extracted parameters should be recorded against the where clause")
			}
			if got := sortedKeys(stored.GetStringified()); !reflect.DeepEqual(got, tc.wantParams) {
				t.Fatalf("recorded params: got %v, want %v", got, tc.wantParams)
			}
		})
	}
}

func TestExtractParamsFromWhereClauseWithoutWhere(t *testing.T) {
	stmt, aa := annotate(t, "select a from google.compute.instances")
	sel, ok := stmt.(*sqlparser.Select)
	if !ok {
		t.Fatalf("expected a select, got %T", stmt)
	}
	params := astvisit.ExtractParamsFromWhereClause(aa, sel.Where)
	if params == nil {
		t.Fatal("expected an empty parameter map, not nil")
	}
	if got := len(params.GetStringified()); got != 0 {
		t.Fatalf("expected no parameters, got %d", got)
	}
	if got := len(params.GetAll()); got != 0 {
		t.Fatalf("expected no parameters, got %d", got)
	}
}

func TestParamAstVisitor(t *testing.T) {
	stmt, aa := annotate(t, "select a from google.compute.instances where project = 'p' and zone = 'z'")
	sel, ok := stmt.(*sqlparser.Select)
	if !ok {
		t.Fatalf("expected a select, got %T", stmt)
	}
	v := astvisit.NewParamAstVisitor(aa, "", false)
	if err := sel.Where.Expr.Accept(v); err != nil {
		t.Fatalf("visit failed: %v", err)
	}
	if got, want := sortedKeys(v.GetStringifiedParameters()), []string{"project", "zone"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("stringified params: got %v, want %v", got, want)
	}
	if got := len(v.GetParameters().GetAll()); got != 2 {
		t.Fatalf("parameter count: got %d, want 2", got)
	}
}

func TestTableAliasAstVisitor(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  map[string]string
	}{
		{
			name:  "each qualifier is paired with its aliased table",
			query: "select a.x, b.y from aws.ec2.volumes a inner join aws.ec2.instances b on a.id = b.id where a.region = 'us-east-1'",
			want: map[string]string{
				"a": `"aws.ec2.volumes" as a`,
				"b": `"aws.ec2.instances" as b`,
			},
		},
		{
			name:  "a qualifier used only in the where clause is paired too",
			query: "select name from google.compute.instances i where i.zone = 'z'",
			want:  map[string]string{"i": `"google.compute.instances" as i`},
		},
		{
			name:  "unqualified columns pair nothing",
			query: "select x from google.compute.instances where project = 'p'",
			want:  map[string]string{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stmt, aa := annotate(t, tc.query)
			tables := astvisit.NewTableExtractAstVisitor(aa)
			if err := stmt.Accept(tables); err != nil {
				t.Fatalf("table extraction failed: %v", err)
			}
			v := astvisit.NewTableAliasAstVisitor(aa, tables.GetTables())
			if err := stmt.Accept(v); err != nil {
				t.Fatalf("visit failed: %v", err)
			}
			got := make(map[string]string)
			for qualifier, tableExpr := range v.GetAliasedColumns() {
				got[qualifier.GetRawVal()] = sqlparser.String(tableExpr)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("aliased columns: got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPlaceholderParamAstVisitor(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{
			name:  "qualified where condition",
			query: "select a.x from aws.ec2.volumes a where a.region = 'us-east-1'",
			want:  []string{"a.region"},
		},
		{
			name:  "unqualified where condition",
			query: "select x from google.compute.instances where project = 'p'",
			want:  []string{"project"},
		},
		{
			name:  "no where clause",
			query: "select z.name from google.compute.instances i",
			want:  []string{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stmt, aa := annotate(t, tc.query)
			v := astvisit.NewPlaceholderParamAstVisitor(aa, "", false)
			if err := stmt.Accept(v); err != nil {
				t.Fatalf("visit failed: %v", err)
			}
			if got := sortedKeys(v.GetParameters().GetStringified()); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("placeholder params: got %v, want %v", got, tc.want)
			}
		})
	}
}
