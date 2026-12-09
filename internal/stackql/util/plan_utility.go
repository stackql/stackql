package util //nolint:revive // fine for now

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/logging"
	"github.com/stackql/stackql/internal/stackql/parserutil"
	"github.com/stackql/stackql/internal/stackql/typing"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

//nolint:revive,gochecknoglobals // prefer declarative
var (
	defaultColSortArr []string = []string{
		"id",
		"name",
		"description",
	}
	describeRowSortArr []string = []string{
		"id",
		"name",
		"description",
	}
)

func extractExecParams(node *sqlparser.Exec) (map[string]interface{}, error) {
	paramMap := make(map[string]interface{})
	var err error
	for _, varDef := range node.ExecVarDefs {
		key := varDef.ColIdent.GetRawVal()
		switch right := varDef.Val.(type) {
		case *sqlparser.SQLVal:
			paramMap[key] = string(right.Val)
		default:
			return nil, fmt.Errorf("disallowed expression of type '%T' cannot be used for RHS of EXEC parameter", right)
		}
	}
	return paramMap, err
}

func extractInsertParams(
	insert *sqlparser.Insert,
	insertValOnlyRows map[int]map[int]interface{},
) (map[int]map[string]interface{}, error) {
	retVal := make(map[int]map[string]interface{})
	var err error
	if len(insertValOnlyRows) < 1 {
		return nil, fmt.Errorf("cannot insert zero data")
	}
	for i, row := range insertValOnlyRows {
		rowVal := make(map[string]interface{})
		if len(insert.Columns) != len(row) {
			logging.GetLogger().Infoln(fmt.Sprintf("row = %v", row))
			return nil, fmt.Errorf("disparity in fields to insert and supplied data")
		}
		for idx, col := range insert.Columns {
			key := col.GetRawVal()
			val := insertValOnlyRows[i][idx]
			rowVal[key] = val
		}
		retVal[i] = rowVal
	}
	return retVal, err
}

func extractUpdateParams(
	update *sqlparser.Update,
	insertValOnlyRows map[int]map[int]interface{},
) (map[int]map[string]interface{}, error) {
	retVal := make(map[int]map[string]interface{})
	var err error
	if len(insertValOnlyRows) < 1 {
		return nil, fmt.Errorf("cannot insert zero data")
	}
	lookupMap := make(map[string]*sqlparser.ColName)
	var columnOrder []string
	for _, row := range update.Exprs {
		lookupMap[row.Name.GetRawVal()] = row.Name
		columnOrder = append(columnOrder, row.Name.GetRawVal())
	}
	sqlparser.Walk(func(node sqlparser.SQLNode) (bool, error) { //nolint:errcheck // TODO: review
		switch node := node.(type) { //nolint:gocritic // understandable
		case *sqlparser.ComparisonExpr:
			if node.Operator == sqlparser.EqualStr {
				switch l := node.Left.(type) {
				case *sqlparser.ColName:
					key := l.Name.GetRawVal()
					lookupMap[key] = l
					columnOrder = append(columnOrder, key)
					switch r := node.Right.(type) {
					case *sqlparser.SQLVal:
						// val := string(r.Val)
						// paramMap[key] = val
					case *sqlparser.ColName:
						return true, fmt.Errorf("cannot accomodate LHS and RHS col references in update where clause")
					default:
						err = fmt.Errorf("unsupported type on RHS of comparison '%T', FYI LHS type is '%T'", r, l)
						return true, err
					}
				case *sqlparser.FuncExpr:
				default:
					err = fmt.Errorf("failed to analyse left node of comparison")
					return true, err
				}
			}
		}
		return true, err
	}, update.Where)

	sort.Strings(columnOrder)
	for i, valRow := range insertValOnlyRows {
		rowMap := make(map[string]interface{})
		for idx, k := range columnOrder {
			rowMap[k] = valRow[idx]
		}
		retVal[i] = rowMap
	}
	return retVal, err
}

