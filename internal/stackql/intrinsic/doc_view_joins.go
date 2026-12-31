package intrinsic

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

// joinedViewLeaf is a table reference inside a FROM clause together with the
// join that directly contains it, if any.
type joinedViewLeaf struct {
	table *sqlparser.AliasedTableExpr
	join  *sqlparser.JoinTableExpr
	right bool
}

// expandJoinedDocumentViews inlines every provider document view referenced in
// a FROM clause that is not a single table, typically a join. Each view keeps
// its caller alias: the view's single source table takes that alias, outer
// references to view columns are replaced by the view expressions, and the
// view predicates are conjoined where they preserve the join semantics.
func expandJoinedDocumentViews(
	ctx queryContext,
	original *sqlparser.Select,
	current string,
) (*sqlparser.Select, error) {
	// Only clone when a view is present: some FROM shapes, such as table valued
	// functions in comma joins, do not round trip through the printer.
	found, err := referencesJoinedView(ctx, original, current)
	if err != nil || !found {
		return original, err
	}
	clone, err := sqlparser.Parse(statementSQL(original))
	if err != nil {
		return nil, err
	}
	// Rewrites happen on a clone so the caller's AST is never modified.
	node := clone.(*sqlparser.Select) //nolint:errcheck // Root SELECT type is preserved.
	seen := map[string]bool{}
	for depth := 0; depth < 16; depth++ {
		progressed, passErr := expandJoinedViewPass(ctx, node, current, seen)
		if passErr != nil {
			return nil, passErr
		}
		if !progressed {
			if depth == 0 {
				return original, nil
			}
			return node, nil
		}
	}
	return nil, fmt.Errorf("document views exceed the expansion depth bound")
}

// expandJoinedViewPass inlines every view currently referenced in the FROM
// clause and reports whether any was found.
func expandJoinedViewPass(
	ctx queryContext, node *sqlparser.Select, current string, seen map[string]bool,
) (bool, error) {
	progressed := false
	for _, leaf := range collectJoinedViewLeaves(node.From) {
		name, _ := leaf.table.Expr.(sqlparser.TableName) //nolint:errcheck // Leaves always hold a TableName.
		alias := leaf.table.As.GetRawVal()
		if alias == "" {
			alias = name.Name.GetRawVal()
		}
		bindings := joinViewBindings(node, alias)
		view, err := resolveDocumentView(ctx, name, current, bindings)
		if err != nil {
			return false, err
		}
		if view == nil {
			continue
		}
		if seen[alias+"|"+view.key] {
			return false, fmt.Errorf("document view cycle at %s", view.key)
		}
		seen[alias+"|"+view.key] = true
		if err = inlineJoinedView(node, leaf, view, alias, bindings); err != nil {
			return false, fmt.Errorf("view %s: %w", view.key, err)
		}
		progressed = true
	}
	return progressed, nil
}

func referencesJoinedView(ctx queryContext, node *sqlparser.Select, current string) (bool, error) {
	for _, leaf := range collectJoinedViewLeaves(node.From) {
		name, _ := leaf.table.Expr.(sqlparser.TableName) //nolint:errcheck // Leaves always hold a TableName.
		alias := leaf.table.As.GetRawVal()
		if alias == "" {
			alias = name.Name.GetRawVal()
		}
		view, err := resolveDocumentView(ctx, name, current, joinViewBindings(node, alias))
		if err != nil || view != nil {
			return view != nil, err
		}
	}
	return false, nil
}

func collectJoinedViewLeaves(exprs sqlparser.TableExprs) []joinedViewLeaf {
	var leaves []joinedViewLeaf
	var visit func(sqlparser.TableExpr, *sqlparser.JoinTableExpr, bool)
	visit = func(expr sqlparser.TableExpr, parent *sqlparser.JoinTableExpr, right bool) {
		switch table := expr.(type) {
		case *sqlparser.AliasedTableExpr:
			if _, ok := table.Expr.(sqlparser.TableName); ok {
				leaves = append(leaves, joinedViewLeaf{table: table, join: parent, right: right})
			}
		case *sqlparser.JoinTableExpr:
			visit(table.LeftExpr, table, false)
			visit(table.RightExpr, table, true)
		case *sqlparser.ParenTableExpr:
			for _, inner := range table.Exprs {
				visit(inner, parent, right)
			}
		}
	}
	for _, expr := range exprs {
		visit(expr, nil, false)
	}
	return leaves
}

