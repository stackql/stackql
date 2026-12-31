//nolint:testpackage // These tests exercise the unexported view-expansion helper.
package intrinsic

import (
	"strings"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

func TestInlineDocumentViewPreservesBusinessFiltersAndCallerScope(t *testing.T) {
	outer := parseSelect(t, "select bucket_name from aws.pseudo_s3.buckets where region = 'ap-southeast-2' and bucket_name like 'prod%' order by bucket_name")
	view := parseSelect(t, "select region,json_extract(Properties, '$.BucketName') as bucket_name from aws.cloud_control.resources where region = 'us-east-1' and data__TypeName = 'AWS::S3::Bucket'")
	original := sqlparser.String(outer)
	// The public entry point clones before inlining; exercise that same boundary.
	cloned, err := sqlparser.Parse(original)
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := inlineDocumentView(cloned.(*sqlparser.Select), view, "buckets")
	if err != nil {
		t.Fatal(err)
	}
	result := strings.ReplaceAll(sqlparser.String(expanded), "\"", "")
	for _, want := range []string{"json_extract", "as bucket_name", "aws.cloud_control.resources", "ap-southeast-2", "AWS::S3::Bucket", "prod%"} {
		if !strings.Contains(result, want) {
			t.Fatalf("expanded query lacks %q: %s", want, result)
		}
	}
	if strings.Contains(result, "us-east-1") || strings.Contains(result, "aws.pseudo_s3.buckets") {
		t.Fatal(result)
	}
	if sqlparser.String(outer) != original {
		t.Fatal("view expansion mutated the caller's AST")
	}
}

func TestViewVariantRequiresExplicitInboxInputs(t *testing.T) {
	predicate := `sqlDialect == "sqlite3" && requiredParams == [ "data__Identifier", region ]`
	for _, tc := range []struct {
		query string
		want  bool
	}{
		{"select * from v where data__Identifier = 'one' and region in ('east','west')", true},
		{"select * from v where region = 'east'", false},
		{"select * from v where data__Identifier = 'one' or region = 'east'", false},
		{"select * from v where other.data__Identifier = 'one' and region = 'east'", false},
	} {
		node := parseSelect(t, tc.query)
		got, err := matchViewPredicate(predicate, "sqlite3", viewLiteralBindings(node.Where, "v", "v"))
		if err != nil || got != tc.want {
			t.Fatalf("%s: match=%v err=%v", tc.query, got, err)
		}
	}
}

func TestViewFanoutOverridesLiteralInboxButRetainsDependency(t *testing.T) {
	outer := parseSelect(t, "select region, id from v where region in ('east','west')")
	view := parseSelect(t, "select detail.region, detail.id from p.s.listing listing join p.s.detail detail on detail.id = listing.id and detail.region = listing.region where listing.region in ('old','older') and listing.region = detail.region and listing.data__TypeName = 'kind'")
	expanded, err := inlineDocumentView(outer, view, "v")
	if err != nil {
		t.Fatal(err)
	}
	result := strings.ReplaceAll(sqlparser.String(expanded), "\"", "")
	for _, want := range []string{"detail.region = listing.region", "listing.region = detail.region", "listing.region in ('east', 'west')", "listing.data__TypeName = 'kind'"} {
		if !strings.Contains(result, want) {
			t.Fatalf("missing %s: %s", want, result)
		}
	}
	if strings.Contains(result, "older") {
		t.Fatal(result)
	}
}

func TestInlineDocumentViewOverridesDeclaredBareInputs(t *testing.T) {
	outer := parseSelect(t, "select count(*) as count from p.s.buckets b where b.region = 'east' and b.Identifier = 'caller-bucket'")
	view := parseSelect(t, "select region, Identifier, Properties from p.cloud_control.resource where TypeName = 'AWS::S3::Bucket' and Identifier = '<BucketName>' and region = 'west' and Status = 'ACTIVE'")
	expanded, err := inlineDocumentView(outer, view, "b", "Identifier")
	if err != nil {
		t.Fatal(err)
	}
	result := statementSQL(expanded)
	if strings.Contains(result, "<BucketName>") || strings.Contains(result, "'west'") {
		t.Fatalf("view default survived: %s", result)
	}
	for _, want := range []string{"caller-bucket", "AWS::S3::Bucket", "ACTIVE", "count(*)"} {
		if !strings.Contains(result, want) {
			t.Fatalf("lost %s: %s", want, result)
		}
	}
}

func TestJoinViewBindingsAcceptJoinSuppliedDependencies(t *testing.T) {
	predicate := `requiredParams == [ Identifier ]`
	for _, tc := range []struct {
		query string
		want  bool
	}{
		{"select 1 from p.s.listing l join p.s.detail d on l.name = d.Identifier", true},
		{"select 1 from p.s.listing l join p.s.detail d on d.region = l.region where d.Identifier = 'x'", true},
		{"select 1 from p.s.listing l join p.s.detail d on d.Identifier = d.other", false},
		{"select 1 from p.s.listing l join p.s.detail d on l.name = Identifier", false},
		{"select 1 from p.s.listing l join p.s.detail d on l.name = d.Identifier or d.region = 'x'", false},
	} {
		got, err := matchViewPredicate(predicate, "sqlite3", joinViewBindings(parseSelect(t, tc.query), "d"))
		if err != nil || got != tc.want {
			t.Fatalf("%s: match=%v err=%v", tc.query, got, err)
		}
	}
}

func TestInlineJoinedViewsKeepOptionalSidePredicatesInJoinCondition(t *testing.T) {
	node := parseSelect(t, "select l.region, d.arn from p.s.listing as l left join p.s.detail as d on d.Identifier = l.bucket_name where l.region = 'east'")
	inline := func(alias, ddl string, inputs ...string) {
		t.Helper()
		for _, leaf := range collectJoinedViewLeaves(node.From) {
			if leaf.table.As.GetRawVal() != alias {
				continue
			}
			view := &resolvedDocumentView{key: alias, projection: parseSelect(t, ddl), inputs: inputs}
			if err := inlineJoinedView(node, leaf, view, alias, joinViewBindings(node, alias)); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Fatalf("no leaf aliased %s", alias)
	}
	inline("l", "select region, json_extract(Properties, '$.BucketName') as bucket_name from p.cloud_control.resources where TypeName = 'AWS::S3::Bucket' and region = 'old'")
	inline("d", "select region, json_extract(Properties, '$.Arn') as arn from p.cloud_control.resource where TypeName = 'AWS::S3::Bucket' and Identifier = '<BucketName>' and region = 'west'", "Identifier")
	result := strings.ReplaceAll(statementSQL(node), "\"", "")
	on, where, found := strings.Cut(result, " where ")
	if !found {
		t.Fatal(result)
	}
	for _, want := range []string{"p.cloud_control.resources as l", "p.cloud_control.resource as d", "d.Identifier = json_extract(l.Properties, '$.BucketName')", "d.TypeName = 'AWS::S3::Bucket'", "d.region = 'west'", "json_extract(d.Properties, '$.Arn') as arn"} {
		if !strings.Contains(on, want) {
			t.Fatalf("projection or join condition lacks %q: %s", want, result)
		}
	}
	for _, want := range []string{"l.region = 'east'", "l.TypeName = 'AWS::S3::Bucket'"} {
		if !strings.Contains(where, want) {
			t.Fatalf("where clause lacks %q: %s", want, result)
		}
	}
	if strings.Contains(result, "<BucketName>") || strings.Contains(result, "'old'") || strings.Contains(where, "d.") {
		t.Fatalf("view defaults or optional-side predicates leaked: %s", result)
	}
}

func TestInlineJoinedViewRejectsUnqualifiedStar(t *testing.T) {
	node := parseSelect(t, "select * from p.s.listing as l join p.s.other as o on o.id = l.id")
	leaf := collectJoinedViewLeaves(node.From)[0]
	view := &resolvedDocumentView{key: "l", projection: parseSelect(t, "select region from p.cloud_control.resources")}
	if err := inlineJoinedView(node, leaf, view, "l", nil); err == nil {
		t.Fatal("expected unqualified star over a joined view to be rejected")
	}
}
