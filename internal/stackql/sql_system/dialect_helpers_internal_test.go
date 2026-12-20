package sql_system

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stackql/stackql/internal/stackql/constants"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/typing"
)

// The dialect helpers below build SQL text and map types without touching the database,
// so they are tested on bare system values.

func mustTypingConfig(t *testing.T, dialect string) typing.Config {
	t.Helper()
	cfg, err := typing.NewTypingConfig(dialect)
	if err != nil {
		t.Fatalf("NewTypingConfig(%q): %v", dialect, err)
	}
	return cfg
}

//nolint:gocognit // flat list of independent dialect checks
func TestPostgresSystemDialectHelpers(t *testing.T) {
	sys := &postgresSystem{
		tableSchema:     "analytics",
		exportNamespace: "export",
		typeCfg:         mustTypingConfig(t, constants.SQLDialectPostgres),
	}

	if got := sys.GetName(); got != constants.SQLDialectPostgres {
		t.Errorf("GetName() = %q, want %q", got, constants.SQLDialectPostgres)
	}
	if got := sys.GetOperatorOr(); got != "OR" {
		t.Errorf("GetOperatorOr() = %q, want OR", got)
	}
	if got := sys.GetOperatorStringConcat(); got != "||" {
		t.Errorf("GetOperatorStringConcat() = %q, want ||", got)
	}
	if got := sys.DelimitGroupByColumn("region"); got != `"region"` {
		t.Errorf("DelimitGroupByColumn() = %q", got)
	}
	if got := sys.DelimitOrderByColumn("region"); got != `"region"` {
		t.Errorf("DelimitOrderByColumn() = %q", got)
	}

	t.Run("fully qualified table name uses the table schema", func(t *testing.T) {
		got, err := sys.GetFullyQualifiedTableName("instances")
		if err != nil {
			t.Fatal(err)
		}
		if want := `"analytics"."instances"`; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("relation names are prefixed with the export namespace", func(t *testing.T) {
		if got, want := sys.GetFullyQualifiedRelationName("t1"), "export.t1"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("exported relations are recognised by prefix", func(t *testing.T) {
		if !sys.IsRelationExported("export.t1") {
			t.Error("export.t1 should be exported")
		}
		if sys.IsRelationExported("other.t1") {
			t.Error("other.t1 should not be exported")
		}
	})

	t.Run("delimiting a relation name quotes each part", func(t *testing.T) {
		if got, want := sys.DelimitFullyQualifiedRelationName("export.t1"), `"export"."t1"`; got != want {
			t.Errorf("exported: got %q, want %q", got, want)
		}
		if got, want := sys.DelimitFullyQualifiedRelationName("plain"), `"plain"`; got != want {
			t.Errorf("plain: got %q, want %q", got, want)
		}
		if got, want := sys.DelimitFullyQualifiedRelationName(`we"ird`), `"we""ird"`; got != want {
			t.Errorf("embedded quote: got %q, want %q", got, want)
		}
	})

	t.Run("query strings swap backticks for double quotes", func(t *testing.T) {
		got, err := sys.SanitizeQueryString("select `a` from `t`")
		if err != nil {
			t.Fatal(err)
		}
		if want := `select "a" from "t"`; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("where strings also translate the or and concat operators", func(t *testing.T) {
		got, err := sys.SanitizeWhereQueryString("`a` = 1 || `b` = 2")
		if err != nil {
			t.Fatal(err)
		}
		if want := `"a" = 1 OR "b" = 2`; got != want {
			t.Errorf("or: got %q, want %q", got, want)
		}
		got, err = sys.SanitizeWhereQueryString("`a` | `b`")
		if err != nil {
			t.Fatal(err)
		}
		if want := `"a" || "b"`; got != want {
			t.Errorf("concat: got %q, want %q", got, want)
		}
	})

	t.Run("types come from the postgres typing config", func(t *testing.T) {
		if got, want := sys.GetRelationalType("int"), "bigint"; got != want {
			t.Errorf("GetRelationalType(int) = %q, want %q", got, want)
		}
		if got := sys.GetGolangKind("boolean"); got != reflect.Bool {
			t.Errorf("GetGolangKind(boolean) = %v, want bool", got)
		}
		if sys.GetGolangValue("string") == nil {
			t.Error("GetGolangValue(string) should not be nil")
		}
	})
}

func TestPostgresSystemWithoutExportNamespace(t *testing.T) {
	sys := &postgresSystem{}
	if got := sys.GetFullyQualifiedRelationName("t1"); got != "t1" {
		t.Errorf("GetFullyQualifiedRelationName() = %q, want t1", got)
	}
	if sys.IsRelationExported("anything") {
		t.Error("nothing is exported without an export namespace")
	}
	if got, want := sys.DelimitFullyQualifiedRelationName("t1"), `"t1"`; got != want {
		t.Errorf("DelimitFullyQualifiedRelationName() = %q, want %q", got, want)
	}
}

//nolint:gocognit // flat list of independent dialect checks
func TestSQLiteSystemDialectHelpers(t *testing.T) {
	sys := &sqLiteSystem{
		exportNamespace: "export",
		typeCfg:         mustTypingConfig(t, constants.SQLDialectSQLite3),
	}

	if got := sys.GetName(); got != constants.SQLDialectSQLite3 {
		t.Errorf("GetName() = %q, want %q", got, constants.SQLDialectSQLite3)
	}
	if got := sys.GetOperatorOr(); got != "||" {
		t.Errorf("GetOperatorOr() = %q, want ||", got)
	}
	if got := sys.GetOperatorStringConcat(); got != "|" {
		t.Errorf("GetOperatorStringConcat() = %q, want |", got)
	}
	if got := sys.DelimitGroupByColumn("region"); got != "region" {
		t.Errorf("DelimitGroupByColumn() = %q, want region", got)
	}
	if got := sys.DelimitOrderByColumn("region"); got != "region" {
		t.Errorf("DelimitOrderByColumn() = %q, want region", got)
	}

	t.Run("fully qualified table name is just quoted", func(t *testing.T) {
		got, err := sys.GetFullyQualifiedTableName("instances")
		if err != nil {
			t.Fatal(err)
		}
		if want := `"instances"`; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("relation names drop quotes and take the export namespace", func(t *testing.T) {
		if got, want := sys.GetFullyQualifiedRelationName(`"t1"`), "export.t1"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("exported relations are recognised by prefix", func(t *testing.T) {
		if !sys.IsRelationExported("export.t1") {
			t.Error("export.t1 should be exported")
		}
		if sys.IsRelationExported("other.t1") {
			t.Error("other.t1 should not be exported")
		}
	})

	t.Run("a relation name is quoted whole", func(t *testing.T) {
		if got, want := sys.DelimitFullyQualifiedRelationName("export.t1"), `"export.t1"`; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("query strings pass through unchanged", func(t *testing.T) {
		const q = "select `a` from t where a = 1 || 2"
		if got, err := sys.SanitizeQueryString(q); err != nil || got != q {
			t.Errorf("SanitizeQueryString() = %q, %v", got, err)
		}
		if got, err := sys.SanitizeWhereQueryString(q); err != nil || got != q {
			t.Errorf("SanitizeWhereQueryString() = %q, %v", got, err)
		}
	})

	t.Run("types come from the sqlite typing config", func(t *testing.T) {
		if got, want := sys.GetRelationalType("int"), "integer"; got != want {
			t.Errorf("GetRelationalType(int) = %q, want %q", got, want)
		}
		if got := sys.GetGolangKind("int"); got != reflect.Int {
			t.Errorf("GetGolangKind(int) = %v, want int", got)
		}
	})
}

func TestNewSQLSystemRejectsAnUnknownDialect(t *testing.T) {
	_, err := NewSQLSystem(nil, "", dto.SQLBackendCfg{SQLSystem: "oracle"}, nil, nil, "")
	if err == nil {
		t.Fatal("expected an error for an unsupported dialect")
	}
	if !strings.Contains(err.Error(), "oracle") {
		t.Errorf("the error should name the dialect, got: %v", err)
	}
}

func TestGetNodeFormatterPicksADialectFormatter(t *testing.T) {
	pointer := func(dialect string) uintptr {
		f := getNodeFormatter(dialect)
		if f == nil {
			t.Fatalf("getNodeFormatter(%q) returned nil", dialect)
		}
		return reflect.ValueOf(f).Pointer()
	}
	pg, lite, other := pointer(constants.SQLDialectPostgres), pointer(constants.SQLDialectSQLite3), pointer("snowflake")
	if pg == lite || pg == other || lite == other {
		t.Errorf("each dialect should get its own formatter: postgres=%x sqlite=%x default=%x", pg, lite, other)
	}
}