func ExtractSQLNodeParams(
	statement sqlparser.SQLNode,
	insertValOnlyRows map[int]map[int]interface{},
) (map[int]map[string]interface{}, error) {
	switch stmt := statement.(type) {
	case *sqlparser.Exec:
		val, err := extractExecParams(stmt)
		return map[int]map[string]interface{}{0: val}, err
	case *sqlparser.Insert:
		return extractInsertParams(stmt, insertValOnlyRows)
	case *sqlparser.Update:
		return extractUpdateParams(stmt, insertValOnlyRows)
	}
	paramMap := make(map[string]interface{})
	// listParamMap collects IN-list constrained parameters; each list fans out
	// into one parameter set per element (issue #683), as SELECT already does.
	listParamMap := make(map[string][]interface{})
	var err error
	sqlparser.Walk(func(node sqlparser.SQLNode) (bool, error) { //nolint:errcheck // TODO: review
		switch node := node.(type) { //nolint:gocritic // understandable
		case *sqlparser.ComparisonExpr:
			if node.Operator == sqlparser.EqualStr {
				err = harvestEqualityParam(node, paramMap)
				if err != nil {
					return true, err
				}
			}
			if node.Operator == sqlparser.InStr {
				harvestInListParam(node, listParamMap)
			}
		}
		return true, err
	}, statement)
	if err != nil {
		return map[int]map[string]interface{}{0: paramMap}, err
	}
	return expandListParams(paramMap, listParamMap), nil
}

// harvestEqualityParam records a `col = literal` comparison into paramMap.
func harvestEqualityParam(node *sqlparser.ComparisonExpr, paramMap map[string]interface{}) error {
	switch l := node.Left.(type) {
	case *sqlparser.ColName:
		key := l.Name.GetRawVal()
		switch r := node.Right.(type) {
		case *sqlparser.SQLVal:
			paramMap[key] = string(r.Val)
		case sqlparser.BoolVal:
			paramMap[key] = strconv.FormatBool(bool(r))
		case *sqlparser.ColName:
			paramMap[key] = r.Name.GetRawVal()
		default:
			return fmt.Errorf("unsupported type on RHS of comparison '%T', FYI LHS type is '%T'", node.Right, l)
		}
		return nil
	case *sqlparser.FuncExpr:
		return nil
	default:
		return fmt.Errorf("failed to analyse left node of comparison")
	}
}

// harvestInListParam records `col IN (literal, ...)` elements for fan-out (issue #683).
func harvestInListParam(node *sqlparser.ComparisonExpr, listParamMap map[string][]interface{}) {
	l, isCol := node.Left.(*sqlparser.ColName)
	if !isCol {
		return
	}
	tuple, isTuple := node.Right.(sqlparser.ValTuple)
	if !isTuple {
		return
	}
	key := l.Name.GetRawVal()
	for _, element := range tuple {
		if v, isVal := element.(*sqlparser.SQLVal); isVal {
			listParamMap[key] = append(listParamMap[key], string(v.Val))
		}
	}
}

// expandListParams returns the cartesian product of the scalar parameter map
// with any IN-list parameters; with no lists the single scalar set is returned.
func expandListParams(
	paramMap map[string]interface{},
	listParamMap map[string][]interface{},
) map[int]map[string]interface{} {
	rows := []map[string]interface{}{paramMap}
	for key, alternatives := range listParamMap {
		next := make([]map[string]interface{}, 0, len(rows)*len(alternatives))
		for _, row := range rows {
			for _, alternative := range alternatives {
				expanded := make(map[string]interface{}, len(row)+1)
				for rk, rv := range row {
					expanded[rk] = rv
				}
				expanded[key] = alternative
				next = append(next, expanded)
			}
		}
		rows = next
	}
	retVal := make(map[int]map[string]interface{}, len(rows))
	for i, row := range rows {
		retVal[i] = row
	}
	return retVal
}

func TransformSQLRawParameters(input map[string]interface{}, ignoreTuples bool) (map[string]interface{}, error) {
	rv := make(map[string]interface{})
	for k, v := range input {
		switch v := v.(type) {
		case *sqlparser.FuncExpr:
			// JSON() values pass through intact for query param transposition
			// (issue #700); other FuncExprs are evaluated elsewhere (issue #689).
			if isJSONFuncExpr(v) {
				rv[k] = v
			}
			continue
		case parserutil.ParameterMetadata:
			switch t := v.GetVal().(type) { //nolint:gocritic // understandable
			case *sqlparser.FuncExpr:
				if isJSONFuncExpr(t) {
					rv[k] = t
				}
				continue
			}
		}
		r, err := extractRaw(v, ignoreTuples)
		if err != nil {
			return nil, err
		}
		if r == nil {
			continue
		}
		rv[k] = r
	}
	return rv, nil
}

func isJSONFuncExpr(f *sqlparser.FuncExpr) bool {
	return strings.EqualFold(f.Name.GetRawVal(), "JSON")
}

