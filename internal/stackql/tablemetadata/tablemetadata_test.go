package tablemetadata_test

import (
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"

	"github.com/stackql/stackql/internal/stackql/astindirect"
	"github.com/stackql/stackql/internal/stackql/datasource/sql_datasource"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/tablemetadata"
)

// stubSQLDataSource is only compared by identity, so it does not need any method.
type stubSQLDataSource struct {
	sql_datasource.SQLDataSource
}

// foreignMetadata is an implementation from outside of the package.
type foreignMetadata struct {
	tablemetadata.ExtendedTableMetadata
}

func newIDs() internaldto.HeirarchyIdentifiers {
	return internaldto.NewHeirarchyIdentifiers("google", "compute", "instances", "list")
}

func newMetadata(ids internaldto.HeirarchyIdentifiers, alias string) tablemetadata.ExtendedTableMetadata {
	return tablemetadata.NewExtendedTableMetadata(
		tablemetadata.NewHeirarchyObjects(ids, false), "input_table", alias,
	)
}

func TestHeirarchyObjectsIdentifiers(t *testing.T) {
	for _, isAwait := range []bool{true, false} {
		ids := newIDs()
		ho := tablemetadata.NewHeirarchyObjects(ids, isAwait)
		if ho.IsAwait() != isAwait {
			t.Errorf("IsAwait() = %v, want %v", ho.IsAwait(), isAwait)
		}
		if ho.GetHeirarchyIDs() != ids {
			t.Error("GetHeirarchyIDs() does not return the identifiers of the constructor")
		}
		if got, want := ho.GetTableName(), "google.compute.instances"; got != want {
			t.Errorf("GetTableName() = %q, want %q", got, want)
		}
	}
}

func TestHeirarchyObjectsIsPGInternalObject(t *testing.T) {
	cases := map[string]bool{
		"pg_class":  true,
		"pg_":       true,
		"instances": false,
		"my_pg_log": false,
	}
	for name, want := range cases {
		ids := internaldto.NewHeirarchyIdentifiers("", "", name, "")
		if got := tablemetadata.NewHeirarchyObjects(ids, false).IsPGInternalObject(); got != want {
			t.Errorf("HeirarchyObjects.IsPGInternalObject() for %q = %v, want %v", name, got, want)
		}
		if got := newMetadata(ids, "").IsPGInternalObject(); got != want {
			t.Errorf("ExtendedTableMetadata.IsPGInternalObject() for %q = %v, want %v", name, got, want)
		}
	}
}

func TestSQLDataSource(t *testing.T) {
	ho := tablemetadata.NewHeirarchyObjects(newIDs(), false)
	ex := tablemetadata.NewExtendedTableMetadata(ho, "input_table", "")
	if got, ok := ho.GetSQLDataSource(); ok || got != nil {
		t.Errorf("GetSQLDataSource() = %v, %v before it is set", got, ok)
	}
	if _, ok := ex.GetSQLDataSource(); ok {
		t.Error("the metadata has a SQL data source before it is set")
	}

	source := &stubSQLDataSource{}
	ho.SetSQLDataSource(source)
	if got, ok := ho.GetSQLDataSource(); !ok || got != source {
		t.Errorf("GetSQLDataSource() = %v, %v, want the source that was set", got, ok)
	}
	// the metadata reads the source from its hierarchy
	if got, ok := ex.GetSQLDataSource(); !ok || got != source {
		t.Errorf("metadata GetSQLDataSource() = %v, %v, want the source of the hierarchy", got, ok)
	}
}

func TestHeirarchyObjectsIndirect(t *testing.T) {
	ho := tablemetadata.NewHeirarchyObjects(newIDs(), false)
	if _, ok := ho.GetIndirect(); ok {
		t.Error("GetIndirect() is true before it is set")
	}
	view := internaldto.NewViewDTO("v", "select 1")
	ho.SetIndirect(view)
	if got, ok := ho.GetIndirect(); !ok || got != view {
		t.Errorf("GetIndirect() = %v, %v, want the relation that was set", got, ok)
	}
}

func TestViewAndSubquery(t *testing.T) {
	view := internaldto.NewViewDTO("v", "select 1")
	subquery := internaldto.NewSubqueryDTO(&sqlparser.AliasedTableExpr{}, &sqlparser.Subquery{})

	plain := newMetadata(newIDs(), "")
	if _, ok := plain.GetView(); ok {
		t.Error("GetView() is true for a table")
	}
	if _, ok := plain.GetSubquery(); ok {
		t.Error("GetSubquery() is true for a table")
	}

	withView := newMetadata(newIDs().WithView(view), "")
	if got, ok := withView.GetView(); !ok || got != view {
		t.Errorf("GetView() = %v, %v, want the view of the identifiers", got, ok)
	}
	if _, ok := withView.GetSubquery(); ok {
		t.Error("GetSubquery() is true for a view")
	}

	withSubquery := newMetadata(internaldto.ObtainSubqueryHeirarchyIdentifiers(subquery), "")
	if got, ok := withSubquery.GetSubquery(); !ok || got != subquery {
		t.Errorf("GetSubquery() = %v, %v, want the subquery of the identifiers", got, ok)
	}
	if _, ok := withSubquery.GetView(); ok {
		t.Error("GetView() is true for a subquery")
	}
}

