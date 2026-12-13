package responsehandler_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stackql/psql-wire/pkg/sqldata"

	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	. "github.com/stackql/stackql/internal/stackql/responsehandler"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

// stubHandlerCtx implements only the handler.HandlerContext methods used by HandleResponse.
type stubHandlerCtx struct {
	handler.HandlerContext
	outputFormat      string
	errorPresentation string
	out               bytes.Buffer
	errOut            bytes.Buffer
}

func (s *stubHandlerCtx) GetOutfile() io.Writer    { return &s.out }
func (s *stubHandlerCtx) GetOutErrFile() io.Writer { return &s.errOut }
func (s *stubHandlerCtx) GetRawQuery() string      { return "select 1;" }
func (s *stubHandlerCtx) GetQueryStartTime() time.Time {
	return time.Time{}
}
func (s *stubHandlerCtx) GetErrorPresentation() string {
	return s.errorPresentation
}
func (s *stubHandlerCtx) GetRuntimeContext() dto.RuntimeCtx {
	return dto.RuntimeCtx{OutputFormat: s.outputFormat}
}

// stubStream returns its results one per read, then readErr.
type stubStream struct {
	results []sqldata.ISQLResult
	readErr error
}

func (s *stubStream) GetColumns() []sqldata.ISQLColumn { return nil }
func (s *stubStream) Write(sqldata.ISQLResult) error   { return nil }
func (s *stubStream) Close() error                     { return nil }
func (s *stubStream) Read() (sqldata.ISQLResult, error) {
	if len(s.results) == 0 {
		return nil, s.readErr
	}
	next := s.results[0]
	s.results = s.results[1:]
	return next, nil
}

// stubResult is a single result holding pre-built rows.
type stubResult struct {
	sqldata.ISQLResult
	rows []map[string]interface{}
}

func (r *stubResult) ToArr() []map[string]interface{} { return r.rows }

type stubHTTPStatusError struct {
	status int
	body   string
}

func (e stubHTTPStatusError) Error() string        { return "upstream request failed" }
func (e stubHTTPStatusError) StatusCode() int      { return e.status }
func (e stubHTTPStatusError) ResponseBody() string { return e.body }
func (e stubHTTPStatusError) RequestURL() string   { return "https://example.com/resource" }

type stubAuthenticationError struct{ stubHTTPStatusError }

func (stubAuthenticationError) AuthenticationFailure() bool { return true }

type stubUnsupportedProgramError struct{}

func (stubUnsupportedProgramError) Error() string       { return "no evaluator for unknown_v1" }
func (stubUnsupportedProgramError) ProgramType() string { return "unknown_v1" }

func rowsStream(rows ...map[string]interface{}) sqldata.ISQLResultStream {
	return &stubStream{
		results: []sqldata.ISQLResult{&stubResult{rows: rows}},
		readErr: io.EOF,
	}
}

func TestHandleResponseWritesMessagesToErrorStream(t *testing.T) {
	ctx := &stubHandlerCtx{outputFormat: "json"}
	response := internaldto.NewNopEmptyExecutorOutput([]string{"first message", "second message"})
	if err := HandleResponse(ctx, response); err != nil {
		t.Fatalf("HandleResponse() error = %v, want nil", err)
	}
	if got, want := ctx.errOut.String(), "first message\nsecond message\n"; got != want {
		t.Errorf("error stream = %q, want %q", got, want)
	}
	if ctx.out.Len() != 0 {
		t.Errorf("output stream = %q, want empty", ctx.out.String())
	}
}

func TestHandleResponseWithoutResultOrError(t *testing.T) {
	ctx := &stubHandlerCtx{outputFormat: "json"}
	if err := HandleResponse(ctx, internaldto.NewEmptyExecutorOutput()); err != nil {
		t.Fatalf("HandleResponse() error = %v, want nil", err)
	}
	if ctx.out.Len() != 0 || ctx.errOut.Len() != 0 {
		t.Errorf("unexpected output: out=%q err=%q", ctx.out.String(), ctx.errOut.String())
	}
}

func TestHandleResponseWritesResult(t *testing.T) {
	ctx := &stubHandlerCtx{outputFormat: "json"}
	response := internaldto.NewExecutorOutput(
		rowsStream(map[string]interface{}{"name": "a"}, map[string]interface{}{"name": "b"}),
		nil, nil, nil, nil)
	if err := HandleResponse(ctx, response); err != nil {
		t.Fatalf("HandleResponse() error = %v, want nil", err)
	}
	if got, want := ctx.out.String(), `[{"name":"a"},{"name":"b"}]`; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
	if ctx.errOut.Len() != 0 {
		t.Errorf("error stream = %q, want empty", ctx.errOut.String())
	}
}

func TestHandleResponseUnknownOutputFormatWithResult(t *testing.T) {
	ctx := &stubHandlerCtx{outputFormat: "unknown-format"}
	response := internaldto.NewExecutorOutput(rowsStream(), nil, nil, nil, nil)
	err := HandleResponse(ctx, response)
	if err == nil || !strings.Contains(err.Error(), "unknown-format") {
		t.Fatalf("HandleResponse() error = %v, want output writer error", err)
	}
	if ctx.out.Len() != 0 {
		t.Errorf("output stream = %q, want empty", ctx.out.String())
	}
}