func extractRaw(raw interface{}, ignoreTuples bool) (interface{}, error) {
	switch r := raw.(type) {
	case sqlparser.BoolVal:
		return strconv.FormatBool(bool(r)), nil
	case *sqlparser.SQLVal:
		switch r.Type { //nolint:exhaustive // TODO: review
		case sqlparser.StrVal:
			val := string(r.Val)
			return val, nil
		case sqlparser.IntVal:
			val, err := strconv.Atoi(string(r.Val))
			return val, err
		case sqlparser.FloatVal:
			val := string(r.Val)
			return val, nil
		default:
			val := string(r.Val)
			return val, nil
		}

	case *sqlparser.ColName:
		kr := r.Name.GetRawVal()
		return kr, nil
	case parserutil.ParameterMetadata:
		return extractRaw(r.GetVal(), ignoreTuples)
	default:
		if ignoreTuples {
			//nolint:nilnil // TODO: fix
			return nil, nil
		}
		err := fmt.Errorf("unsupported type on RHS of comparison '%T'", r)
		return "", err
	}
}

func arrangeOrderedColumnRow(
	row map[string]interface{},
	columns []sqldata.ISQLColumn, //nolint:unparam,revive // TODO: review
	columnOrder []string,
	colNumber int,
) []interface{} {
	rowVals := make([]interface{}, colNumber)
	for j := range columnOrder {
		v := row[columnOrder[j]]
		switch u := v.(type) { //nolint:gocritic // shim to excise sqlparser from any-sdk
		case sqlparser.BoolVal:
			v = bool(u)
		}
		rowVals[j] = interfaceToBytes(v, strings.ToLower(columnOrder[j]) == "error")
	}
	return rowVals
}

func DefaultRowSort(rowMap map[string]map[string]interface{}) []string {
	var keys []string
	for k := range rowMap {
		keys = append(keys, k)
	}
	if keys != nil {
		sort.Strings(keys)
		return keys
	}
	return []string{}
}

//nolint:funlen,gocognit // not overly complex
func PrepareResultSet(
	payload internaldto.PrepareResultSetDTO,
) internaldto.ExecutorOutput {
	typCfg := payload.TypCfg
	if payload.Err != nil {
		return internaldto.NewExecutorOutput(
			nil,
			payload.OutputBody,
			nil,
			payload.Msg,
			payload.Err,
		)
	}
	if len(payload.RowMap) == 0 && len(payload.ColumnOrder) == 0 {
		return internaldto.NewExecutorOutput(
			nil,
			payload.OutputBody,
			nil,
			payload.Msg,
			nil,
		)
	}
	if payload.RowSort == nil {
		payload.RowSort = DefaultRowSort
	}

	// infer col count
	var colNumber int
	var sampleRow map[string]interface{}
	if payload.ColumnOrder != nil {
		colNumber = len(payload.ColumnOrder)
	} else {
		for k := range payload.RowMap {
			sampleRow = payload.RowMap[k]
			colNumber = len(sampleRow)
			break
		}
	}

	table := sqldata.NewSQLTable(0, "meta_table")
	columns := make([]sqldata.ISQLColumn, colNumber)
	rows := make([]sqldata.ISQLRow, len(payload.RowMap))

	rowsVisited := make(map[string]bool, len(payload.RowMap))
	//nolint:nestif // understandable
	if payload.ColumnOrder != nil && len(payload.ColumnOrder) > 0 {
		for f := range columns {
			colOID := typCfg.GetDefaultOID()
			if len(columns) == len(payload.ColumnOIDs) {
				colOID = payload.ColumnOIDs[f]
			}
			columns[f] = typCfg.GetPlaceholderColumn(table, payload.ColumnOrder[f], colOID)
		}
		i := 0
		for _, key := range payload.RowSort(payload.RowMap) {
			if !rowsVisited[key] && payload.RowMap[key] != nil {
				rowVals := arrangeOrderedColumnRow(payload.RowMap[key], columns, payload.ColumnOrder, colNumber)
				rows[i] = sqldata.NewSQLRow(rowVals)
				rowsVisited[key] = true
				i++
			}
		}
		for key, row := range payload.RowMap {
			if !rowsVisited[key] {
				rowVals := arrangeOrderedColumnRow(row, columns, payload.ColumnOrder, colNumber)
				rows[i] = sqldata.NewSQLRow(rowVals)
				rowsVisited[key] = true
				i++
			}
		}
	} else {
		colIdx := 0
		payload.ColumnOrder = make([]string, len(sampleRow))
		colSet := make(map[string]bool, len(sampleRow))
		for k := range sampleRow {
			colSet[k] = false
		}
		for _, k := range defaultColSortArr {
			if _, isPresent := sampleRow[k]; isPresent {
				colOID := typCfg.GetDefaultOID()
				if len(columns) == len(payload.ColumnOIDs) {
					colOID = payload.ColumnOIDs[colIdx]
				}
				columns[colIdx] = typCfg.GetPlaceholderColumn(table, k, colOID)
				payload.ColumnOrder[colIdx] = k
				colIdx++
				colSet[k] = true
			}
		}
		for k := range sampleRow {
			if !colSet[k] {
				colOID := typCfg.GetDefaultOID()
				if len(columns) == len(payload.ColumnOIDs) {
					colOID = payload.ColumnOIDs[colIdx]
				}
				columns[colIdx] = typCfg.GetPlaceholderColumn(table, k, colOID)
				payload.ColumnOrder[colIdx] = k
				colIdx++
				colSet[k] = true
			}
		}
		i := 0
		for _, key := range payload.RowSort(payload.RowMap) {
			if !rowsVisited[key] && payload.RowMap[key] != nil {
				rowVals := arrangeOrderedColumnRow(payload.RowMap[key], columns, payload.ColumnOrder, colIdx)
				rows[i] = sqldata.NewSQLRow(rowVals)
				rowsVisited[key] = true
				i++
			}
		}
		for key, row := range payload.RowMap {
			if !rowsVisited[key] {
				rowVals := arrangeOrderedColumnRow(row, columns, payload.ColumnOrder, colIdx)
				rows[i] = sqldata.NewSQLRow(rowVals)
				rowsVisited[key] = true
				i++
			}
		}
	}
	result := sqldata.NewSQLResult(columns, 0, 0, rows)
	return internaldto.NewExecutorOutput(
		NewClosedSQLResultStream(result),
		payload.OutputBody,
		payload.RawRows,
		payload.Msg,
		payload.Err,
	)
}

