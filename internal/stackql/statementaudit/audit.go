// Package statementaudit emits statement metadata only. Never include SQL,
// literals, request headers, error strings or result payloads.
package statementaudit

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var endpoint atomic.Pointer[destination] //nolint:gochecknoglobals // One process-wide collector set at startup.
var failures atomic.Uint64               //nolint:gochecknoglobals // Concurrent process-wide export counter.

const exportTimeout = 2 * time.Second
const responseLimit = 4096

const spanKindServer = 2

type destination struct {
	base  string
	queue *outbox
}

func Configure(raw string) error { return ConfigureQueue(raw, "", false) }

// ConfigureQueue is called at process startup before any statements are accepted.
func ConfigureQueue(raw, path string, standby bool) error {
	if standby && path == "" {
		return errors.New("standby requires a persistent audit queue")
	}
	if path != "" && raw == "" {
		return errors.New("audit queue requires a statement collector")
	}
	if raw == "" {
		install(nil)
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) {
		return errors.New("invalid statement collector URL")
	}
	base := strings.TrimSuffix(raw, "/")
	d := &destination{base: base}
	if path != "" {
		q, openErr := ownOutbox(path, base, standby)
		if openErr != nil {
			return openErr
		}
		d.queue = q
	}
	install(d)
	return nil
}

func FailedExports() uint64 { return failures.Load() }

type Event interface {
	Reserve() error
	Identify(string)
	Resource(string)
	End(string)
}
type event struct {
	start           time.Time
	actor, resource string
	destination
	id       string
	reserved bool
}

func Start() Event {
	e := &event{actor: "unverified", resource: "host/sql", start: time.Now()}
	if base := endpoint.Load(); base != nil {
		e.destination = *base
	}
	return e
}
func (e *event) Identify(actor string)    { e.actor = actor }
func (e *event) Resource(resource string) { e.resource = resource }

type object = map[string]any

func attribute(name, value string) object {
	return object{"key": name, "value": object{"stringValue": value}}
}
func nanos(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

func (e *event) End(outcome string) {
	if e.base == "" {
		return
	}
	if e.queue != nil {
		if err := e.Reserve(); err != nil {
			failures.Add(1)
			return
		}
		if err := e.queue.complete(e, outcome); err != nil {
			failures.Add(1)
		}
		return
	}
	e.id = newID()
	e.publish(outcome, time.Now())
}

func newID() string {
	var id [24]byte
	_, _ = rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func (e *event) publish(outcome string, end time.Time) bool {
	const traceLength = 32
	trace, span := e.id[:traceLength], e.id[traceLength:]
	attrs := []object{attribute("principal", e.actor), attribute("action", "execute"),
		attribute("resource", e.resource), attribute("outcome", outcome)}
	record := func(name string) object {
		return object{"traceId": trace, "spanId": span,
			"timeUnixNano": nanos(end), "body": object{"stringValue": name}, "attributes": attrs}
	}
	logs := []object{record("stackql.statement"), record("stackql.audit")}
	const statusOK, statusError = 1, 2
	status := statusOK
	if outcome != "ok" {
		status = statusError
	}
	spans := []object{{"traceId": trace, "spanId": span, "name": "stackql.statement",
		"kind": spanKindServer, "startTimeUnixNano": nanos(e.start),
		"endTimeUnixNano": nanos(end), "attributes": attrs,
		"status": object{"code": status}}}
	point := object{"timeUnixNano": nanos(end), "asDouble": end.Sub(e.start).Seconds(),
		"attributes": []object{attribute("outcome", outcome)},
		"exemplars": []object{{"traceId": trace, "spanId": span,
			"timeUnixNano": nanos(end), "asDouble": end.Sub(e.start).Seconds()}}}
	metrics := []object{{"name": "stackql.statement.duration", "unit": "s",
		"gauge": object{"dataPoints": []object{point}}}}
	ctx, cancel := context.WithTimeout(context.Background(), exportTimeout)
	defer cancel()
	for _, signal := range []struct {
		path, kind, key string
		data            []object
	}{{"logs", "Logs", "logRecords", logs}, {"metrics", "Metrics", "metrics", metrics},
		{"traces", "Spans", "spans", spans}} {
		scope := object{"scope": object{"name": "stackql"}, signal.key: signal.data}
		group := object{"resource": object{
			"attributes": []object{attribute("service.name", "stackql")}},
			"scope" + signal.kind: []object{scope}}
		body, err := json.Marshal(object{"resource" + signal.kind: []object{group}})
		if err != nil || !post(ctx, e.base+"/v1/"+signal.path, body) {
			failures.Add(1)
			if signal.path == "logs" && e.queue != nil {
				return false
			}
		}
	}
	return true
}

func post(ctx context.Context, target string, body []byte) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil || len(data) > responseLimit || resp.StatusCode != http.StatusOK {
		return false
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return true
	}
	var ack struct {
		Partial *struct {
			Rejected json.Number `json:"rejectedLogRecords"`
		} `json:"partialSuccess"`
	}
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) && json.Unmarshal(data, &ack) == nil &&
		(ack.Partial == nil || ack.Partial.Rejected == "" || ack.Partial.Rejected == "0")
}