func TestHandleResponseStreamFailure(t *testing.T) {
	streamErr := errors.New("stream broke")
	tests := []struct {
		name              string
		errorPresentation string
		wantOut           string
		wantErrOut        string
	}{
		{
			name:    "error written to the result output",
			wantOut: `[{"name":"a"}][{"error":"stream broke"}]`,
		},
		{
			name:              "error written to stderr",
			errorPresentation: "stderr",
			wantOut:           `[{"name":"a"}]`,
			wantErrOut:        "stream broke\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &stubHandlerCtx{outputFormat: "json", errorPresentation: tc.errorPresentation}
			stream := &stubStream{
				results: []sqldata.ISQLResult{&stubResult{rows: []map[string]interface{}{{"name": "a"}}}},
				readErr: streamErr,
			}
			err := HandleResponse(ctx, internaldto.NewExecutorOutput(stream, nil, nil, nil, nil))
			if !errors.Is(err, streamErr) {
				t.Fatalf("HandleResponse() error = %v, want %v", err, streamErr)
			}
			if got := ctx.out.String(); got != tc.wantOut {
				t.Errorf("output = %q, want %q", got, tc.wantOut)
			}
			if got := ctx.errOut.String(); got != tc.wantErrOut {
				t.Errorf("error stream = %q, want %q", got, tc.wantErrOut)
			}
		})
	}
}

func TestHandleResponseQueryError(t *testing.T) {
	queryErr := errors.New("query failed")
	tests := []struct {
		name              string
		errorPresentation string
		wantOut           string
		wantErrOut        string
	}{
		{
			name:    "error written to the result output",
			wantOut: `[{"error":"query failed"}]`,
		},
		{
			name:              "error written to stderr",
			errorPresentation: "stderr",
			wantErrOut:        "query failed\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &stubHandlerCtx{outputFormat: "json", errorPresentation: tc.errorPresentation}
			err := HandleResponse(ctx, internaldto.NewErroneousExecutorOutput(queryErr))
			if !errors.Is(err, queryErr) {
				t.Fatalf("HandleResponse() error = %v, want %v", err, queryErr)
			}
			if got := ctx.out.String(); got != tc.wantOut {
				t.Errorf("output = %q, want %q", got, tc.wantOut)
			}
			if got := ctx.errOut.String(); got != tc.wantErrOut {
				t.Errorf("error stream = %q, want %q", got, tc.wantErrOut)
			}
		})
	}
}

func TestHandleResponseQueryErrorTakesPrecedenceOverResult(t *testing.T) {
	queryErr := errors.New("query failed")
	ctx := &stubHandlerCtx{outputFormat: "json"}
	response := internaldto.NewExecutorOutput(
		rowsStream(map[string]interface{}{"name": "a"}), nil, nil, nil, queryErr)
	if err := HandleResponse(ctx, response); !errors.Is(err, queryErr) {
		t.Fatalf("HandleResponse() error = %v, want %v", err, queryErr)
	}
	if got, want := ctx.out.String(), `[{"error":"query failed"}]`; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestHandleResponseQueryErrorWithUnknownOutputFormat(t *testing.T) {
	queryErr := errors.New("query failed")
	ctx := &stubHandlerCtx{outputFormat: "unknown-format"}
	if err := HandleResponse(ctx, internaldto.NewErroneousExecutorOutput(queryErr)); !errors.Is(err, queryErr) {
		t.Fatalf("HandleResponse() error = %v, want %v", err, queryErr)
	}
	if ctx.out.Len() != 0 || ctx.errOut.Len() != 0 {
		t.Errorf("unexpected output: out=%q err=%q", ctx.out.String(), ctx.errOut.String())
	}
}

func TestHandleResponseErrorPresentation(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "plain error is unchanged",
			err:  errors.New("something went wrong"),
			want: "something went wrong",
		},
		{
			name: "unsupported program keeps the legacy diagnostic",
			err:  fmt.Errorf("resource: %w", stubUnsupportedProgramError{}),
			want: "unsupported template type: unknown_v1",
		},
		{
			name: "http status error shows status code and response body",
			err:  fmt.Errorf("select failed: %w", stubHTTPStatusError{status: 404, body: `{"message":"not found"}`}),
			want: `select failed: http response status code: 404, response body: {"message":"not found"}`,
		},
		{
			name: "http status error without response body",
			err:  fmt.Errorf("select failed: %w", stubHTTPStatusError{status: 502}),
			want: "select failed: http response status code: 502, response body is nil",
		},
		{
			name: "authentication error is unchanged",
			err:  fmt.Errorf("login: %w", stubAuthenticationError{stubHTTPStatusError{status: 401, body: "denied"}}),
			want: "login: upstream request failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &stubHandlerCtx{outputFormat: "json", errorPresentation: "stderr"}
			err := HandleResponse(ctx, internaldto.NewErroneousExecutorOutput(tc.err))
			if !errors.Is(err, tc.err) {
				t.Fatalf("HandleResponse() error = %v, want the original error %v", err, tc.err)
			}
			if got := strings.TrimSuffix(ctx.errOut.String(), "\n"); got != tc.want {
				t.Errorf("presented error = %q, want %q", got, tc.want)
			}
		})
	}
}
