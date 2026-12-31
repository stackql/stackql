package astformat

import (
	"strings"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/astfuncrewrite"
	"github.com/stackql/stackql/internal/stackql/constants"
)

//nolint:revive // Explicit type declaration removes any ambiguity
var (
	_ sqlparser.NodeFormatter = PostgresSelectExprsFormatter
	//nolint:gochecknoglobals // Convenient to have this as a global variable
	sqliteKeywords map[string]struct{} = map[string]struct{}{
		"commit": {},
		"key":    {},
		"select": {},
	}
)

func PostgresSelectExprsFormatter(buf *sqlparser.TrackedBuffer, node sqlparser.SQLNode) {
	switch node := node.(type) {
	case *sqlparser.ColName:
		formatColName(node, buf)
	case sqlparser.ColIdent:
		formatColIdent(node, buf)
		return
	case *sqlparser.FuncExpr:
		node = postgresJSONExtract(node)
		if strings.ToLower(node.Name.GetRawVal()) == constants.SQLFuncJSONExtractPostgres && len(node.Exprs) > 1 {
			sb := buf
			sb.AstPrintf(
				node,
				"%s(%v%s, %v",
				constants.SQLFuncJSONExtractPostgres,
				node.Exprs[0],
				constants.PostgresJSONCastSuffix,
				node.Exprs[1])
			for _, val := range node.Exprs[2:] {
				sb.AstPrintf(node, ", %v", val)
			}
			sb.AstPrintf(node, ")")
			return
		}
		if strings.ToLower(node.Name.GetRawVal()) == sqlparser.JsonArrayElementsTextStr && len(node.Exprs) >= 1 {
			sb := buf
			sb.AstPrintf(
				node,
				"%s(%v%s",
				sqlparser.JsonArrayElementsTextStr,
				node.Exprs[0],
				constants.PostgresJSONCastSuffix,
			)
			if len(node.Exprs) > 1 {
				for _, val := range node.Exprs[1:] {
					sb.AstPrintf(node, ", %v", val)
				}
			}
			sb.AstPrintf(node, ")")
			return
		}
		node.Format(buf)
		return
	case *sqlparser.GroupConcatExpr:
		sb := buf
		sb.AstPrintf(node, "%s(%v, %s)", constants.SQLFuncGroupConcatPostgres, node.Exprs[0], `','`)
		return
	case *sqlparser.SQLVal:
		if formatBackendStringLiteral(buf, node) {
			return
		}
		node.Format(buf)
		return

	default:
		node.Format(buf)
		return
	}
}

func formatColIdent(node sqlparser.ColIdent, buf *sqlparser.TrackedBuffer) {
	if node.AtCount() > 0 {
		sqlparser.FormatID(buf, node.String(), node.Lowered(), node.AtCount())
		return
	}
	buf.WriteString(QuoteIdentifier(node.String()))
}

func isSqliteKeyword(term string) bool {
	_, ok := sqliteKeywords[strings.ToLower(term)]
	return ok
}

func formatColIdentCaseInsensitive(node sqlparser.ColIdent, buf *sqlparser.TrackedBuffer) {
	if node.AtCount() > 0 {
		sqlparser.FormatID(buf, node.String(), node.Lowered(), node.AtCount())
		return
	}
	if isSqliteKeyword(node.String()) || strings.IndexFunc(node.String(), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
	}) >= 0 {
		buf.WriteString(QuoteIdentifier(node.String()))
		return
	}
	buf.WriteString(node.String())
}

func formatColName(node *sqlparser.ColName, buf *sqlparser.TrackedBuffer) {
	tableNameStr := node.Qualifier.GetRawVal()
	if tableNameStr != "" {
		buf.WriteString(QuoteIdentifier(tableNameStr) + ".")
	}
	formatColIdent(node.Name, buf)
}

func String(node sqlparser.SQLNode, formatter sqlparser.NodeFormatter) string {
	return formattedString(node, formatter)
}

func formattedString(node sqlparser.SQLNode, formatter sqlparser.NodeFormatter) string {
	buf := sqlparser.NewTrackedBuffer(formatter)
	buf.Myprintf("%v", node)
	return buf.String()
}

func postgresJSONExtract(node *sqlparser.FuncExpr) *sqlparser.FuncExpr {
	if !strings.EqualFold(node.Name.GetRawVal(), constants.SQLFuncJSONExtractConformed) {
		return node
	}
	cloned := *node
	rewritten, err := astfuncrewrite.GetPostgresASTFuncRewriter().RewriteFunc(&cloned)
	if err != nil {
		return node
	}
	return rewritten
}
