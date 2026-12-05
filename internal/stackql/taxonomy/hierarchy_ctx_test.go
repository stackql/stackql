package taxonomy_test

import (
	"strings"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/datasource/sql_datasource"
	"github.com/stackql/stackql/internal/stackql/dbmsinternal"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stackql/stackql/internal/stackql/sql_system"
	"github.com/stackql/stackql/internal/stackql/taxonomy"
)

type stubRelation struct {
	internaldto.RelationDTO
	name string
}

// stubSystem answers the view, materialized view and physical table lookups by name.
type stubSystem struct {
	sql_system.SQLSystem
	views, strictViews, mviews, tables map[string]bool
}

func (s *stubSystem) GetViewByNameAndParameters(n string, _ map[string]any) (internaldto.RelationDTO, bool) {
	return &stubRelation{name: "strict:" + n}, s.strictViews[n]
}

func (s *stubSystem) GetViewByName(n string) (internaldto.RelationDTO, bool) {
	return &stubRelation{name: "loose:" + n}, s.views[n]
}

func (s *stubSystem) GetMaterializedViewByName(n string) (internaldto.RelationDTO, bool) {
	return &stubRelation{name: "mat:" + n}, s.mviews[n]
}

func (s *stubSystem) GetPhysicalTableByName(n string) (internaldto.RelationDTO, bool) {
	return &stubRelation{name: "phys:" + n}, s.tables[n]
}

type stubRouter struct {
	dbmsinternal.Router
	routable bool
}

func (r stubRouter) ExprIsRoutable(sqlparser.SQLNode) bool { return r.routable }

type stubCtx struct {
	handler.HandlerContext
	sys      *stubSystem
	router   stubRouter
	provider string
	sources  map[string]bool
}

func (c *stubCtx) GetSQLSystem() sql_system.SQLSystem       { return c.sys }
func (c *stubCtx) GetPGInternalRouter() dbmsinternal.Router { return c.router }
func (c *stubCtx) GetCurrentProvider() string               { return c.provider }
func (c *stubCtx) GetSQLDataSource(n string) (sql_datasource.SQLDataSource, bool) {
	return nil, c.sources[n]
}

func newCtx() *stubCtx {
	return &stubCtx{sys: &stubSystem{
		views: map[string]bool{}, strictViews: map[string]bool{}, mviews: map[string]bool{}, tables: map[string]bool{},
	}, sources: map[string]bool{}}
}

func TestGetHIDsStatements(t *testing.T) {
	for _, tc := range []struct{ sql, want string }{
		{"select 1 from p.s.r", "p.s.r"},
		{"exec p.s.r.m", "p.s.r"},
		{"insert into p.s.r(a) select 1", "p.s.r"},
		{"update p.s.r set a = 1", "p.s.r"},
		{"delete from p.s.r", "p.s.r"},
		{"show insert into p.s.r", "p.s.r"},
		{"show methods in p.s.r", "p.s.r"},
		{"describe p.s.r", "p.s.r"},
	} {
		hids, err := taxonomy.GetHIDs(newCtx(), parse(t, tc.sql), parserutil.NewParameterMap(), false)
		if err != nil {
			t.Errorf("%q: %v", tc.sql, err)
		} else if got := hids.GetProviderStr() + "." + hids.GetServiceStr() + "." + hids.GetResourceStr(); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.sql, got, tc.want)
		}
	}
	if _, err := taxonomy.GetHIDs(newCtx(), parse(t, "show tables"), parserutil.NewParameterMap(), false); err == nil ||
		!strings.Contains(err.Error(), "SHOW") {
		t.Errorf("show tables: %v", err)
	}
	if _, err := taxonomy.GetHIDs(newCtx(), parse(t, "describe method p.s.r.m"), parserutil.NewParameterMap(), false); err == nil {
		t.Error("describe method should error")
	}
}

