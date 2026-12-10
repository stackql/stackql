package mcpbackend

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/sirupsen/logrus"
	"github.com/stackql/stackql/internal/stackql/handler"
	"github.com/stackql/stackql/pkg/mcp_server"
	"github.com/stackql/stackql/pkg/mcp_server/dto"
)

type stackqlMCPReverseProxyService struct {
	dsn          string
	handlerCtx   handler.HandlerContext
	logger       *logrus.Logger
	db           *sql.DB
	interrogator StackqlInterrogator
	serverInfo   serverBuildInfo
}

func NewStackqlMCPReverseProxyService(
	dsn string,
	db *sql.DB,
	handlerCtx handler.HandlerContext,
	logger *logrus.Logger,
	serverInfo serverBuildInfo,
) (mcp_server.Backend, error) {
	if logger == nil {
		logger = logrus.New()
		logger.SetLevel(logrus.InfoLevel)
	}
	if handlerCtx == nil {
		return nil, fmt.Errorf("handler context is nil")
	}
	return &stackqlMCPReverseProxyService{
		dsn:          dsn,
		interrogator: NewSimpleStackqlInterrogator(),
		logger:       logger,
		handlerCtx:   handlerCtx,
		db:           db,
		serverInfo:   serverInfo,
	}, nil
}

func (b *stackqlMCPReverseProxyService) Ping(_ context.Context) error {
	return nil
}

func (b *stackqlMCPReverseProxyService) Close() error {
	return nil
}

func (b *stackqlMCPReverseProxyService) ServerInfo(_ context.Context, _ any) (dto.ServerInfoOutput, error) {
	mode := b.serverInfo.mode()
	return dto.ServerInfoOutput{
		Version:          b.serverInfo.version(),
		Commit:           b.serverInfo.commit(),
		BuildDate:        b.serverInfo.buildDate(),
		Platform:         b.serverInfo.platform(),
		Transport:        b.serverInfo.transport(),
		SQLBackend:       b.serverInfo.sqlBackend(),
		ProviderRegistry: b.serverInfo.providerRegistry(),
		Mode:             mode,
		ReadOnly:         mode == modeReadOnly,
	}, nil
}

// ExecQuery returns {timestamp, rows_affected?, last_insert_id?} -- the keys
// the standard database/sql Exec result exposes.  The primary
// orchestrator-backed backend returns {messages, timestamp} instead.  Robot
// assertions that target both backends must rely only on `timestamp`, which
// both shapes carry.
func (b *stackqlMCPReverseProxyService) ExecQuery(ctx context.Context, query string) (map[string]any, error) {
	r, sqlErr := b.db.ExecContext(ctx, query)
	if sqlErr != nil {
		return nil, sqlErr
	}
	rowsAffected, rowsAffectedErr := r.RowsAffected()
	lastInsertID, lastInsertIDErr := r.LastInsertId()
	rv := map[string]any{}
	if rowsAffectedErr == nil {
		rv["rows_affected"] = rowsAffected
	}
	if lastInsertIDErr == nil {
		rv["last_insert_id"] = lastInsertID
	}
	rv["timestamp"] = nowTimestamp()
	return rv, nil
}

func (b *stackqlMCPReverseProxyService) ValidateQuery(ctx context.Context, query string) ([]map[string]any, error) {
	explainQuery, err := explainStatement(query)
	if err != nil {
		return nil, err
	}
	return b.query(ctx, explainQuery, unlimitedRowLimit)
}

// ReloadCredentials is unsupported here: queries execute in the remote
// stackql server, whose environment this proxy process cannot mutate.
func (b *stackqlMCPReverseProxyService) ReloadCredentials(
	_ context.Context,
	_ dto.CredentialsReloadInput,
) (dto.CredentialsReloadDTO, error) {
	return dto.CredentialsReloadDTO{},
		fmt.Errorf("reload_credentials is not supported for the reverse_proxy backend; " +
			"reload credentials on the backing stackql server instead")
}

