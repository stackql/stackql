package psqlwire_test

import (
	"database/sql"
	"testing"

	"github.com/jackc/pgtype"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/psqlwire"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

const (
	oidBool    uint32 = 16
	oidInt4    uint32 = 23
	oidText    uint32 = 25
	oidFloat8  uint32 = 701
	oidNumeric uint32 = 1700
	oidUnknown uint32 = 4000000000

	textFormat = "TextFormat"
)

// testColumn is the smallest sqldata.ISQLColumn the encoder needs: a type and a format.
type testColumn struct {
	oid    uint32
	format string
}

func (c testColumn) GetTableId() int32      { return 0 } //nolint:revive,stylecheck // interface method name
func (c testColumn) GetName() string        { return "c" }
func (c testColumn) GetAttrNum() int16      { return 0 }
func (c testColumn) GetObjectID() uint32    { return c.oid }
func (c testColumn) GetWidth() int16        { return -1 }
func (c testColumn) GetTypeModifier() int32 { return -1 }
func (c testColumn) GetFormat() string      { return c.format }

var _ sqldata.ISQLColumn = testColumn{}

func extract(t *testing.T, oid uint32, format string, value interface{}) string {
	t.Helper()
	got, err := psqlwire.ExtractRowElement(testColumn{oid: oid, format: format}, value, pgtype.NewConnInfo())
	if err != nil {
		t.Fatalf("ExtractRowElement(oid %d, %v) failed: %v", oid, value, err)
	}
	return string(got)
}

func TestExtractRowElementText(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		oid   uint32
		value interface{}
		want  string
	}{
		{"text", oidText, "hello", "hello"},
		{"empty text", oidText, "", ""},
		{"int4", oidInt4, int32(42), "42"},
		{"negative int4", oidInt4, int32(-7), "-7"},
		{"bool true", oidBool, true, "t"},
		{"bool false", oidBool, false, "f"},
		{"float8", oidFloat8, 1.5, "1.5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := extract(t, tc.oid, textFormat, tc.value); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtractRowElementUnwrapsValuers(t *testing.T) {
	t.Parallel()
	if got := extract(t, oidText, textFormat, sql.NullString{String: "wrapped", Valid: true}); got != "wrapped" {
		t.Fatalf("valid NullString: got %q, want %q", got, "wrapped")
	}
	if got := extract(t, oidInt4, textFormat, sql.NullInt32{Int32: 9, Valid: true}); got != "9" {
		t.Fatalf("valid NullInt32: got %q, want %q", got, "9")
	}
}

func TestExtractRowElementNumeric(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value interface{}
		want  string
	}{
		{"integer bytes", []byte("12"), "12"},
		{"fraction bytes", []byte("3.25"), "3.25"},
		{"small fraction keeps leading zeros", []byte("0.005"), "0.005"},
		{"negative fraction", []byte("-2.5"), "-2.5"},
		{"trailing zeros stay", []byte("10"), "10"},
		{"json null bytes", []byte("null"), "null"},
		{"go float", 2.5, "2.5"},
		{"go int", int64(100), "100"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := extract(t, oidNumeric, textFormat, tc.value); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtractRowElementErrors(t *testing.T) {
	t.Parallel()
	ci := pgtype.NewConnInfo()
	t.Run("unknown type oid", func(t *testing.T) {
		t.Parallel()
		if _, err := psqlwire.ExtractRowElement(testColumn{oid: oidUnknown, format: textFormat}, "x", ci); err == nil {
			t.Fatal("expected an error for an unknown data type")
		}
	})
	t.Run("unknown format code", func(t *testing.T) {
		t.Parallel()
		if _, err := psqlwire.ExtractRowElement(testColumn{oid: oidText, format: "Weird"}, "x", ci); err == nil {
			t.Fatal("expected an error for an unknown format code")
		}
	})
	t.Run("value that does not fit the type", func(t *testing.T) {
		t.Parallel()
		if _, err := psqlwire.ExtractRowElement(testColumn{oid: oidInt4, format: textFormat}, "not a number", ci); err == nil {
			t.Fatal("expected an error converting text to int4")
		}
	})
}

func TestExtractRowElementBinaryFormat(t *testing.T) {
	t.Parallel()
	// An empty format name selects the binary encoding.
	got, err := psqlwire.ExtractRowElement(testColumn{oid: oidInt4, format: ""}, int32(258), pgtype.NewConnInfo())
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0, 0, 1, 2}
	if string(got) != string(want) {
		t.Fatalf("binary int4: got %v, want %v", got, want)
	}
}

func TestMakeWireServer(t *testing.T) {
	t.Parallel()
	t.Run("a plain config builds a server without listening", func(t *testing.T) {
		t.Parallel()
		srv, err := psqlwire.MakeWireServer(nil, dto.RuntimeCtx{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if srv == nil {
			t.Fatal("expected a server")
		}
	})
	t.Run("sundry config is read as yaml", func(t *testing.T) {
		t.Parallel()
		if _, err := psqlwire.MakeWireServer(nil, dto.RuntimeCtx{PGSrvRawSrvCfg: "key: value\n"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("invalid yaml sundry config is an error", func(t *testing.T) {
		t.Parallel()
		if _, err := psqlwire.MakeWireServer(nil, dto.RuntimeCtx{PGSrvRawSrvCfg: "key: [unclosed"}); err == nil {
			t.Fatal("expected a yaml error")
		}
	})
	t.Run("invalid tls json is an error", func(t *testing.T) {
		t.Parallel()
		if _, err := psqlwire.MakeWireServer(nil, dto.RuntimeCtx{PGSrvRawTLSCfg: "{not json"}); err == nil {
			t.Fatal("expected a json error")
		}
	})
	t.Run("an access config file is refused, as pgwire cannot verify callers", func(t *testing.T) {
		t.Parallel()
		if _, err := psqlwire.MakeWireServer(nil, dto.RuntimeCtx{AccessConfigFile: "access.yaml"}); err == nil {
			t.Fatal("expected the access config file to be refused")
		}
	})
}