func TestExtendedTableMetadataNames(t *testing.T) {
	ex := newMetadata(newIDs(), "")
	if _, err := ex.WithResponseSchemaStr("items"); err != nil {
		t.Fatalf("WithResponseSchemaStr() error = %v", err)
	}
	getters := map[string]struct {
		get  func() (string, error)
		want string
	}{
		"GetProviderStr":       {ex.GetProviderStr, "google"},
		"GetServiceStr":        {ex.GetServiceStr, "compute"},
		"GetResourceStr":       {ex.GetResourceStr, "instances"},
		"GetMethodStr":         {ex.GetMethodStr, "list"},
		"GetResponseSchemaStr": {ex.GetResponseSchemaStr, "items"},
		"GetTableName":         {ex.GetTableName, "google.compute.instances.items"},
		"GetStackQLTableName":  {ex.GetStackQLTableName, "google.compute.instances.list"},
		"GetInputTableName":    {ex.GetInputTableName, "input_table"},
	}
	for name, tc := range getters {
		got, err := tc.get()
		if err != nil {
			t.Errorf("%s() error = %v", name, err)
		}
		if got != tc.want {
			t.Errorf("%s() = %q, want %q", name, got, tc.want)
		}
	}
}

func TestExtendedTableMetadataNamesCannotBeResolved(t *testing.T) {
	cases := map[string]tablemetadata.ExtendedTableMetadata{
		"no hierarchy":      tablemetadata.NewExtendedTableMetadata(nil, "input_table", ""),
		"empty identifiers": newMetadata(internaldto.NewHeirarchyIdentifiers("", "", "", ""), ""),
	}
	for name, ex := range cases {
		t.Run(name, func(t *testing.T) {
			getters := map[string]func() (string, error){
				"GetProviderStr":       ex.GetProviderStr,
				"GetServiceStr":        ex.GetServiceStr,
				"GetResourceStr":       ex.GetResourceStr,
				"GetMethodStr":         ex.GetMethodStr,
				"GetResponseSchemaStr": ex.GetResponseSchemaStr,
				"GetTableName":         ex.GetTableName,
				"GetStackQLTableName":  ex.GetStackQLTableName,
			}
			for getter, get := range getters {
				if got, err := get(); err == nil || got != "" {
					t.Errorf("%s() = %q, %v, want an error", getter, got, err)
				}
			}
			if got, err := ex.GetInputTableName(); err != nil || got != "input_table" {
				t.Errorf("GetInputTableName() = %q, %v, want %q", got, err, "input_table")
			}
		})
	}

	ex := cases["no hierarchy"]
	if _, err := ex.WithResponseSchemaStr("items"); err == nil {
		t.Error("WithResponseSchemaStr() without a hierarchy does not return an error")
	}
}

func TestExtendedTableMetadataUniqueID(t *testing.T) {
	cases := map[string]string{
		"":  "google.compute.instances",
		"i": "i",
	}
	for alias, want := range cases {
		ex := newMetadata(newIDs(), alias)
		if got := ex.GetAlias(); got != alias {
			t.Errorf("GetAlias() = %q, want %q", got, alias)
		}
		if got := ex.GetUniqueID(); got != want {
			t.Errorf("GetUniqueID() with alias %q = %q, want %q", alias, got, want)
		}
		if got := ex.GetQueryUniqueID(); got != want {
			t.Errorf("GetQueryUniqueID() with alias %q = %q, want %q", alias, got, want)
		}
	}
}

func TestExtendedTableMetadataTableKind(t *testing.T) {
	physical, materialized := newIDs(), newIDs()
	physical.SetIsPhysicalTable(true)
	materialized.SetIsMaterializedView(true)
	cases := map[string]struct {
		ex               tablemetadata.ExtendedTableMetadata
		wantPhysical     bool
		wantMaterialized bool
	}{
		"no hierarchy":      {tablemetadata.NewExtendedTableMetadata(nil, "", ""), false, false},
		"no identifiers":    {newMetadata(nil, ""), false, false},
		"provider resource": {newMetadata(newIDs(), ""), false, false},
		"physical table":    {newMetadata(physical, ""), true, false},
		"materialized view": {newMetadata(materialized, ""), false, true},
	}
	for name, tc := range cases {
		if got := tc.ex.IsPhysicalTable(); got != tc.wantPhysical {
			t.Errorf("%s: IsPhysicalTable() = %v, want %v", name, got, tc.wantPhysical)
		}
		if got := tc.ex.IsMaterializedView(); got != tc.wantMaterialized {
			t.Errorf("%s: IsMaterializedView() = %v, want %v", name, got, tc.wantMaterialized)
		}
	}
}

