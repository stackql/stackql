package intrinsic_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"

	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/intrinsic"
	"github.com/stackql/stackql/internal/stackql/output"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
	"github.com/stackql/stackql/internal/stackql/typing"
	"github.com/stackql/stackql/pkg/astformat"

	"github.com/stackql/stackql-parser/go/vt/sqlparser"
)

const describedProvider = `id: described
name: described
version: v0.1.0
providerServices:
  things:
    id: things:v0.1.0
    name: things
    preferred: true
    service:
      $ref: described/v0.1.0/services/things.yaml
    title: things API
    version: v0.1.0
config:
  snake_case_aliases: true
`

// gadgets rows carry described camelCase properties; reports rows are a
// self-referencing envelope, for which omnisdk offers no row schema.
const describedService = `openapi: 3.0.3
info:
  title: things API
  version: v0.1.0
servers:
  - url: https://api.described.test
paths:
  /gadgets:
    get:
      operationId: listGadgets
      responses:
        '200':
          description: gadgets
          content:
            application/json:
              schema:
                type: array
                items:
                  type: object
                  properties:
                    gadgetId:
                      type: string
                      description: Gadget identifier
                    displayName:
                      type: string
  /reports:
    get:
      operationId: listReports
      responses:
        '200':
          description: reports
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Report'
components:
  schemas:
    Report:
      type: object
      properties:
        line_items:
          type: array
          description: Nested reports
          items:
            $ref: '#/components/schemas/Report'
  x-stackQL-resources:
    gadgets:
      id: described.things.gadgets
      name: gadgets
      methods:
        list:
          operation:
            $ref: '#/paths/~1gadgets/get'
          request:
            nativeCasing: camel
          response:
            mediaType: application/json
            openAPIDocKey: '200'
      sqlVerbs:
        select:
          - $ref: '#/components/x-stackQL-resources/gadgets/methods/list'
    reports:
      id: described.things.reports
      name: reports
      methods:
        list:
          operation:
            $ref: '#/paths/~1reports/get'
          response:
            mediaType: application/json
            openAPIDocKey: '200'
      sqlVerbs:
        select:
          - $ref: '#/components/x-stackQL-resources/reports/methods/list'
`

// describeCtx serves DESCRIBE from a local registry; no provider is called.
type describeCtx struct {
	engine  sqlengine.SQLEngine
	runtime dto.RuntimeCtx
	typCfg  typing.Config
}

func (c *describeCtx) GetCurrentProvider() string        { return "" }
func (c *describeCtx) SetCurrentProvider(string)         {}
func (c *describeCtx) GetTypingConfig() typing.Config    { return c.typCfg }
func (c *describeCtx) GetRuntimeContext() dto.RuntimeCtx { return c.runtime }
func (c *describeCtx) GetSQLEngine() sqlengine.SQLEngine { return c.engine }
func (c *describeCtx) GetASTFormatter() sqlparser.NodeFormatter {
	return astformat.SQLiteSelectExprsFormatter
}
func (c *describeCtx) GetAuthContext(string) (*dto.AuthCtx, error) {
	return nil, errors.New("no auth configured")
}

func newDescribeCtx(t *testing.T) *describeCtx {
	t.Helper()
	dir := t.TempDir()
	version := filepath.Join(dir, "src", "described", "v0.1.0")
	if err := os.MkdirAll(filepath.Join(version, "services"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"provider.yaml":        describedProvider,
		"services/things.yaml": describedService,
	} {
		if err := os.WriteFile(filepath.Join(version, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sqlBackendRaw := `{"dsn":"file:` + filepath.ToSlash(filepath.Join(dir, "stackql.db")) + `"}`
	sqlCfg, err := dto.GetSQLBackendCfg(sqlBackendRaw)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := sqlengine.NewSQLEngine(sqlengine.Config{DBEngine: sqlCfg.DBEngine, DSN: sqlCfg.GetDSN()})
	if err != nil {
		t.Fatal(err)
	}
	db, err := engine.GetDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	typCfg, err := typing.NewTypingConfig(sqlCfg.GetSQLDialect())
	if err != nil {
		t.Fatal(err)
	}
	intrinsic.Init(`{"unstable":true}`)
	t.Cleanup(func() { intrinsic.Init("") })
	return &describeCtx{
		engine: engine,
		runtime: dto.RuntimeCtx{
			RegistryRaw:      `{"url":"file:` + filepath.ToSlash(filepath.Join(dir, "registry")) + `","verifyConfig":{"nopVerify":true}}`,
			IndirectDepthMax: 5,
			SQLBackendCfgRaw: sqlBackendRaw,
		},
		typCfg: typCfg,
	}
}

func describeCSV(t *testing.T, ctx *describeCtx, sql string) string {
	t.Helper()
	statement, err := sqlparser.Parse(sql)
	if err != nil {
		t.Fatal(err)
	}
	execute, handled := intrinsic.GeneratePrimitiveFunc(ctx, statement)
	if !handled {
		t.Fatalf("metadata statement was not handled: %s", sql)
	}
	out := execute()
	if err = out.GetError(); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	var buf, errBuf bytes.Buffer
	writer, err := output.GetOutputWriter(&buf, &errBuf, internaldto.OutputContext{
		RuntimeContext: dto.RuntimeCtx{OutputFormat: "csv", Delimiter: ","},
		Result:         out.GetSQLResult(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = writer.Write(out.GetSQLResult()); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// DESCRIBE EXTENDED lists the description the response schema carries for
// each property against its surfaced (snake alias) column (#993).
func TestDescribeExtendedCarriesDescriptions(t *testing.T) {
	got := describeCSV(t, newDescribeCtx(t), "describe extended described.things.gadgets")
	want := "name,type,description\ndisplay_name,string,\ngadget_id,string,Gadget identifier\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Without a row schema the columns are still listed; the descriptions stay
// empty even where the document has one.
func TestDescribeExtendedWithoutRowSchema(t *testing.T) {
	got := describeCSV(t, newDescribeCtx(t), "describe extended described.things.reports")
	want := "name,type,description\nline_items,array,\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func (c *describeCtx) GetExecutionContext() context.Context {
	call, err := omnisdk.NewClientContextFactory(omnisdk.ClientOptions{TrustedLocal: true}).NewCall(
		context.Background(), omnisdk.CallBinding{
			Subject: "test", Tenant: "test", Issuer: "test", Method: "test"})
	if err != nil {
		panic(err)
	}
	return call
}