func TestGetHIDsRelationsAndProvider(t *testing.T) {
	sel := parse(t, "select 1 from p.s.r")
	view := func(c *stubCtx, permissive bool) string {
		hids, err := taxonomy.GetHIDs(c, sel, parserutil.NewParameterMap(), permissive)
		if err != nil {
			t.Fatal(err)
		}
		v, ok := hids.GetView()
		if !ok {
			return ""
		}
		return v.(*stubRelation).name
	}
	c := newCtx()
	if got := view(c, true); got != "" {
		t.Errorf("no relation: %q", got)
	}
	c.sys.strictViews["p.s.r"], c.sys.views["p.s.r"] = true, true
	if got := view(c, false); got != "strict:p.s.r" {
		t.Errorf("strict view: %q", got)
	}
	c.sys.strictViews["p.s.r"] = false
	if got := view(c, false); got != "" {
		t.Errorf("non-permissive must not use loose lookup: %q", got)
	}
	if got := view(c, true); got != "loose:p.s.r" {
		t.Errorf("permissive view: %q", got)
	}
	c.sys.mviews["p.s.r"] = true
	if got := view(c, false); got != "mat:p.s.r" {
		t.Errorf("materialized view: %q", got)
	}
	c.sys.tables["p.s.r"] = true
	hids, _ := taxonomy.GetHIDs(c, sel, parserutil.NewParameterMap(), false)
	if v, _ := hids.GetView(); v.(*stubRelation).name != "phys:p.s.r" || !hids.IsMaterializedView() || !hids.IsPhysicalTable() {
		t.Errorf("physical table did not take over: %v", v)
	}
	c.router.routable = true
	if hids, _ = taxonomy.GetHIDs(c, sel, parserutil.NewParameterMap(), false); !hids.ContainsNativeDBMSTable() {
		t.Error("routable expression not flagged native")
	}

	bare := parse(t, "select 1 from r")
	vc := newCtx()
	vc.sys.strictViews["r"] = true
	if hids, err := taxonomy.GetHIDs(vc, bare, parserutil.NewParameterMap(), false); err != nil || hids.GetProviderStr() != "" {
		t.Errorf("view without provider = %v, %v", hids, err)
	}
	dc := newCtx()
	dc.sys.views["p.s.r"] = true
	if hids, err := taxonomy.GetHIDs(dc, parse(t, "describe p.s.r"), parserutil.NewParameterMap(), true); err != nil {
		t.Error(err)
	} else if _, ok := hids.GetView(); !ok {
		t.Error("describe should pass viewPermissive through")
	}
	if _, err := taxonomy.GetHIDs(newCtx(), bare, parserutil.NewParameterMap(), false); err == nil {
		t.Error("table without provider or current provider should error")
	}
	cp := newCtx()
	cp.provider = "cur"
	if hids, err := taxonomy.GetHIDs(cp, bare, parserutil.NewParameterMap(), false); err != nil || hids.GetProviderStr() != "cur" {
		t.Errorf("current provider = %v, %v", hids, err)
	}
}

func TestGetHIDsSubqueryAndAliasedTable(t *testing.T) {
	sub := aliasedExpr(t, "select 1 from (select 2) as q")
	hids, err := taxonomy.GetHIDs(newCtx(), sub, parserutil.NewParameterMap(), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := hids.GetSubquery(); !ok {
		t.Error("expected subquery dto")
	}
	hids, err = taxonomy.GetHIDs(newCtx(), aliasedExpr(t, "select 1 from p.s.r as x"), parserutil.NewParameterMap(), false)
	if err != nil || hids.GetResourceStr() != "r" {
		t.Errorf("aliased table = %v, %v", hids, err)
	}
}

func TestGetHeirarchyFromStatement(t *testing.T) {
	sel := parse(t, "select 1 from p.s.r")
	if _, err := taxonomy.GetHeirarchyFromStatement(newCtx(), sel, nil, false, false); err == nil {
		t.Error("plain provider table must be rejected here")
	}
	c := newCtx()
	c.sources["p"] = true
	if h, err := taxonomy.GetHeirarchyFromStatement(c, sel, nil, false, false); err != nil || h == nil {
		t.Errorf("sql data source: %v, %v", h, err)
	}
	c = newCtx()
	c.sys.views["p.s.r"] = true
	if h, err := taxonomy.GetHeirarchyFromStatement(c, sel, nil, true, true); err != nil || h == nil {
		t.Errorf("view: %v, %v", h, err)
	} else if _, ok := h.GetIndirect(); !ok {
		t.Error("view not set as indirect")
	}
	pg := newCtx()
	pg.router.routable = true
	if h, err := taxonomy.GetHeirarchyFromStatement(pg, parse(t, "select 1 from pg_type"), nil, false, false); err != nil || h == nil {
		t.Errorf("pg internal: %v, %v", h, err)
	}
	if _, err := taxonomy.GetHeirarchyFromStatement(newCtx(), parse(t, "show tables"), nil, false, false); err == nil {
		t.Error("GetHIDs error should propagate")
	}
}
