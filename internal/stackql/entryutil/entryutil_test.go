package entryutil //nolint:testpackage // Exercises the private initSQLDataSources helper.

import (
	"path/filepath"
	"testing"

	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

func TestPreprocessInline(t *testing.T) {
	tests := []struct {
		name    string
		ctx     dto.RuntimeCtx
		input   string
		want    string
		wantErr bool
	}{
		{name: "empty input", input: "", want: ""},
		{name: "plain SQL passthrough", input: "SELECT 1;", want: "SELECT 1;"},
		{
			name:  "multiline SQL passthrough",
			input: "SELECT a\nFROM t\nWHERE b = 'x';\n",
			want:  "SELECT a\nFROM t\nWHERE b = 'x';\n",
		},
		{
			name:    "missing template context file",
			ctx:     dto.RuntimeCtx{TemplateCtxFilePath: filepath.Join(t.TempDir(), "absent.jsonnet")},
			input:   "SELECT 1;",
			want:    "SELECT 1;",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := PreprocessInline(tt.ctx, tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("PreprocessInline() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("PreprocessInline() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInitSQLDataSourcesEmpty(t *testing.T) {
	for _, in := range []map[string]*dto.AuthCtx{nil, {}} {
		got, err := initSQLDataSources(in)
		if err != nil {
			t.Fatalf("initSQLDataSources() unexpected error: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("initSQLDataSources() = %v, want empty non-nil map", got)
		}
	}
}
