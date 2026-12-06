package intrinsic //nolint:testpackage // Exercises the recursive SQL planner and its cursor.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

type recursiveProfileContext struct {
	*stagingTestCtx
	materialize bool
	ctx         context.Context
}

func (c recursiveProfileContext) RecursiveMaterialize() bool           { return c.materialize }
func (c recursiveProfileContext) GetExecutionContext() context.Context { return c.ctx }

const recursiveHeapIsolationEnv = "STACKQL_TEST_RECURSIVE_HEAP_ISOLATED"

// recursiveHeapIsolated reports whether the heap profile may run in this
// process. The live heap metric is process-wide, so allocations and frees
// by other tests in the same binary distort it. Outside an isolated
// process this re-runs only the calling test in a fresh one and relays
// its outcome.
func recursiveHeapIsolated(t *testing.T) bool {
	t.Helper()
	if os.Getenv(recursiveHeapIsolationEnv) != "" {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe,
		"-test.run=^"+t.Name()+"$", "-test.v", "-test.count=1", "-test.timeout=10m")
	cmd.Env = append(os.Environ(), recursiveHeapIsolationEnv+"=1")
	out, err := cmd.CombinedOutput()
	t.Logf("isolated run:\n%s", out)
	if err != nil {
		t.Fatalf("isolated run failed: %v", err)
	}
	if !bytes.Contains(out, []byte("--- PASS: "+t.Name()+" ")) {
		t.Fatal("isolated run did not execute the heap profile")
	}
	return false
}

func TestRecursiveProviderQueryWorkingSetHeap(t *testing.T) {
	if !recursiveHeapIsolated(t) {
		return
	}
	t.Setenv("FIXTURE_TOKEN", "test-token")
	// Keep per-processor HTTP and JSON pools comparable across test hosts.
	previousProcs := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previousProcs) })
	var pacing atomic.Pointer[chan struct{}]
	server := httptest.NewServer(recursiveProfileHandler(t, &pacing))
	defer server.Close()
	ctx := newStagingTestCtx(t, server.URL)
	for _, materialize := range []bool{false, true} {
		t.Run(fmt.Sprintf("materialize=%v", materialize), func(t *testing.T) {
			runRecursiveHeapProfile(t, ctx, &pacing, materialize)
		})
	}
}

const recursiveProfilePages, recursiveProfilePageBytes = 256, 512 << 10

func recursiveProfileHandler(t *testing.T, pacing *atomic.Pointer[chan struct{}]) http.Handler {
	t.Helper()
	// Keep the fixed wire payload outside the measurement. Decoding each
	// response produces a separate string in the query's heap.
	payload := bytes.Repeat([]byte{'x'}, recursiveProfilePageBytes)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number, err := strconv.Atoi(strings.Split(r.URL.Path, "/")[2])
		if err != nil || number > recursiveProfilePages {
			http.Error(w, "unexpected recursive page", http.StatusBadRequest)
			return
		}
		if permits := pacing.Load(); permits != nil {
			select {
			case <-*permits:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if number == recursiveProfilePages {
			if _, err := io.WriteString(w, "[]"); err != nil {
				t.Error(err)
			}
			return
		}
		if _, err := fmt.Fprintf(w, `[{"login":"%d","type":"`, number+1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.Write(payload); err != nil {
			t.Error(err)
			return
		}
		if _, err := io.WriteString(w, `"}]`); err != nil {
			t.Error(err)
		}
	})
}

func recursiveLiveHeap() uint64 {
	// One collection clears unused pool entries and the next measures
	// the live heap after those entries have been released.
	runtime.GC()
	runtime.GC()
	samples := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(samples)
	return samples[0].Value.Uint64()
}

func runRecursiveHeapProfile(t *testing.T, ctx *stagingTestCtx, pacing *atomic.Pointer[chan struct{}], materialize bool) {
	t.Helper()
	node, err := sqlparser.Parse(`
WITH RECURSIVE walk(next_page, payload) AS (
	SELECT m.login AS next_page, m.type AS payload
	FROM fixture.orgs.members m WHERE m.org = '0'
	UNION ALL
	SELECT m.login AS next_page, m.type AS payload
	FROM walk w JOIN fixture.orgs.members m ON m.org = w.next_page
)
SELECT payload FROM walk`)
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	var permits chan struct{}
	if !materialize {
		permits = make(chan struct{}, 1)
		// Each sample observes a completed page while the next page
		// waits. This avoids charging mock and decoder allocations
		// from a concurrent response to retained query rows.
		permits <- struct{}{}
		pacing.Store(&permits)
		defer pacing.Store(nil)
	}
	execute, handled := GenerateStreamFunc(recursiveProfileContext{ctx, materialize, runCtx}, node)
	if !handled {
		t.Fatal("recursive SELECT was not handled")
	}
	baseline := recursiveLiveHeap()
	out := execute()
	if err := out.GetError(); err != nil {
		t.Fatal(err)
	}
	stream := out.GetSQLResult()
	defer stream.Close()
	halves := sampleRecursiveHeap(t, runCtx, stream, permits, baseline)
	if closeErr := stream.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	checkRecursiveHeap(t, materialize, baseline, halves, recursiveLiveHeap())
}

func sampleRecursiveHeap(t *testing.T, ctx context.Context, stream sqldata.ISQLResultStream, permits chan<- struct{}, baseline uint64) [2]uint64 {
	t.Helper()
	count := 0
	halves := [2]uint64{baseline, baseline}
	for {
		result, err := stream.Read()
		if result != nil {
			count += checkRecursivePayloads(t, result, count)
			if count > 0 {
				half := (count - 1) / (recursiveProfilePages / 2)
				halves[half] = max(halves[half], recursiveLiveHeap())
			}
			if permits != nil && count > 0 && err == nil {
				select {
				case permits <- struct{}{}:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if count != recursiveProfilePages {
		t.Fatalf("read %d rows, want %d", count, recursiveProfilePages)
	}
	return halves
}

func checkRecursivePayloads(t *testing.T, result sqldata.ISQLResult, offset int) int {
	t.Helper()
	rows := result.ToArr()
	for i, row := range rows {
		if payload, ok := row["payload"].(string); !ok || len(payload) != recursiveProfilePageBytes {
			t.Fatalf("unexpected payload at row %d", offset+i)
		}
	}
	return len(rows)
}

func checkRecursiveHeap(t *testing.T, materialize bool, baseline uint64, halves [2]uint64, finished uint64) {
	t.Helper()
	peak := max(halves[0], halves[1])
	growth := peak - baseline
	t.Logf("live heap bytes: baseline=%d first-half peak=%d second-half peak=%d after close=%d; expanded page=%d",
		baseline, halves[0], halves[1], finished, recursiveProfilePageBytes)
	if materialize && growth < recursiveProfilePages*recursiveProfilePageBytes/2 {
		t.Fatalf("materialized control did not retain the collection: %d bytes", growth)
	}
	if !materialize {
		if growth > 16*recursiveProfilePageBytes {
			t.Fatalf("heap growth %d exceeds 16 expanded pages (%d bytes)", growth, 16*recursiveProfilePageBytes)
		}
		if halves[0] < baseline+recursiveProfilePageBytes/4 || halves[1] > halves[0]+2*recursiveProfilePageBytes || peak < finished+recursiveProfilePageBytes/2 {
			t.Fatal("expected heap growth, a steady second half, and reclamation after close")
		}
	}
}
