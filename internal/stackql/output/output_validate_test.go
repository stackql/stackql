package output_test

import (
	"bytes"
	"testing"

	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/output"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

// writableFormats are every format GetOutputWriter can produce.
var writableFormats = []string{ //nolint:gochecknoglobals // test fixture
	"json",
	"jsonl",
	"ndjson",
	"otel",
	"table",
	"csv",
	"text",
	"pptext",
}

// ValidateFormat must accept exactly the formats the writer accepts, so a
// format added to the writer without being added here fails the build's tests
// rather than being rejected at the command line.
func TestValidateFormatAcceptsEveryWritableFormat(t *testing.T) {
	for _, format := range writableFormats {
		if err := output.ValidateFormat(format); err != nil {
			t.Fatalf("ValidateFormat(%q) rejected a writable format: %v", format, err)
		}
		var buf, errBuf bytes.Buffer
		writer, err := output.GetOutputWriter(&buf, &errBuf, internaldto.OutputContext{
			RuntimeContext: dto.RuntimeCtx{OutputFormat: format, Delimiter: ","},
		})
		if err != nil {
			t.Fatalf("GetOutputWriter(%q) failed: %v", format, err)
		}
		if writer == nil {
			t.Fatalf("GetOutputWriter(%q) returned no writer", format)
		}
	}
}

func TestValidateFormatIsCaseInsensitive(t *testing.T) {
	for _, format := range []string{"JSON", "Csv", "Table"} {
		if err := output.ValidateFormat(format); err != nil {
			t.Fatalf("ValidateFormat(%q) rejected a case variant: %v", format, err)
		}
	}
}

func TestValidateFormatRejectsUnknownFormats(t *testing.T) {
	for _, format := range []string{"", "bogus", "jsonx", "yaml"} {
		err := output.ValidateFormat(format)
		if err == nil {
			t.Fatalf("ValidateFormat(%q) accepted an unknown format", format)
		}
	}
}

func TestValidateFormatMessageNamesTheFormats(t *testing.T) {
	err := output.ValidateFormat("bogus")
	if err == nil {
		t.Fatal("expected an error for an unknown format")
	}
	got := err.Error()
	want := "output format 'bogus' is not supported, must be (json | jsonl | table | csv | text | otel)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
