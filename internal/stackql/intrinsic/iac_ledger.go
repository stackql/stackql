package intrinsic

import (
	"fmt"
	"maps"
	"slices"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
)

// A capability check permits a clear upgrade error with an older published SDK.
type ledgerReader interface {
	Read(omnisdk.ClientContext) ([]omnisdk.Row, error)
}

type ledgerReadPlan struct {
	reader   ledgerReader
	resource string
}

func (p ledgerReadPlan) Open(ctx omnisdk.ClientContext) (omnisdk.Rows, error) {
	rows, err := p.reader.Read(ctx)
	if err != nil {
		return nil, err
	}
	if p.resource != "" {
		selected := make([]omnisdk.Row, 0, 1)
		for _, row := range rows {
			if row["resource_key"] == p.resource {
				selected = append(selected, row)
			}
		}
		rows = selected
	}
	return &materializedRelationRows{ctx: ctx, rows: rows}, nil
}

func ledgerSelectFunc(ctx queryContext, node *sqlparser.Select) func() internaldto.ExecutorOutput {
	relation := relationAddress(iacService, ledgerRelation)
	params, refusal := previewPredicates(node, relation)
	if refusal != nil {
		return refusal
	}
	config, err := iacLedgerConfig(ctx, params, relation)
	if err != nil {
		return refuse(err)
	}
	resource := popPredicate(params, "resource_key")
	if len(params) != 0 {
		return refuse(fmt.Errorf("ledger accepts collection, state and optional resource_key predicates"))
	}
	reader, ok := config.(ledgerReader)
	if !ok {
		return refuse(fmt.Errorf("the Omni dependency needs the read-only ledger capability; upgrade Omni"))
	}
	// Older OmniSDK releases expose rows but do not describe their schema.
	var columns []column
	if schema, hasSchema := reader.(interface {
		ColumnTypes() map[string]omnisdk.ColumnType
	}); hasSchema {
		types := schema.ColumnTypes()
		columns = make([]column, 0, len(types))
		for _, name := range slices.Sorted(maps.Keys(types)) {
			columns = append(columns, column{name: name, dataType: types[name].Type})
		}
	}
	return func() internaldto.ExecutorOutput {
		plan := ledgerReadPlan{reader: reader, resource: resource}
		return streamPlan(ctx, plan, ledgerRelation, node.SelectExprs, columns...)
	}
}
