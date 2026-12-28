package intrinsic

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

const (
	recursiveMaxIterations = 1024
	recursiveMaxRows       = 100_000
	recursiveMaxRequests   = 10_000
	recursiveMaxDuration   = time.Hour
)

// recursiveRequestLimit is the operator's request budget, or the built-in one.
func recursiveRequestLimit(ctx queryContext) int {
	if limit := ctx.GetRuntimeContext().RecursiveMaxRequests; limit > 0 {
		return limit
	}
	return recursiveMaxRequests
}

type recursiveReadPlan derivedOpener

func (p recursiveReadPlan) Open(ctx omnisdk.ClientContext) (omnisdk.Rows, error) {
	return p(ctx, nil)
}

type frontierContextKey struct{ address string }

func recursiveClause(stmt sqlparser.SelectStatement) *sqlparser.With {
	if first := firstSelect(stmt); first != nil && first.With != nil && first.With.Recursive {
		return first.With
	}
	return nil
}

func planRecursiveRead(ctx queryContext, stmt sqlparser.SelectStatement, current string, depth int,
	inherited map[string]omnisdk.Relation,
) ([]string, derivedOpener, error) {
	cloned, err := sqlparser.Parse(statementSQL(stmt))
	if err != nil {
		return nil, nil, err
	}
	main, ok := cloned.(sqlparser.SelectStatement)
	if !ok || recursiveClause(main) == nil {
		return nil, nil, fmt.Errorf("could not copy the recursive statement")
	}
	clause := recursiveClause(main)
	index, err := findRecursiveDefinition(clause)
	if err != nil {
		return nil, nil, err
	}
	if index < 0 {
		clause.Recursive = false
		return planStatementRead(ctx, main, current, depth+1, inherited)
	}
	definition := clause.CTEs[index]
	address := fmt.Sprintf("%somni_relations.sources.recursive_%d", UnstablePrefix, depth)
	recursion, names, columns, err := planRecursiveDefinition(
		ctx, definition, clause.CTEs[:index], current, depth, address, inherited)
	if err != nil {
		return nil, nil, err
	}
	clause.CTEs = append(clause.CTEs[:index:index], clause.CTEs[index+1:]...)
	if len(clause.CTEs) == 0 {
		firstSelect(main).With = nil
	}
	materialize, err := recursiveMainNeedsReplay(main, definition.Name.GetRawVal())
	if err != nil {
		return nil, nil, err
	}
	if _, err = recursiveReferences(main, definition.Name.GetRawVal(), address); err != nil {
		return nil, nil, err
	}
	if session, configurable := ctx.(interface{ RecursiveMaterialize() bool }); configurable {
		materialize = materialize || session.RecursiveMaterialize()
	}
	var outputs []string
	plan, err := recursion.WithQuery(omnisdk.RecursiveQueryOptions{
		Address: address, Columns: columns, Materialize: materialize, RowsAhead: previewCfg.getRecursiveRowsAhead(),
	}, func(relation omnisdk.Relation) (omnisdk.Plan, error) {
		relations := withRecursiveRelation(inherited, newOrderedRelation(relation, names))
		result, open, planErr := planStatementRead(ctx, main, current, depth+1, relations)
		outputs = result
		if planErr != nil {
			return nil, planErr
		}
		return recursiveReadPlan(open), nil
	})
	if err != nil {
		return nil, nil, err
	}
	return outputs, func(runCtx context.Context, _ map[string]any) (omnisdk.Rows, error) {
		return plan.Open(omnisdk.ClientFromContext(runCtx))
	}, nil
}

// A CTE can be scanned through several references, including through a
// derived CTE. A later recursive term may also reopen its inputs per iteration.
func recursiveMainNeedsReplay(main sqlparser.SelectStatement, name string) (bool, error) {
	directCount, referenceErr := recursiveReferences(main, name, "")
	if referenceErr != nil || directCount != 1 {
		return directCount > 1, referenceErr
	}
	first := firstSelect(main)
	if first == nil || first.With == nil {
		return false, nil
	}
	if first.With.Recursive {
		index, err := findRecursiveDefinition(first.With)
		if err != nil || index >= 0 {
			return index >= 0, err
		}
	}
	clause := first.With
	first.With = nil
	defer func() { first.With = clause }()
	for i, definition := range clause.CTEs {
		alias := definition.Name.GetRawVal()
		references, err := recursiveReferences(main, alias, "")
		if err != nil {
			return true, nil
		}
		for _, later := range clause.CTEs[i+1:] {
			count, laterErr := recursiveReferences(later.Select, alias, "")
			if laterErr != nil {
				return true, nil
			}
			references += count
		}
		if references > 1 {
			return true, nil
		}
	}
	return false, nil
}