//nolint:gocognit,funlen // acceptable
func (b *stackqlMCPReverseProxyService) query(ctx context.Context, query string, rowLimit int) ([]map[string]any, error) {
	r, sqlErr := b.db.QueryContext(ctx, query)
	if sqlErr != nil {
		return nil, sqlErr
	}
	rowsErr := r.Err()
	if rowsErr != nil {
		return nil, rowsErr
	}
	defer r.Close() //nolint:errcheck // TODO: investigate
	columnTypes, err := r.ColumnTypes()
	if err != nil {
		return nil, err
	}

	count := len(columnTypes)
	var finalRows []map[string]any

	rowCount := 0
	for r.Next() {
		if rowLimit > 0 && rowCount >= rowLimit {
			break
		}
		rowCount++
		scanArgs := make([]interface{}, count)

		for i, v := range columnTypes {
			switch v.DatabaseTypeName() {
			case "VARCHAR", "TEXT", "UUID", "TIMESTAMP":
				scanArgs[i] = new(sql.NullString)
			case "BOOL":
				scanArgs[i] = new(sql.NullBool)
			case "INT4":
				scanArgs[i] = new(sql.NullInt64)
			default:
				scanArgs[i] = new(sql.NullString)
			}
		}

		scanErr := r.Scan(scanArgs...)
		if scanErr != nil {
			return nil, scanErr
		}

		masterData := map[string]any{}
		for i, v := range columnTypes {
			if z, ok := (scanArgs[i]).(*sql.NullBool); ok {
				masterData[v.Name()] = nullableValue(z.Valid, z.Bool)
				continue
			}
			if z, ok := (scanArgs[i]).(*sql.NullString); ok {
				masterData[v.Name()] = nullableValue(z.Valid, z.String)
				continue
			}
			if z, ok := (scanArgs[i]).(*sql.NullInt64); ok {
				masterData[v.Name()] = nullableValue(z.Valid, z.Int64)
				continue
			}
			if z, ok := (scanArgs[i]).(*sql.NullFloat64); ok {
				masterData[v.Name()] = nullableValue(z.Valid, z.Float64)
				continue
			}
			if z, ok := (scanArgs[i]).(*sql.NullInt32); ok {
				masterData[v.Name()] = nullableValue(z.Valid, z.Int32)
				continue
			}
			masterData[v.Name()] = scanArgs[i]
		}
		finalRows = append(finalRows, masterData)
	}
	// Next also stops on cancellation, which must not read as a short result.
	if iterErr := r.Err(); iterErr != nil {
		return nil, iterErr
	}
	return finalRows, nil
}

// nullableValue maps SQL NULL to nil so it serialises as JSON null rather
// than the scanned type's zero value.
func nullableValue(valid bool, v any) any {
	if !valid {
		return nil
	}
	return v
}

// RunQueryJSON returns rows only: this backend reaches the engine over the
// PostgreSQL wire protocol via database/sql, which carries no channel for the
// engine's per-statement messages (they surface on the backing server's
// notice/stderr streams).  See content/instructions/06-errors.md.
func (b *stackqlMCPReverseProxyService) RunQueryJSON(
	ctx context.Context,
	input dto.QueryJSONInput,
) (dto.QueryResultDTO, error) {
	rows, err := b.query(ctx, input.SQL, input.RowLimit)
	if err != nil {
		return dto.QueryResultDTO{}, err
	}
	if rows == nil {
		// SDK schema validation on QueryResultDTO.Rows rejects null.
		rows = []map[string]any{}
	}
	return dto.QueryResultDTO{Rows: rows}, nil
}

func (b *stackqlMCPReverseProxyService) DescribeMethod(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetDescribeMethod(hI)
	if qErr != nil {
		return nil, qErr
	}
	return b.query(ctx, q, unlimitedRowLimit)
}

func (b *stackqlMCPReverseProxyService) ListProviders(ctx context.Context) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowProviders(dto.HierarchyInput{}, "")
	if qErr != nil {
		return nil, qErr
	}
	return b.query(ctx, q, unlimitedRowLimit)
}

func (b *stackqlMCPReverseProxyService) ListServices(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowServices(hI, "")
	if qErr != nil {
		return nil, qErr
	}
	return b.query(ctx, q, hI.RowLimit)
}

func (b *stackqlMCPReverseProxyService) ListResources(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowResources(hI, "")
	if qErr != nil {
		return nil, qErr
	}
	return b.query(ctx, q, hI.RowLimit)
}

func (b *stackqlMCPReverseProxyService) ListMethods(ctx context.Context, hI dto.HierarchyInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetShowMethods(hI)
	if qErr != nil {
		return nil, qErr
	}
	return b.query(ctx, q, hI.RowLimit)
}

func (b *stackqlMCPReverseProxyService) ListRegistry(ctx context.Context, input dto.RegistryInput) ([]map[string]interface{}, error) {
	q, qErr := b.interrogator.GetRegistryList(input.Provider)
	if qErr != nil {
		return nil, qErr
	}
	return b.query(ctx, q, unlimitedRowLimit)
}

func (b *stackqlMCPReverseProxyService) PullProvider(ctx context.Context, input dto.RegistryInput) (map[string]any, error) {
	q, qErr := b.interrogator.GetRegistryPull(input.Provider, input.Version)
	if qErr != nil {
		return nil, qErr
	}
	return b.ExecQuery(ctx, q)
}
