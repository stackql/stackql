package statementaudit //nolint:testpackage // Inspect persisted queue state and exclusive writer ownership.

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQueueURI(t *testing.T) {
	for path, want := range map[string]string{
		"C:/Users/test/audit log#1.db": "file:///C:/Users/test/audit%20log%231.db",
		"/var/lib/audit%log.db":        "file:///var/lib/audit%25log.db",
	} {
		if got := queueURI(path); got != want {
			t.Errorf("queueURI(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestDurableAudit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.db")
	bodies := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/logs" {
			return
		}
		body, _ := io.ReadAll(r.Body)
		bodies <- string(body)
		switch len(bodies) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			_, _ = io.WriteString(w, `{"partialSuccess":{"rejectedLogRecords":"1"}}`)
		default:
			_, _ = io.WriteString(w, "{}")
		}
	}))
	defer srv.Close()
	if err := ConfigureQueue(srv.URL, path, false); err != nil {
		t.Fatal(err)
	}
	defer Configure("")
	e := Start()
	e.Identify("reader")
	e.Resource("host/sql/read")
	if err := e.Reserve(); err != nil {
		t.Fatal(err)
	}
	if _, err := openOutbox(path, srv.URL); err == nil {
		t.Fatal("accepted second writer")
	}
	e.End("ok")
	waitFor(t, func() bool { return len(bodies) == 1 })
	if err := Configure(""); err != nil {
		t.Fatal(err)
	}
	if ConfigureQueue(srv.URL+"/other", path, false) == nil {
		t.Fatal("redirected pending records")
	}
	if err := ConfigureQueue(srv.URL, path, false); err != nil {
		t.Fatal(err)
	}
	q := endpoint.Load().queue
	waitFor(t, func() bool {
		var count int
		return q.db.QueryRow("SELECT count(*) FROM pending").Scan(&count) == nil && count == 0
	})
	if len(bodies) != 3 {
		t.Fatal("wrong retry count", len(bodies))
	}
	initial := <-bodies
	if initial != <-bodies || initial != <-bodies || !strings.Contains(initial, "reader") {
		t.Fatal("changed replay identity")
	}
}

func waitFor(t *testing.T, ready func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	for !ready() {
		select {
		case <-ctx.Done():
			t.Fatal("audit timeout")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestInterruptedAndFull(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.db")
	received := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/logs" {
			b, _ := io.ReadAll(r.Body)
			received <- string(b)
		}
	}))
	defer srv.Close()
	defer Configure("")
	if err := ConfigureQueue(srv.URL, path, false); err != nil {
		t.Fatal(err)
	}
	if err := Start().Reserve(); err != nil {
		t.Fatal(err)
	}
	_ = Configure("")
	if err := ConfigureQueue(srv.URL, path, false); err != nil {
		t.Fatal(err)
	}
	select {
	case body := <-received:
		if !strings.Contains(body, "unknown") {
			t.Fatal("missing unknown outcome")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no recovery")
	}
	q := endpoint.Load().queue
	waitFor(t, func() bool {
		var id string
		return errors.Is(q.db.QueryRow("SELECT id FROM pending LIMIT 1").Scan(&id), sql.ErrNoRows)
	})
	_, err := q.db.Exec(`WITH RECURSIVE ids(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n<?)
 INSERT INTO pending(id,target,actor,resource,start) SELECT n,?,'reader','read',0 FROM ids`, maxPending, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if Start().Reserve() == nil {
		t.Fatal("admitted statement to full queue")
	}
}