func findRecursiveDefinition(clause *sqlparser.With) (int, error) {
	for i, definition := range clause.CTEs {
		count, err := recursiveReferences(definition.Select, definition.Name.GetRawVal(), "")
		if err != nil {
			return -1, err
		}
		if count != 0 {
			return i, nil
		}
	}
	return -1, nil
}

func planRecursiveDefinition(ctx queryContext, definition *sqlparser.CommonTableExpr,
	prior []*sqlparser.CommonTableExpr, current string, depth int, address string,
	inherited map[string]omnisdk.Relation,
) (omnisdk.RecursivePlan, []string, map[string]omnisdk.ColumnType, error) {
	union, ok := definition.Select.(*sqlparser.Union)
	if !ok || len(union.UnionSelects) != 1 || len(union.OrderBy) != 0 || union.Limit != nil || union.Lock != "" {
		return nil, nil, nil, fmt.Errorf("recursive CTE requires an anchor UNION [ALL] a recursive term")
	}
	name := definition.Name.GetRawVal()
	anchor, step := union.FirstStatement, union.UnionSelects[0].Statement
	if count, err := recursiveReferences(anchor, name, ""); err != nil || count != 0 {
		return nil, nil, nil, fmt.Errorf("recursive CTE %s cannot reference itself in the anchor", name)
	}
	if count, err := recursiveReferences(step, name, address); err != nil || count != 1 {
		return nil, nil, nil, fmt.Errorf("recursive CTE %s requires one self-reference in the recursive term", name)
	}
	if err := attachRecursiveScope(anchor, prior); err != nil {
		return nil, nil, nil, err
	}
	if err := attachRecursiveScope(step, prior); err != nil {
		return nil, nil, nil, err
	}
	names, anchorOpen, err := planStatementRead(ctx, anchor, current, depth+1, inherited)
	if err != nil {
		return nil, nil, nil, err
	}
	projected := names
	if len(definition.Columns) != 0 {
		if len(definition.Columns) != len(names) {
			return nil, nil, nil, fmt.Errorf("recursive CTE column count does not match its anchor")
		}
		projected = make([]string, len(names))
		for i, column := range definition.Columns {
			projected[i] = column.GetRawVal()
		}
	}
	columns, err := derivedColumns(projected)
	if err != nil {
		return nil, nil, nil, err
	}
	return compileRecursiveTerms(ctx, current, depth, inherited, address, step, projected, columns,
		renameRecursiveOutput(anchorOpen, names, projected), strings.EqualFold(union.UnionSelects[0].Type, "union all"))
}

func compileRecursiveTerms(ctx queryContext, current string, depth int, inherited map[string]omnisdk.Relation,
	address string, step sqlparser.SelectStatement, names []string, columns map[string]omnisdk.ColumnType,
	anchor derivedOpener, all bool,
) (omnisdk.RecursivePlan, []string, map[string]omnisdk.ColumnType, error) {
	key := frontierContextKey{address}
	openFrontier := func(ctx context.Context, _ map[string]any) (omnisdk.Rows, error) {
		rows, ok := ctx.Value(key).([]omnisdk.Row)
		if !ok {
			return nil, fmt.Errorf("recursive frontier requires an active iteration")
		}
		return &materializedRelationRows{ctx: ctx, rows: rows}, nil
	}
	frontier, err := omnisdk.NewRelation(address, nil, columns, openFrontier)
	if err != nil {
		return nil, nil, nil, err
	}
	stepNames, stepOpen, err := planStatementRead(ctx, step, current, depth+1,
		withRecursiveRelation(inherited, newOrderedRelation(frontier, names)))
	if err != nil {
		return nil, nil, nil, err
	}
	if len(stepNames) != len(names) {
		return nil, nil, nil, fmt.Errorf("recursive CTE terms have different column counts")
	}
	stepOpen = renameRecursiveOutput(stepOpen, stepNames, names)
	var distinct func(omnisdk.Row) (string, error)
	if !all {
		distinct = func(row omnisdk.Row) (string, error) {
			values := make([]any, len(names))
			for i, name := range names {
				values[i] = row[name]
			}
			serialized, marshalErr := json.Marshal(values)
			return string(serialized), marshalErr
		}
	}
	plan, err := omnisdk.NewRecursivePlan(recursiveReadPlan(anchor),
		func(_ context.Context, rows []omnisdk.Row) (omnisdk.Plan, error) {
			return recursiveReadPlan(func(runCtx context.Context, _ map[string]any) (omnisdk.Rows, error) {
				return stepOpen(context.WithValue(runCtx, key, rows), nil)
			}), nil
		}, omnisdk.RecursiveOptions{
			MaxIterations: recursiveMaxIterations, MaxRows: recursiveMaxRows,
			MaxRequests: recursiveRequestLimit(ctx), MaxDuration: recursiveMaxDuration,
		}, distinct)
	return plan, names, columns, err
}

