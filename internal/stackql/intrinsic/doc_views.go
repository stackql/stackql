package intrinsic

import (
	"fmt"
	"strings"

	"github.com/stackql-labs/omnisdk/pkg/docparse/aot"
	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql-labs/omnisdk/pkg/sqlfn"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
)

// expandDocumentViews substitutes provider document views before the normal
// SDK planner runs. A single FROM view is inlined directly; views referenced
// inside joins are expanded by expandJoinedDocumentViews. SQL expressions remain
// AST nodes and are evaluated by the same configured backend as ordinary
// projections. No view is executed while planning.
func expandDocumentViews(
	ctx queryContext,
	original *sqlparser.Select,
	current string,
) (*sqlparser.Select, error) {
	node := original
	seen := map[string]bool{}
	for depth := 0; depth < 16; depth++ {
		if len(node.From) != 1 {
			return expandJoinedDocumentViews(ctx, node, current)
		}
		table, ok := node.From[0].(*sqlparser.AliasedTableExpr)
		if !ok {
			return expandJoinedDocumentViews(ctx, node, current)
		}
		name, ok := table.Expr.(sqlparser.TableName)
		if !ok {
			return node, nil
		}
		bindings := viewLiteralBindings(node.Where, table.As.GetRawVal(), name.Name.GetRawVal())
		view, err := resolveDocumentView(ctx, name, current, bindings)
		if err != nil || view == nil {
			return node, err
		}
		if seen[view.key] {
			return nil, fmt.Errorf("document view cycle at %s", view.key)
		}
		seen[view.key] = true
		// Clone the caller before replacing any AST references.
		clone, err := sqlparser.Parse(statementSQL(node))
		if err != nil {
			return nil, err
		}
		node = clone.(*sqlparser.Select) //nolint:errcheck // Root SELECT type is preserved.
		alias := table.As.GetRawVal()
		if alias == "" {
			alias = name.Name.GetRawVal()
		}
		node, err = inlineDocumentView(node, view.projection, alias, view.inputs...)
		if err != nil {
			return nil, fmt.Errorf("view %s: %w", view.key, err)
		}
	}
	return nil, fmt.Errorf("document views exceed the expansion depth bound")
}

// resolvedDocumentView is the parsed variant of a provider view selected for
// the supplied bindings.
type resolvedDocumentView struct {
	key        string
	projection *sqlparser.Select
	inputs     []string
}

// resolveDocumentView returns nil without error when the table is not a
// provider document view.
func resolveDocumentView(
	ctx queryContext,
	name sqlparser.TableName,
	current string,
	bindings map[string]*sqlparser.ComparisonExpr,
) (*resolvedDocumentView, error) {
	bundle, isDoc := docProvider(resolveProvider(name.QualifierSecond.GetRawVal(), current))
	// Analyzer-owned handles have no provider document or resource view.
	if !isDoc || bundle == "omni_relations" {
		return nil, nil //nolint:nilnil // Absence of a view is not an error.
	}
	service, resource := name.Qualifier.GetRawVal(), name.Name.GetRawVal()
	root, err := docRoot(ctx, bundle)
	if err != nil {
		return nil, err
	}
	opts, err := documentOptions(ctx)
	if err != nil {
		return nil, err
	}
	view, exists, err := omnisdk.DocView(clientCall(ctx), root, providerBundle(ctx, bundle), service, resource, opts...)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil //nolint:nilnil // Absence of a view is not an error.
	}
	key := bundle + "." + service + "." + resource
	dialect, err := backendDialect(ctx)
	if err != nil {
		return nil, err
	}
	ddl, viewInputs, err := viewSQL(view, dialect.catalogue(), bindings)
	if err != nil {
		return nil, fmt.Errorf("view %s: %w", key, err)
	}
	stmt, err := sqlparser.Parse(ddl)
	if err != nil {
		return nil, fmt.Errorf("view %s: %w", key, err)
	}
	projection, ok := stmt.(*sqlparser.Select)
	if !ok {
		return nil, fmt.Errorf("view %s must declare a SELECT", key)
	}
	if canonical := providerBundle(ctx, bundle); canonical != bundle {
		projection = scopeProviderView(projection, bundle, canonical)
	}
	if len(projection.GroupBy) > 0 || projection.Having != nil || projection.Distinct ||
		projection.Limit != nil || len(projection.OrderBy) > 0 {
		return nil, fmt.Errorf("view %s requires a separate relational staging boundary", key)
	}
	return &resolvedDocumentView{key: key, projection: projection, inputs: viewInputs}, nil
}