func TestExtendedTableMetadataSetters(t *testing.T) {
	ho := tablemetadata.NewHeirarchyObjects(newIDs(), false)
	ex := tablemetadata.NewExtendedTableMetadata(ho, "input_table", "")
	if ex.GetHeirarchyObjects() != ho {
		t.Error("GetHeirarchyObjects() does not return the hierarchy of the constructor")
	}
	if ex.IsLocallyExecutable() {
		t.Error("IsLocallyExecutable() is true for new metadata")
	}

	if ex.IsOnClauseHoistable() {
		t.Error("IsOnClauseHoistable() is true for new metadata")
	}
	ex.SetIsOnClauseHoistable(true)
	if !ex.IsOnClauseHoistable() {
		t.Error("IsOnClauseHoistable() is false after it is set to true")
	}

	if got := ex.GetSelectItemsKey(); got != "" {
		t.Errorf("GetSelectItemsKey() = %q for new metadata", got)
	}
	ex.SetSelectItemsKey("$.items")
	if got := ex.GetSelectItemsKey(); got != "$.items" {
		t.Errorf("GetSelectItemsKey() = %q, want %q", got, "$.items")
	}

	if _, ok := ex.GetIndirect(); ok {
		t.Error("GetIndirect() is true for new metadata")
	}
	indirect := newIndirect(t)
	if ex.WithIndirect(indirect) != ex {
		t.Error("WithIndirect() does not return the same metadata")
	}
	if got, ok := ex.GetIndirect(); !ok || got != indirect {
		t.Errorf("GetIndirect() = %v, %v, want the indirect that was set", got, ok)
	}
}

func newIndirect(t *testing.T) astindirect.Indirect {
	t.Helper()
	indirect, err := astindirect.NewViewIndirect(internaldto.NewViewDTO("v", "select 1"))
	if err != nil {
		t.Fatalf("NewViewIndirect() error = %v", err)
	}
	return indirect
}

func TestExtendedTableMetadataClone(t *testing.T) {
	original := newMetadata(newIDs(), "i").WithIndirect(newIndirect(t))
	original.SetSelectItemsKey("$.items")
	original.SetSQLDataSource(&stubSQLDataSource{})
	original.SetIsOnClauseHoistable(true)

	clone := original.Clone()
	if clone == original {
		t.Fatal("Clone() returns the same object")
	}
	if !clone.Equals(original) || !original.Equals(clone) {
		t.Error("the clone is not equal to the original")
	}

	clone.SetSelectItemsKey("$.other")
	if got := original.GetSelectItemsKey(); got != "$.items" {
		t.Errorf("a change to the clone changes the original: GetSelectItemsKey() = %q", got)
	}
	if clone.Equals(original) {
		t.Error("the clone is equal to the original after a change")
	}
}

func TestExtendedTableMetadataEquals(t *testing.T) {
	ho := tablemetadata.NewHeirarchyObjects(newIDs(), false)
	base := func() tablemetadata.ExtendedTableMetadata {
		return tablemetadata.NewExtendedTableMetadata(ho, "input_table", "i")
	}
	if !base().Equals(base()) {
		t.Error("Equals() is false for the same values")
	}

	selectItemsKey, hoistable, sqlDataSource := base(), base(), base()
	selectItemsKey.SetSelectItemsKey("$.items")
	hoistable.SetIsOnClauseHoistable(true)
	sqlDataSource.SetSQLDataSource(&stubSQLDataSource{})
	different := map[string]tablemetadata.ExtendedTableMetadata{
		"hierarchy":        newMetadata(newIDs(), "i"),
		"input table name": tablemetadata.NewExtendedTableMetadata(ho, "other_table", "i"),
		"alias":            tablemetadata.NewExtendedTableMetadata(ho, "input_table", "j"),
		"indirect":         base().WithIndirect(newIndirect(t)),
		"select items key": selectItemsKey,
		"on clause":        hoistable,
		"SQL data source":  sqlDataSource,
		"implementation":   foreignMetadata{base()},
		"nil":              nil,
	}
	for name, other := range different {
		if base().Equals(other) {
			t.Errorf("Equals() is true for a different value: %s", name)
		}
	}
}