func withRecursiveRelation(
	inherited map[string]omnisdk.Relation, relation omnisdk.Relation,
) map[string]omnisdk.Relation {
	relations := make(map[string]omnisdk.Relation, len(inherited)+1)
	maps.Copy(relations, inherited)
	relations[relation.Address()] = relation
	return relations
}

func attachRecursiveScope(stmt sqlparser.SelectStatement, prior []*sqlparser.CommonTableExpr) error {
	first := firstSelect(stmt)
	if first == nil || first.With != nil {
		return fmt.Errorf("nested WITH in a recursive CTE term is unsupported")
	}
	if len(prior) != 0 {
		first.With = &sqlparser.With{CTEs: prior}
	}
	return nil
}

func recursiveReferences(stmt sqlparser.SelectStatement, name, address string) (int, error) {
	count := 0
	seen := map[*sqlparser.AliasedTableExpr]bool{}
	first := firstSelect(stmt)
	visit := func(node sqlparser.SQLNode) (bool, error) {
		// The outer WITH definitions are traversed separately below.
		if first != nil && first.With != nil && node == first.With {
			return false, nil
		}
		table, ok := node.(*sqlparser.AliasedTableExpr)
		if !ok || seen[table] {
			return true, nil
		}
		seen[table] = true
		target, ok := table.Expr.(sqlparser.TableName)
		if !ok || !target.Qualifier.IsEmpty() || !target.QualifierSecond.IsEmpty() ||
			!strings.EqualFold(target.Name.GetRawVal(), name) {
			return true, nil
		}
		count++
		if address != "" {
			provider, rest, _ := strings.Cut(address, ".")
			service, resource, _ := strings.Cut(rest, ".")
			if table.As.IsEmpty() {
				table.As = target.Name
			}
			table.Expr = sqlparser.TableName{QualifierSecond: sqlparser.NewTableIdent(provider),
				Qualifier: sqlparser.NewTableIdent(service), Name: sqlparser.NewTableIdent(resource)}
		}
		return false, nil
	}
	prior, err := recursiveReferencesInDefinitions(first, name, address)
	if err != nil {
		return 0, err
	}
	err = sqlparser.Walk(visit, stmt)
	return prior + count, err
}

func recursiveReferencesInDefinitions(first *sqlparser.Select, name, address string) (int, error) {
	if first == nil || first.With == nil {
		return 0, nil
	}
	count := 0
	for _, definition := range first.With.CTEs {
		if strings.EqualFold(definition.Name.GetRawVal(), name) {
			return 0, fmt.Errorf("nested CTE cannot shadow recursive name %s", name)
		}
		n, err := recursiveReferences(definition.Select, name, address)
		if err != nil {
			return 0, err
		}
		count += n
	}
	return count, nil
}

type renamedRecursiveRows struct {
	omnisdk.Rows
	from, to []string
}

func (rows *renamedRecursiveRows) Row() omnisdk.Row {
	source := rows.Rows.Row()
	row := make(omnisdk.Row, len(rows.to))
	for i, name := range rows.to {
		row[name] = source[rows.from[i]]
	}
	return row
}

func renameRecursiveOutput(open derivedOpener, from, to []string) derivedOpener {
	return func(ctx context.Context, params map[string]any) (omnisdk.Rows, error) {
		rows, err := open(ctx, params)
		if err != nil {
			return nil, err
		}
		return &renamedRecursiveRows{Rows: rows, from: from, to: to}, nil
	}
}