func viewSQL(
	view aot.View, dialect sqlfn.Dialect, bindings map[string]*sqlparser.ComparisonExpr,
) (string, []string, error) {
	target := "sqlite3"
	if dialect == sqlfn.Postgres {
		target = "postgres"
	}
	for depth := 0; depth < 16; depth++ {
		matches, err := matchViewPredicate(view.Predicate(), target, bindings)
		if err != nil {
			return "", nil, err
		}
		if matches {
			return view.DDL(), viewRequiredParams(view.Predicate()), nil
		}
		next, ok := view.Fallback()
		if !ok {
			return "", nil, fmt.Errorf("no view for SQL dialect %s", target)
		}
		view = next
	}
	return "", nil, fmt.Errorf("view fallback exceeds the depth bound")
}

//nolint:errcheck,govet,gocognit,gocyclo,nestif,cyclop,funlen // AST rewriting keeps these cases together.
func inlineDocumentView(node, view *sqlparser.Select, alias string, inputs ...string) (*sqlparser.Select, error) {
	columns, err := viewColumns(view)
	if err != nil {
		return nil, err
	}
	rewrite := func(expr sqlparser.SQLNode) sqlparser.SQLNode {
		return sqlparser.Rewrite(expr, func(c *sqlparser.Cursor) bool {
			col, ok := c.Node().(*sqlparser.ColName)
			if !ok {
				return true
			}
			qualifier := col.Qualifier.Name.GetRawVal()
			if qualifier != "" && qualifier != alias {
				return false
			}
			if replacement, ok := columns[col.Name.GetRawVal()]; ok {
				c.Replace(replacement)
			}
			return false
		}, nil)
	}
	selections := sqlparser.SelectExprs{}
	for _, selection := range node.SelectExprs {
		if star, ok := selection.(*sqlparser.StarExpr); ok {
			if qualifier := star.TableName.Name.GetRawVal(); qualifier != "" && qualifier != alias {
				return nil, fmt.Errorf("unknown view star qualifier %s", qualifier)
			}
			selections = append(selections, view.SelectExprs...)
			continue
		}
		selected, ok := selection.(*sqlparser.AliasedExpr)
		if !ok {
			return nil, fmt.Errorf("unsupported view projection")
		}
		if col, ok := selected.Expr.(*sqlparser.ColName); ok && selected.As.GetRawVal() == "" {
			selected.As = col.Name
		}
		selected.Expr = rewrite(selected.Expr).(sqlparser.Expr)
		selections = append(selections, selected)
	}
	node.SelectExprs = selections
	// Explicit scope/body and declared view inputs override literal defaults;
	// unrelated business predicates remain conjunctive.
	bindings := viewLiteralBindings(node.Where, alias, alias)
	declaredInputs := make(map[string]bool, len(inputs))
	for _, name := range inputs {
		declaredInputs[name] = true
	}
	if node.Where != nil {
		node.Where.Expr = rewrite(node.Where.Expr).(sqlparser.Expr)
	}
	var strip func(sqlparser.Expr) sqlparser.Expr
	strip = func(expr sqlparser.Expr) sqlparser.Expr {
		if and, ok := expr.(*sqlparser.AndExpr); ok {
			lhs, rhs := strip(and.Left), strip(and.Right)
			return &sqlparser.AndExpr{Left: lhs, Right: rhs}
		}
		if compare, ok := expr.(*sqlparser.ComparisonExpr); ok && literalViewBinding(compare) {
			if col, ok := compare.Left.(*sqlparser.ColName); ok {
				name := col.Name.GetRawVal()
				if replacement := bindings[name]; replacement != nil &&
					(name == "region" || strings.HasPrefix(name, "data__") || declaredInputs[name]) {
					// Replace only literal inbox bindings. Column-to-column beta
					// dependencies and business predicates retain their meaning.
					bound := *replacement
					bound.Left = col
					return &bound
				}
			}
		}
		return expr
	}
	if view.Where != nil {
		condition := strip(view.Where.Expr)
		if condition != nil {
			if node.Where == nil {
				node.Where = &sqlparser.Where{Type: sqlparser.WhereStr, Expr: condition}
			} else {
				node.Where.Expr = &sqlparser.AndExpr{Left: node.Where.Expr, Right: condition}
			}
		}
	}
	for i, group := range node.GroupBy {
		node.GroupBy[i] = rewrite(group).(sqlparser.Expr)
	}
	if node.Having != nil {
		node.Having.Expr = rewrite(node.Having.Expr).(sqlparser.Expr)
	}
	for _, term := range node.OrderBy {
		term.Expr = rewrite(term.Expr).(sqlparser.Expr)
	}
	node.From = view.From
	return node, nil
}

