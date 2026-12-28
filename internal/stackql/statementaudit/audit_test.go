package statementaudit_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stackql/stackql/internal/stackql/statementaudit"
)

func TestCollector(t *testing.T) {
	seen := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !json.Valid(body) {
			t.Error("invalid payload")
		}
		if r.URL.Path == "/v1/logs" {
			for _, want := range []string{"stackql.audit", "reader", "host/sql/read", "denied", "execute", "stackql.statement"} {
				if !strings.Contains(string(body), want) {
					t.Error(want)
				}
			}
		}
		seen <- r.URL.Path
	}))
	defer srv.Close()
	defer statementaudit.Configure("")
	if statementaudit.Configure("http://example.org") == nil {
		t.Fatal("accepted external plaintext sink")
	}
	if err := statementaudit.Configure(srv.URL); err != nil {
		t.Fatal(err)
	}
	e := statementaudit.Start()
	e.Identify("reader")
	e.Resource("host/sql/read")
	e.End("denied")
	if len(seen) != 3 {
		t.Fatal("missing output")
	}
	for _, path := range []string{"/v1/logs", "/v1/metrics", "/v1/traces"} {
		if <-seen != path {
			t.Fatal(path)
		}
	}
}