// joinViewBindings collects unconditional inputs for the view under alias from
// the WHERE clause and every join condition. Literal comparisons bind as they
// do for a single view; equalities against expressions over other tables are
// join dependencies, for example a detail Identifier supplied by a list view.
// Unqualified columns are ambiguous in a join and never bind.
func joinViewBindings(node *sqlparser.Select, alias string) map[string]*sqlparser.ComparisonExpr {
	literals := map[string]*sqlparser.ComparisonExpr{}
	dependencies := map[string]*sqlparser.ComparisonExpr{}
	var visit func(sqlparser.Expr)
	visit = func(expr sqlparser.Expr) {
		if and, ok := expr.(*sqlparser.AndExpr); ok {
			visit(and.Left)
			visit(and.Right)
			return
		}
		if compare, ok := expr.(*sqlparser.ComparisonExpr); ok {
			collectJoinViewBinding(compare, alias, literals, dependencies)
		}
	}
	if node.Where != nil {
		visit(node.Where.Expr)
	}
	for _, join := range joinExprs(node.From) {
		if join.Condition.On != nil {
			visit(join.Condition.On)
		}
	}
	for name, compare := range literals {
		dependencies[name] = compare
	}
	return dependencies
}

func collectJoinViewBinding(
	compare *sqlparser.ComparisonExpr,
	alias string,
	literals, dependencies map[string]*sqlparser.ComparisonExpr,
) {
	if col, isCol := compare.Left.(*sqlparser.ColName); isCol && literalViewBinding(compare) {
		if col.Qualifier.Name.GetRawVal() == alias {
			literals[col.Name.GetRawVal()] = compare
		}
		return
	}
	if compare.Operator != sqlparser.EqualStr {
		return
	}
	for _, pair := range [][2]sqlparser.Expr{{compare.Left, compare.Right}, {compare.Right, compare.Left}} {
		col, isCol := pair[0].(*sqlparser.ColName)
		if !isCol || col.Qualifier.Name.GetRawVal() != alias || referencesAlias(pair[1], alias) {
			continue
		}
		dependencies[col.Name.GetRawVal()] = &sqlparser.ComparisonExpr{
			Operator: sqlparser.EqualStr, Left: col, Right: pair[1],
		}
	}
}

func joinExprs(exprs sqlparser.TableExprs) []*sqlparser.JoinTableExpr {
	var joins []*sqlparser.JoinTableExpr
	var visit func(sqlparser.TableExpr)
	visit = func(expr sqlparser.TableExpr) {
		switch table := expr.(type) {
		case *sqlparser.JoinTableExpr:
			joins = append(joins, table)
			visit(table.LeftExpr)
			visit(table.RightExpr)
		case *sqlparser.ParenTableExpr:
			for _, inner := range table.Exprs {
				visit(inner)
			}
		}
	}
	for _, expr := range exprs {
		visit(expr)
	}
	return joins
}

func referencesAlias(expr sqlparser.Expr, alias string) bool {
	found := false
	_ = sqlparser.Walk(func(node sqlparser.SQLNode) (bool, error) {
		if col, ok := node.(*sqlparser.ColName); ok && col.Qualifier.Name.GetRawVal() == alias {
			found = true
			return false, nil
		}
		return !found, nil
	}, expr)
	return found
}

func inlineJoinedView(
	node *sqlparser.Select,
	leaf joinedViewLeaf,
	view *resolvedDocumentView,
	alias string,
	bindings map[string]*sqlparser.ComparisonExpr,
) error {
	projection := view.projection
	innerName, innerAlias, err := joinedViewSource(projection)
	if err != nil {
		return err
	}
	// Qualify the view's own column references with the caller alias.
	qualify := func(expr sqlparser.SQLNode) sqlparser.SQLNode {
		return sqlparser.Rewrite(expr, func(c *sqlparser.Cursor) bool {
			col, isCol := c.Node().(*sqlparser.ColName)
			if !isCol {
				return true
			}
			if qualifier := col.Qualifier.Name.GetRawVal(); qualifier == "" || qualifier == innerAlias {
				c.Replace(&sqlparser.ColName{
					Name:      col.Name,
					Qualifier: sqlparser.TableName{Name: sqlparser.NewTableIdent(alias)},
				})
			}
			return false
		}, nil)
	}
	for i, selection := range projection.SelectExprs {
		projection.SelectExprs[i] = qualify(selection).(sqlparser.SelectExpr) //nolint:errcheck // Type is preserved.
	}
	if err = rewriteJoinedViewReferences(node, projection, alias); err != nil {
		return err
	}
	var condition sqlparser.Expr
	if projection.Where != nil {
		//nolint:errcheck // Type is preserved.
		condition = bindJoinedViewCondition(qualify(projection.Where.Expr).(sqlparser.Expr), bindings, view.inputs)
	}
	leaf.table.Expr = innerName
	leaf.table.As = sqlparser.NewTableIdent(alias)
	if condition != nil {
		conjoinJoinedViewCondition(node, leaf, condition)
	}
	return nil
}

