package intrinsic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/omnistaging"
)

// The host coordinates statement boundaries; provider reads are always SDK plans.
func planStatementRead(
	ctx queryContext, stmt sqlparser.SelectStatement, current string, depth int,
	inherited map[string]omnisdk.Relation,
) ([]string, derivedOpener, error) {
	if depth >= derivedRelationMaxDepth {
		return nil, nil, fmt.Errorf("derived relations exceed nesting bound")
	}
	if recursiveClause(stmt) != nil {
		return planRecursiveRead(ctx, stmt, current, depth, inherited)
	}
	switch node := stmt.(type) {
	case *sqlparser.ParenSelect:
		return planStatementRead(ctx, node.Select, current, depth+1, inherited)
	case *sqlparser.Union:
		return planUnionRead(ctx, node, current, depth+1, inherited)
	case *sqlparser.Select:
		prepared, stored, err := prepareStoredRelations(ctx, node)
		if err != nil {
			return nil, nil, err
		}
		if stored == nil {
			stored = map[string]omnisdk.Relation{}
		}
		for handle, relation := range inherited {
			stored[handle] = relation
		}
		expanded, err := expandDocumentViews(ctx, prepared, current)
		if err != nil {
			return nil, nil, err
		}
		prepared, children, err := resolveDerivedRelations(ctx, expanded, current, depth+1, stored)
		if err != nil {
			return nil, nil, err
		}
		dialect, err := backendDialect(ctx)
		if err != nil {
			return nil, nil, err
		}
		translator := newDocTranslator(current, dialect)
		if err = expandDerivedStars(ctx, prepared, translator, children); err != nil {
			return nil, nil, err
		}
		return planDerivedRead(ctx, prepared, translator, children)
	}
	return nil, nil, fmt.Errorf("unsupported read statement %T", stmt)
}

func planUnionRead(
	ctx queryContext, node *sqlparser.Union, current string, depth int, inherited map[string]omnisdk.Relation,
) ([]string, derivedOpener, error) {
	statements, err := unionReadBranches(node)
	if err != nil {
		return nil, nil, err
	}
	names := make([][]string, len(statements))
	opens := make([]derivedOpener, len(statements))
	for i, statement := range statements {
		names[i], opens[i], err = planStatementRead(ctx, statement, current, depth+1, inherited)
		if err != nil {
			return nil, nil, err
		}
		if i > 0 && len(names[i]) != len(names[0]) {
			return nil, nil, fmt.Errorf("UNION branches have different column counts")
		}
	}
	stream := node.Limit == nil && len(node.OrderBy) == 0
	for _, branch := range node.UnionSelects {
		stream = stream && strings.EqualFold(branch.Type, "union all")
	}
	open := func(runCtx context.Context, _ map[string]any) (omnisdk.Rows, error) {
		if stream {
			return openStreamingUnion(runCtx, names, opens), nil
		}
		return openUnionRead(ctx, runCtx, node, names, opens)
	}
	return names[0], open, nil
}

// A WITH attached to the first SELECT scopes over the full UNION.
func unionReadBranches(node *sqlparser.Union) ([]sqlparser.SelectStatement, error) {
	statements := []sqlparser.SelectStatement{node.FirstStatement}
	first := firstSelect(node.FirstStatement)
	for _, branch := range node.UnionSelects {
		statement := branch.Statement
		if first != nil && first.With != nil {
			cloned, err := sqlparser.Parse(statementSQL(statement))
			if err != nil {
				return nil, err
			}
			var ok bool
			statement, ok = cloned.(sqlparser.SelectStatement)
			if !ok {
				return nil, fmt.Errorf("UNION branch must be a SELECT")
			}
			if scopeErr := attachRecursiveScope(statement, first.With.CTEs); scopeErr != nil {
				return nil, scopeErr
			}
		}
		statements = append(statements, statement)
	}
	return statements, nil
}

func openUnionRead(
	ctx queryContext, runCtx context.Context, node *sqlparser.Union, names [][]string, opens []derivedOpener,
) (omnisdk.Rows, error) {
	manager, err := getStagingManager(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]omnistaging.QueryID, len(opens))
	defer func() {
		for _, id := range ids {
			if id != nil {
				_ = manager.Release(context.WithoutCancel(runCtx), id) // Preserve the query outcome.
			}
		}
	}()
	err = runUnionBranches(runCtx, len(opens), func(branchCtx context.Context, i int) error {
		id, beginErr := manager.Begin(branchCtx)
		if beginErr != nil {
			return beginErr
		}
		ids[i] = id
		return stageUnionBranch(branchCtx, manager, id, names[i], opens[i])
	})
	if err != nil {
		return nil, err
	}
	statements := make([]string, 0, 2*len(ids)-1)
	for i, id := range ids {
		if i > 0 {
			statements = append(statements, strings.ToUpper(node.UnionSelects[i-1].Type))
		}
		statements = append(statements, "SELECT * FROM "+manager.TableName(id))
	}
	formatter := sqlparser.NewTrackedBuffer(ctx.GetASTFormatter())
	formatter.Myprintf("%v%v", node.OrderBy, node.Limit)
	// Table names are generated locally and the suffix is rendered from the parsed SQL AST.
	statement := strings.Join(statements, " ") + formatter.String() // #nosec G202
	db, err := ctx.GetSQLEngine().GetDB()
	if err != nil {
		return nil, err
	}
	result, err := db.QueryContext(runCtx, statement)
	if err != nil {
		return nil, err
	}
	defer result.Close()
	return materializeSQLRows(runCtx, result, names[0], nil)
}

func stageUnionBranch(
	ctx context.Context, manager omnistaging.Manager, id omnistaging.QueryID, names []string, open derivedOpener,
) error {
	rows, err := open(ctx, nil)
	if err != nil {
		return err
	}
	defer rows.Close()
	source := newOmniBatchSource(rows, names, previewCfg.getBatchSize())
	first, err := source.Next(ctx)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	source.pending = first
	if _, err = manager.Stage(ctx, id, stagedColumns(names, first), source); err != nil {
		return err
	}
	return source.terminalErr
}

func statementReadFunc(ctx queryContext, stmt sqlparser.SelectStatement) func() internaldto.ExecutorOutput {
	names, open, err := planStatementRead(ctx, stmt, ctx.GetCurrentProvider(), 0, nil)
	if err != nil {
		return refuse(err)
	}
	return func() internaldto.ExecutorOutput {
		rows, openErr := open(executionContext(ctx), nil)
		if openErr != nil {
			return internaldto.NewErroneousExecutorOutput(openErr)
		}
		batchSize := previewCfg.getBatchSize()
		if recursiveClause(stmt) != nil {
			batchSize = previewCfg.getRecursiveBatchSize()
		}
		stream := &rowStream{rows: rows, batchSize: batchSize, flushInterval: previewCfg.getFlushInterval(),
			table: sqldata.NewSQLTable(0, "union"), typCfg: ctx.GetTypingConfig(), outputs: names}
		primed, readErr := newPrimedStream(stream)
		if readErr != nil {
			return internaldto.NewErroneousExecutorOutput(readErr)
		}
		return internaldto.NewExecutorOutput(primed, nil, nil, nil, nil)
	}
}