type closedResultStream struct {
	sqldata.ISQLResultStream
}

func (closedResultStream) Close() error {
	return nil
}

// NewClosedSQLResultStream wraps a single SQL result in a pre-closed stream
// whose Close method is a no-op so callers cannot double-close the underlying
// ChannelSQLResultStream.
func NewClosedSQLResultStream(result sqldata.ISQLResult) sqldata.ISQLResultStream {
	resultStream := sqldata.NewChannelSQLResultStream(result)
	resultStream.Write(result) //nolint:errcheck // buffered channel write for single pre-populated result
	resultStream.Close()
	return closedResultStream{ISQLResultStream: resultStream}
}

func EmptyProtectResultSet(
	rv internaldto.ExecutorOutput,
	columns []string,
	typCfg typing.Config,
) internaldto.ExecutorOutput {
	return emptyProtectResultSet(rv, columns, typCfg)
}

func emptyProtectResultSet(
	rv internaldto.ExecutorOutput,
	columns []string,
	typCfg typing.Config,
) internaldto.ExecutorOutput {
	if rv.GetRawResult().IsNil() {
		table := sqldata.NewSQLTable(0, "meta_table")
		rCols := make([]sqldata.ISQLColumn, len(columns))
		for f := range rCols {
			rCols[f] = typCfg.GetPlaceholderColumn(table, columns[f], typCfg.GetDefaultOID())
		}
		rv.SetSQLResultFn(func() sqldata.ISQLResultStream {
			return sqldata.NewSimpleSQLResultStream(sqldata.NewSQLResult(rCols, 0, 0, nil))
		})
	}
	return rv
}

func DescribeRowSort(payload map[string]map[string]interface{}) []string {
	var rv []string
	alreadyPresent := make(map[string]struct{})
	for _, prirityKey := range describeRowSortArr {
		if _, isPresent := payload[prirityKey]; isPresent {
			rv = append(rv, prirityKey)
			alreadyPresent[prirityKey] = struct{}{}
		}
	}
	var unsortedGeneralKeys []string
	for k := range payload {
		if _, isPresent := alreadyPresent[k]; !isPresent {
			unsortedGeneralKeys = append(unsortedGeneralKeys, k)
			alreadyPresent[k] = struct{}{}
		}
	}
	sort.Strings(unsortedGeneralKeys)
	rv = append(rv, unsortedGeneralKeys...)
	return rv
}

func GetHeaderOnlyResultStream(
	colz []string,
	typCfg typing.Config,
) sqldata.ISQLResultStream {
	table := sqldata.NewSQLTable(0, "table_meta")
	columns := make([]sqldata.ISQLColumn, len(colz))
	for i := range colz {
		columns[i] = typCfg.GetPlaceholderColumn(table, colz[i], typCfg.GetDefaultOID())
	}
	return sqldata.NewSimpleSQLResultStream(sqldata.NewSQLResult(columns, 0, 0, nil))
}
