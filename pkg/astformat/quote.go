package astformat

import (
	"strings"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

// QuoteStringLiteral renders s as a standard SQL string literal, as accepted by
// SQLite and PostgreSQL (standard_conforming_strings): only the apostrophe is
// special and it is doubled; backslashes and all other characters remain data.
func QuoteStringLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// QuoteIdentifier renders s as a standard SQL delimited identifier, doubling
// any embedded double quote.
func QuoteIdentifier(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// formatBackendStringLiteral writes string literals with backend quoting rules
// instead of the parser's MySQL-style backslash escaping.
func formatBackendStringLiteral(buf *sqlparser.TrackedBuffer, node *sqlparser.SQLVal) bool {
	if node == nil || node.Type != sqlparser.StrVal {
		return false
	}
	buf.WriteString(QuoteStringLiteral(string(node.Val)))
	return true
}
