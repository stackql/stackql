package preprocessor_test

import (
	"io"
	"strings"
	"testing"

	"github.com/stackql/stackql/pkg/preprocessor"
)

func prepareAndRender(t *testing.T, input string, varList []string) (string, error) {
	t.Helper()
	pp := preprocessor.NewPreprocessor(preprocessor.TripleLessThanToken, preprocessor.TripleGreaterThanToken)
	prepared, err := pp.Prepare(strings.NewReader(input), "test.iql", varList)
	if err != nil {
		return "", err
	}
	rendered, err := pp.Render(prepared)
	if err != nil {
		return "", err
	}
	body, err := io.ReadAll(rendered)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func TestPrepareAndRender(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		varList  []string
		expected string
	}{
		{
			name:     "no declaration block",
			input:    "SELECT 'plain';",
			expected: "SELECT 'plain';",
		},
		{
			name:     "single json block",
			input:    "<<<json {\"name\": \"ali\"}>>>\nSELECT '{{ .name }}';",
			expected: "\nSELECT 'ali';",
		},
		{
			name:     "single jsonnet block",
			input:    "<<<jsonnet local name = 'ali'; {\"name\": name}>>>\nSELECT '{{ .name }}';",
			expected: "\nSELECT 'ali';",
		},
		{
			name: "two json blocks are merged",
			input: "<<<json {\"first\": \"alpha\"}>>>\n" +
				"<<<json {\"second\": \"beta\"}>>>\n" +
				"SELECT '{{ .first }}-{{ .second }}';",
			expected: "\n\nSELECT 'alpha-beta';",
		},
		{
			name: "adjacent json blocks are merged",
			input: "<<<json {\"first\": \"alpha\"}>>>" +
				"<<<json {\"second\": \"beta\"}>>>\n" +
				"SELECT '{{ .first }}-{{ .second }}';",
			expected: "\nSELECT 'alpha-beta';",
		},
		{
			name: "json and jsonnet blocks are merged",
			input: "<<<json {\"first\": \"alpha\"}>>>\n" +
				"<<<jsonnet local second = 'beta'; {\"second\": second}>>>\n" +
				"SELECT '{{ .first }}-{{ .second }}';",
			expected: "\n\nSELECT 'alpha-beta';",
		},
		{
			name:     "later block wins on a duplicate key",
			input:    "<<<json {\"name\": \"first\"}>>><<<json {\"name\": \"second\"}>>>\nSELECT '{{ .name }}';",
			expected: "\nSELECT 'second';",
		},
		{
			name:     "text around and between blocks is preserved",
			input:    "A\n<<<json {\"a\": \"1\"}>>>\nB\n<<<json {\"b\": \"2\"}>>>\nC",
			expected: "A\n\nB\n\nC",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual, err := prepareAndRender(t, tc.input, tc.varList)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if actual != tc.expected {
				t.Fatalf("expected %q, got %q", tc.expected, actual)
			}
		})
	}
}

func TestPrepareErrors(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		varList  []string
		expected string
	}{
		{
			name:     "empty declaration block",
			input:    "<<<>>>\nSELECT 1;",
			expected: "declaration block empty, cannot preprocess input",
		},
		{
			name:     "empty declaration block inside a payload",
			input:    "A<<<>>>B",
			expected: "declaration block empty, cannot preprocess input",
		},
		{
			name:     "end token before any start token",
			input:    ">>>\n<<<json {\"name\": \"ali\"}>>>\nSELECT 1;",
			expected: "declaration block delimiters improperly placed",
		},
		{
			name:     "end token between blocks",
			input:    "<<<json {\"first\": \"alpha\"}>>>\n>>>\n<<<json {\"second\": \"beta\"}>>>\nSELECT 1;",
			expected: "declaration block delimiters improperly placed",
		},
		{
			name:     "unclosed declaration block",
			input:    "<<<json {\"name\": \"ali\"}\nSELECT 1;",
			expected: "declaration block unclosed, cannot preprocess input",
		},
		{
			name:     "disallowed declaration block type",
			input:    "<<<yaml a: 1>>>\nSELECT 1;",
			expected: "disallowed preprocessor block type 'yaml'",
		},
		{
			name:     "malformed jsonnet variable declaration",
			input:    "<<<jsonnet {\"name\": \"ali\"}>>>\nSELECT 1;",
			varList:  []string{"name"},
			expected: "invalid variable declaration 'name'",
		},
		{
			name:     "empty jsonnet variable declaration",
			input:    "<<<jsonnet {\"name\": \"ali\"}>>>\nSELECT 1;",
			varList:  []string{""},
			expected: "invalid empty variable declaration",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := prepareAndRender(t, tc.input, tc.varList)
			if err == nil {
				t.Fatalf("expected an error containing %q, got nil", tc.expected)
			}
			if !strings.Contains(err.Error(), tc.expected) {
				t.Fatalf("expected an error containing %q, got %q", tc.expected, err.Error())
			}
		})
	}
}

func TestPrepareInvalidJSON(t *testing.T) {
	_, err := prepareAndRender(t, "<<<json not json>>>\nSELECT 1;", nil)
	if err == nil {
		t.Fatal("expected an error for a malformed json declaration block, got nil")
	}
}

func TestPrepareExternal(t *testing.T) {
	pp := preprocessor.NewPreprocessor(preprocessor.TripleLessThanToken, preprocessor.TripleGreaterThanToken)
	err := pp.PrepareExternal(preprocessor.JSONBlockType, strings.NewReader("{\"name\": \"ali\"}"), "vars.json", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rendered, err := pp.Render(strings.NewReader("SELECT '{{ .name }}';"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	body, err := io.ReadAll(rendered)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if actual := string(body); actual != "SELECT 'ali';" {
		t.Fatalf("expected %q, got %q", "SELECT 'ali';", actual)
	}
}

func TestPrepareExternalRejectsUnsupportedType(t *testing.T) {
	pp := preprocessor.NewPreprocessor(preprocessor.TripleLessThanToken, preprocessor.TripleGreaterThanToken)
	err := pp.PrepareExternal("yaml", strings.NewReader("name: ali"), "vars.yaml", nil)
	if err == nil {
		t.Fatal("expected an error for an unsupported declaration block type, got nil")
	}
	if !strings.Contains(err.Error(), "disallowed preprocessor block type 'yaml'") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRenderRejectsMalformedTemplate(t *testing.T) {
	pp := preprocessor.NewPreprocessor(preprocessor.TripleLessThanToken, preprocessor.TripleGreaterThanToken)
	if _, err := pp.Render(strings.NewReader("SELECT '{{ .name ';")); err == nil {
		t.Fatal("expected an error for a malformed template, got nil")
	}
}

func TestNewPreprocessorDefaultsDelimiters(t *testing.T) {
	pp := preprocessor.NewPreprocessor("", "")
	rendered, err := pp.Prepare(strings.NewReader("<<<json {\"name\": \"ali\"}>>>\nSELECT '{{ .name }}';"), "test.iql", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	body, err := pp.Render(rendered)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	renderedBody, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if actual := string(renderedBody); actual != "\nSELECT 'ali';" {
		t.Fatalf("expected %q, got %q", "\nSELECT 'ali';", actual)
	}
}
