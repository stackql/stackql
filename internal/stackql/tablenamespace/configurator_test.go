package tablenamespace_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sql_system"
	"github.com/stackql/stackql/internal/stackql/tablenamespace"
)

type recordingSystem struct {
	sql_system.SQLSystem
	present   bool
	updated   time.Time
	found     bool
	queryErr  error
	gotArgs   []string
	presentOf []string
}

func (s *recordingSystem) IsTablePresent(table, enc, col string) bool {
	s.presentOf = []string{table, enc, col}
	return s.present
}

func (s *recordingSystem) TableOldestUpdateUTC(string, string, string, string) (time.Time, bool) {
	return s.updated, s.found
}

func (s *recordingSystem) QueryNamespaced(cols, table, encCol, enc string) (*sql.Rows, error) {
	s.gotArgs = []string{cols, table, encCol, enc}
	return nil, s.queryErr
}

// readErr calls Read and returns its error, checking rows.Err when rows come back.
func readErr(c interface {
	Read(string, string, string, []string) (*sql.Rows, error)
}, name, enc, col string, cols []string,
) error {
	rows, err := c.Read(name, enc, col, cols)
	if err != nil {
		return err
	}
	if rows == nil {
		return nil
	}
	defer rows.Close()
	return rows.Err()
}

func newCfg(t *testing.T, cfg map[string]dto.NamespaceCfg, sys sql_system.SQLSystem) tablenamespace.Collection {
	t.Helper()
	col, err := tablenamespace.NewStandardTableNamespaceCollection(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sys != nil {
		if _, err = col.WithSQLSystem(sys); err != nil {
			t.Fatal(err)
		}
	}
	return col
}

func TestDefaultsAndOverrides(t *testing.T) {
	col := newCfg(t, nil, nil)
	an, vw := col.GetAnalyticsCacheTableNamespaceConfigurator(), col.GetViewsTableNamespaceConfigurator()
	if an.GetLikeString() != "stackql_analytics_%" || vw.GetLikeString() != "stackql_views.%" {
		t.Fatalf("default like strings: %q, %q", an.GetLikeString(), vw.GetLikeString())
	}
	if !an.IsAllowed("stackql_analytics_foo") || an.IsAllowed("stackql_views.foo") || vw.IsAllowed("foo") {
		t.Fatal("default regexps wrong")
	}
	if got := an.GetObjectName("stackql_analytics_foo"); got != "foo" {
		t.Fatalf("GetObjectName = %q", got)
	}
	if got, err := vw.RenderTemplate("stackql_views.foo"); err != nil || got != "stackql_views.foo" {
		t.Fatalf("RenderTemplate = %q, %v", got, err)
	}
	if an.GetTTL() != 0 {
		t.Fatalf("default ttl = %d", an.GetTTL())
	}
	custom := newCfg(t, map[string]dto.NamespaceCfg{
		"views": {TTL: 37, RegexpStr: `^v_(?P<objectName>.*)$`, NamespaceTemplate: "vw_{{ .objectName }}_x"},
	}, nil)
	cv := custom.GetViewsTableNamespaceConfigurator()
	if cv.GetTTL() != 37 || cv.GetLikeString() != "vw_%_x" {
		t.Fatalf("custom ttl/like = %d, %q", cv.GetTTL(), cv.GetLikeString())
	}
	if got, _ := cv.RenderTemplate("v_abc"); got != "vw_abc_x" {
		t.Fatalf("custom render = %q", got)
	}
	// the analytics namespace keeps its defaults
	if custom.GetAnalyticsCacheTableNamespaceConfigurator().GetLikeString() != "stackql_analytics_%" {
		t.Fatal("analytics config leaked from views")
	}
}

func TestConstructErrors(t *testing.T) {
	for name, cfg := range map[string]map[string]dto.NamespaceCfg{
		"bad analytics regexp":   {"analytics": {RegexpStr: "("}},
		"bad analytics template": {"analytics": {NamespaceTemplate: "{{"}},
		"bad views regexp":       {"views": {RegexpStr: "("}},
		"bad views template":     {"views": {NamespaceTemplate: "{{"}},
	} {
		if col, err := tablenamespace.NewStandardTableNamespaceCollection(cfg, nil); err == nil || col != nil {
			t.Errorf("%s: got %v, %v", name, col, err)
		}
	}
}

func TestReadAndMatchRejections(t *testing.T) {
	sys := &recordingSystem{present: true, found: true, updated: time.Now()}
	cfg := map[string]dto.NamespaceCfg{
		"analytics": {TTL: -1, RegexpStr: `^(?P<objectName>[a-z]+)$`, NamespaceTemplate: "t_{{ .objectName.Nope }}"},
	}
	an := newCfg(t, cfg, sys).GetAnalyticsCacheTableNamespaceConfigurator()
	if err := readErr(an, "UPPER", "enc", "col", nil); err == nil {
		t.Error("Read: disallowed name accepted")
	}
	if an.Match("UPPER", "enc", "ts", "col") {
		t.Error("Match: disallowed name matched")
	}
	if err := readErr(an, "abc", "enc", "col", nil); err == nil {
		t.Error("Read: template error swallowed")
	}
	if an.Match("abc", "enc", "ts", "col") {
		t.Error("Match: template error matched")
	}
	ok := newCfg(t, map[string]dto.NamespaceCfg{
		"analytics": {TTL: -1, NamespaceTemplate: "cache_{{ .objectName }}"},
	}, sys).GetAnalyticsCacheTableNamespaceConfigurator()
	if err := readErr(ok, "other_foo", "enc", "col", nil); err == nil {
		t.Error("Read: name outside the regexp accepted")
	}
	if ok.Match("other_foo", "enc", "ts", "col") {
		t.Error("Match: name outside the regexp matched")
	}
	sys.present = false
	if err := readErr(ok, "stackql_analytics_foo", "enc", "col", nil); err == nil {
		t.Error("Read: absent table accepted")
	}
	if ok.Match("stackql_analytics_foo", "enc", "ts", "col") {
		t.Error("Match: absent table matched")
	}
}

func TestReadQueriesNamespacedTable(t *testing.T) {
	sys := &recordingSystem{present: true}
	an := newCfg(t, map[string]dto.NamespaceCfg{
		"analytics": {NamespaceTemplate: "cache_{{ .objectName }}"},
	}, sys).GetAnalyticsCacheTableNamespaceConfigurator()
	if err := readErr(an, "stackql_analytics_foo", "enc7", "keycol", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	want := []string{`"a", "b"`, "cache_foo", "keycol", "enc7"}
	for i := range want {
		if sys.gotArgs[i] != want[i] {
			t.Errorf("QueryNamespaced args = %q, want %q", sys.gotArgs, want)
			break
		}
	}
	if sys.presentOf[0] != "cache_foo" || sys.presentOf[1] != "enc7" || sys.presentOf[2] != "keycol" {
		t.Errorf("IsTablePresent args = %q", sys.presentOf)
	}
	sys.queryErr = errors.New("boom")
	if err := readErr(an, "stackql_analytics_foo", "enc7", "keycol", nil); !errors.Is(err, sys.queryErr) {
		t.Errorf("Read error = %v", err)
	}
}

func TestMatchTTL(t *testing.T) {
	sys := &recordingSystem{present: true, found: true, updated: time.Now().Add(-time.Hour)}
	match := func(ttl int) bool {
		an := newCfg(t, map[string]dto.NamespaceCfg{"analytics": {TTL: ttl}}, sys).
			GetAnalyticsCacheTableNamespaceConfigurator()
		return an.Match("stackql_analytics_foo", "enc", "ts", "col")
	}
	if !match(-1) {
		t.Error("ttl -1 should never expire")
	}
	if !match(7200) {
		t.Error("entry younger than ttl missed")
	}
	if match(60) {
		t.Error("entry older than ttl served")
	}
	sys.found = false
	if match(-1) {
		t.Error("entry without timestamp served")
	}
}
