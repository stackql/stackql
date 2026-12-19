package intrinsic //nolint:testpackage // exercises the unexported document describe path

import (
	"strings"
	"testing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

func TestDescribeExtendedDocumentCarriesColumnDescriptions(t *testing.T) {
	ctx := newStagingTestCtx(t, "https://unused.invalid")
	cases := map[string][]string{
		"describe extended fixture.orgs.members": {
			"login,string,Login name",
			"id,integer,Numeric identifier",
		},
		"describe method extended fixture.orgs.members.list_members": {
			"Numeric identifier",
			"Login name",
		},
	}
	for sql, wants := range cases {
		statement, err := sqlparser.Parse(sql)
		if err != nil {
			t.Fatal(err)
		}
		execute, handled := GeneratePrimitiveFunc(ctx, statement)
		if !handled {
			t.Fatalf("metadata statement was not handled: %s", sql)
		}
		result := renderCSV(t, sql, execute())
		for _, want := range wants {
			if !strings.Contains(result, want) {
				t.Errorf("%s: missing %q in %s", sql, want, result)
			}
		}
	}
}