// viewColumns maps each projected view column name to its expression.
func viewColumns(view *sqlparser.Select) (map[string]sqlparser.Expr, error) {
	columns := map[string]sqlparser.Expr{}
	for _, selection := range view.SelectExprs {
		selected, ok := selection.(*sqlparser.AliasedExpr)
		if !ok {
			return nil, fmt.Errorf("view must name its projected columns")
		}
		name := selected.As.GetRawVal()
		if name == "" {
			if col, isCol := selected.Expr.(*sqlparser.ColName); isCol {
				name = col.Name.GetRawVal()
			}
		}
		if name == "" {
			return nil, fmt.Errorf("view expression must declare an alias")
		}
		if _, duplicate := columns[name]; duplicate {
			return nil, fmt.Errorf("view has duplicate column %s", name)
		}
		columns[name] = selected.Expr
	}
	return columns, nil
}

// View SQL belongs to the host; describe its declared projections without executing it.
func describeDocumentView(ctx queryContext, view aot.View, extended bool) internaldto.ExecutorOutput {
	statement, err := sqlparser.Parse(view.DDL())
	if err != nil {
		return internaldto.NewErroneousExecutorOutput(err)
	}
	node, ok := statement.(*sqlparser.Select)
	if !ok {
		return internaldto.NewErroneousExecutorOutput(fmt.Errorf("view must declare SELECT"))
	}
	columns := make([]column, 0, len(node.SelectExprs))
	for _, expression := range node.SelectExprs {
		selection, isSelection := expression.(*sqlparser.AliasedExpr)
		if !isSelection {
			continue
		}
		name, nameErr := projectionName(selection)
		if nameErr != nil {
			return internaldto.NewErroneousExecutorOutput(nameErr)
		}
		typ := "text"
		if _, bare := selection.Expr.(*sqlparser.ColName); bare {
			typ = "unknown"
		}
		columns = append(columns, column{name: name, dataType: typ})
	}
	return describeDocumentColumns(ctx, columns, extended)
}

func scopeProviderView(view *sqlparser.Select, alias, canonical string) *sqlparser.Select {
	//nolint:errcheck // Root SELECT type is preserved.
	return sqlparser.Rewrite(view, func(cursor *sqlparser.Cursor) bool {
		table, ok := cursor.Node().(sqlparser.TableName)
		if !ok || table.Qualifier.IsEmpty() {
			return true
		}
		provider := strings.TrimPrefix(table.QualifierSecond.GetRawVal(), UnstablePrefix)
		if provider == "" || provider == canonical {
			table.QualifierSecond = sqlparser.NewTableIdent(UnstablePrefix + alias)
			cursor.Replace(table)
		}
		return true
	}, nil).(*sqlparser.Select)
}
