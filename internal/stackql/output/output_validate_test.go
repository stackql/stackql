package output_test

import (
	"bytes"
	"testing"

	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/output"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

// ValidateFormat must accept exactly the formats the writers accept. The list
// comes from the package, so a format added to the writers is covered without
// a second list here, and one rejected at the command line fails this test.
func TestValidateFormatAcceptsEveryWritableFormat(t *testing.T) {
	formats := output.Formats()
	if len(formats) == 0 {
		t.Fatal("no output formats")
	}
	for _, format := range formats {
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
