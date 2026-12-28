/*
Copyright © 2025 stackql info@stackql.io

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package cmd

import (
	"crypto/tls"
	"errors"

	"github.com/spf13/cobra"
	"github.com/stackql/stackql/internal/stackql/driver"
	"github.com/stackql/stackql/internal/stackql/entryutil"
	"github.com/stackql/stackql/internal/stackql/iqlerror"
	"github.com/stackql/stackql/internal/stackql/psqlwire"
	"github.com/stackql/stackql/pkg/mcp_server"
)

const MIN = 1
const MAX = 100

const DEFAULT_PORT_NO = 3406 //nolint:revive,stylecheck // legacy

//nolint:gochecknoglobals // cobra pattern
var srvCmd = &cobra.Command{
	Use:   "srv",
	Short: "run postgres wire server",
	Long: `
	Run a PostgreSQL wire protocol server.
	Supports client connections from psql and all manner or libs.
  `,
	//nolint:revive // acceptable for now
	Run: func(cmd *cobra.Command, args []string) {
		var mcpCfg *mcp_server.Config
		if mcpServerType != "" {
			var configErr error
			mcpCfg, configErr = loadMCPConfig()
			iqlerror.PrintErrorAndExitOneIfError(configErr)
		}
		flagErr := dependentFlagHandler(&runtimeCtx)
		iqlerror.PrintErrorAndExitOneIfError(flagErr)
		inputBundle, err := entryutil.BuildInputBundle(runtimeCtx)
		iqlerror.PrintErrorAndExitOneIfError(err)
		handlerCtx, err := entryutil.BuildHandlerContext(runtimeCtx, nil, queryCache, inputBundle, false)
		iqlerror.PrintErrorAndExitOneIfError(err)
		requireMTLS, err := cmd.Flags().GetBool("require-mtls")
		iqlerror.PrintErrorAndExitOneIfError(err)
		if requireMTLS {
			manager := handlerCtx.GetAccessManager()
			if manager == nil || manager.Mode() != "mtls" || mcpCfg == nil ||
				mcpCfg.GetServerTransport() != "http" || mcpServerType != "http" {
				iqlerror.PrintErrorAndExitOneIfError(errors.New("require-mtls requires mTLS IAM, PostgreSQL TLS and MCP HTTPS"))
			}
			_, err = tls.LoadX509KeyPair(mcpCfg.Server.TLSCertFile, mcpCfg.Server.TLSKeyFile)
			iqlerror.PrintErrorAndExitOneIfError(err)
		}
		sbe := driver.NewStackQLDriverFactory(handlerCtx, runtimeCtx.PGSrvIsDebugNoticesEnabled)
		var server psqlwire.IWireServer
		if manager := handlerCtx.GetAccessManager(); manager != nil {
			server, err = psqlwire.NewAuthenticatedServer(sbe, runtimeCtx, manager)
		} else {
			server, err = psqlwire.MakeWireServer(sbe, runtimeCtx)
		}
		iqlerror.PrintErrorAndExitOneIfError(err)
		if mcpServerType != "" {
			go runMCPServer(handlerCtx.Clone(), mcpCfg)
		}
		iqlerror.PrintErrorAndExitOneIfError(server.Serve())
	},
}
