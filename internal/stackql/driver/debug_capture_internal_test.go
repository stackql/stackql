package driver

import (
	"strings"
	"testing"
)

func TestDebugCaptureIsPerReadAndBounded(t *testing.T) {
	t.Parallel()
	capture := &debugCapture{}
	dr := &basicStackQLDriver{debugBuf: capture}

	_, _ = capture.Write([]byte("first"))
	if got := dr.GetDebugStr(); got != "first" {
		t.Fatalf("got %q, want first", got)
	}
	_, _ = capture.Write([]byte("second"))
	if got := dr.GetDebugStr(); got != "second" {
		t.Fatalf("earlier notices replayed: %q", got)
	}

	chunk := []byte(strings.Repeat("x", 1024))
	for range 2 * maxDebugNoticeBytes / len(chunk) {
		if n, err := capture.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("write reported (%d, %v)", n, err)
		}
	}
	got := dr.GetDebugStr()
	if len(got) != maxDebugNoticeBytes+len(debugTruncatedNotice) || !strings.HasSuffix(got, debugTruncatedNotice) {
		t.Fatalf("retained %d bytes, want %d plus truncation notice", len(got), maxDebugNoticeBytes)
	}
	if got = dr.GetDebugStr(); got != "" {
		t.Fatalf("truncated output replayed: %d bytes", len(got))
	}
}