func joinedViewSource(projection *sqlparser.Select) (sqlparser.TableName, string, error) {
	failure := fmt.Errorf("a joined view must read from a single table")
	if len(projection.From) != 1 {
		return sqlparser.TableName{}, "", failure
	}
	inner, ok := projection.From[0].(*sqlparser.AliasedTableExpr)
	if !ok {
		return sqlparser.TableName{}, "", failure
	}
	name, ok := inner.Expr.(sqlparser.TableName)
	if !ok {
		return sqlparser.TableName{}, "", failure
	}
	if alias := inner.As.GetRawVal(); alias != "" {
		return name, alias, nil
	}
	return name, name.Name.GetRawVal(), nil
}

// rewriteJoinedViewReferences replaces outer references to view columns with
// the view expressions and expands alias.* projections. Other columns of the
// alias keep addressing the view's source table.
//
//nolint:gocognit // AST rewriting keeps these cases together.
func rewriteJoinedViewReferences(node, projection *sqlparser.Select, alias string) error {
	columns, err := viewColumns(projection)
	if err != nil {
		return err
	}
	for _, selection := range node.SelectExprs {
		selected, isAliased := selection.(*sqlparser.AliasedExpr)
		if !isAliased {
			continue
		}
		if col, isCol := selected.Expr.(*sqlparser.ColName); isCol && selected.As.IsEmpty() &&
			col.Qualifier.Name.GetRawVal() == alias {
			selected.As = col.Name
		}
	}
	sqlparser.Rewrite(node, func(c *sqlparser.Cursor) bool {
		col, isCol := c.Node().(*sqlparser.ColName)
		if !isCol {
			return true
		}
		if col.Qualifier.Name.GetRawVal() == alias {
			if replacement, found := columns[col.Name.GetRawVal()]; found {
				c.Replace(replacement)
			}
		}
		return false
	}, nil)
	selections := sqlparser.SelectExprs{}
	for _, selection := range node.SelectExprs {
		star, isStar := selection.(*sqlparser.StarExpr)
		if !isStar || star.TableName.Name.GetRawVal() != alias {
			if isStar && star.TableName.Name.IsEmpty() {
				return fmt.Errorf("SELECT * over a joined view is unsupported; use %s.*", alias)
			}
			selections = append(selections, selection)
			continue
		}
		for _, viewSelection := range projection.SelectExprs {
			column, isColumn := viewSelection.(*sqlparser.AliasedExpr)
			if !isColumn {
				return fmt.Errorf("view must name its projected columns")
			}
			named := *column
			if col, isCol := named.Expr.(*sqlparser.ColName); isCol && named.As.IsEmpty() {
				named.As = col.Name
			}
			selections = append(selections, &named)
		}
	}
	node.SelectExprs = selections
	return nil
}

// bindJoinedViewCondition replaces the view's literal defaults with caller
// inputs, whether literal or supplied by the join.
func bindJoinedViewCondition(
	condition sqlparser.Expr,
	bindings map[string]*sqlparser.ComparisonExpr,
	inputs []string,
) sqlparser.Expr {
	if and, isAnd := condition.(*sqlparser.AndExpr); isAnd {
		return &sqlparser.AndExpr{
			Left:  bindJoinedViewCondition(and.Left, bindings, inputs),
			Right: bindJoinedViewCondition(and.Right, bindings, inputs),
		}
	}
	compare, isCompare := condition.(*sqlparser.ComparisonExpr)
	if !isCompare || !literalViewBinding(compare) {
		return condition
	}
	col, isCol := compare.Left.(*sqlparser.ColName)
	if !isCol {
		return condition
	}
	name := col.Name.GetRawVal()
	replacement := bindings[name]
	if replacement == nil ||
		(name != "region" && !strings.HasPrefix(name, "data__") && !slices.Contains(inputs, name)) {
		return condition
	}
	bound := *replacement
	bound.Left = col
	return &bound
}

func conjoinJoinedViewCondition(node *sqlparser.Select, leaf joinedViewLeaf, condition sqlparser.Expr) {
	if leaf.join != nil && nullSupplyingSide(leaf) {
		if leaf.join.Condition.On == nil {
			leaf.join.Condition.On = condition
		} else {
			leaf.join.Condition.On = &sqlparser.AndExpr{Left: leaf.join.Condition.On, Right: condition}
		}
		return
	}
	if node.Where == nil {
		node.Where = &sqlparser.Where{Type: sqlparser.WhereStr, Expr: condition}
	} else {
		node.Where.Expr = &sqlparser.AndExpr{Left: node.Where.Expr, Right: condition}
	}
}

// nullSupplyingSide reports whether the leaf is the optional side of an outer
// join, where its view predicates must stay in the join condition so that
// preserved rows are not filtered out.
func nullSupplyingSide(leaf joinedViewLeaf) bool {
	join := strings.ToLower(leaf.join.Join)
	switch {
	case strings.Contains(join, "left"):
		return leaf.right
	case strings.Contains(join, "right"):
		return !leaf.right
	}
	return false
}
