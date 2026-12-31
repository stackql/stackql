package psqlwire

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/stackql/stackql/internal/stackql/accessmanagement"

	"github.com/sirupsen/logrus"
	"github.com/stackql/stackql/internal/stackql/logging"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"gopkg.in/yaml.v2"

	"github.com/stackql/psql-wire/pkg/sqlbackend"

	wire "github.com/stackql/psql-wire"
)

type IWireServer interface {
	Serve() error
}

type SimpleWireServer struct {
	authority accessmanagement.Manager
	logger    *logrus.Logger
	server    *wire.Server
	rtCtx     dto.RuntimeCtx
	tlsCfg    dto.PgTLSCfg
}

func MakeWireServer(sbe sqlbackend.SQLBackendFactory, cfg dto.RuntimeCtx) (IWireServer, error) {
	return newWireServer(sbe, cfg, nil)
}

func NewAuthenticatedServer(sbe sqlbackend.SQLBackendFactory, cfg dto.RuntimeCtx,
	manager accessmanagement.Manager) (IWireServer, error) {
	if manager == nil {
		return nil, fmt.Errorf("PostgreSQL requires a caller verifier")
	}
	return newWireServer(sbe, cfg, manager)
}

func newWireServer(sbe sqlbackend.SQLBackendFactory, cfg dto.RuntimeCtx,
	authority accessmanagement.Manager) (IWireServer, error) {
	if cfg.AccessConfigFile != "" || authority != nil {
		if authority == nil || sbe == nil || cfg.PGSrvRawTLSCfg == "" ||
			authority.Mode() != "mtls" && authority.Mode() != "postgres_scram" {
			return nil, fmt.Errorf("protected PostgreSQL requires TLS and mtls or postgres_scram authentication")
		}
	}
	logger := logging.GetLogger()

	var tlsCfg dto.PgTLSCfg
	var server *wire.Server

	var err error
	pgSrvMiscConfig := make(map[string]interface{})
	if cfg.PGSrvRawSrvCfg != "" {
		err = yaml.Unmarshal([]byte(cfg.PGSrvRawSrvCfg), &pgSrvMiscConfig)
		if err != nil {
			return nil, err
		}
	}
	if cfg.PGSrvRawTLSCfg != "" {
		err = json.Unmarshal([]byte(cfg.PGSrvRawTLSCfg), &tlsCfg)
		if err != nil {
			return nil, err
		}
		server, err = newTLSServer(sbe, tlsCfg, cfg)
	} else {
		server, err = wire.NewServer(append([]wire.OptionFn{
			wire.SQLBackendFactory(sbe),
			wire.SundryConfig(pgSrvMiscConfig),
			wire.IsCaptureDebug(cfg.PGSrvIsDebugNoticesEnabled),
		}, connectionLimits(cfg)...)...)
	}
	if err != nil {
		return nil, err
	}
	return &SimpleWireServer{authority: authority,
		logger: logger,
		rtCtx:  cfg,
		server: server,
		tlsCfg: tlsCfg,
	}, nil
}

// connectionLimits maps the operator's pgsrv admission, deadline and
// statement lifetime settings onto wire server options.
func connectionLimits(cfg dto.RuntimeCtx) []wire.OptionFn {
	return append([]wire.OptionFn{
		wire.MaxConnections(cfg.PGSrvMaxConnections),
		wire.HandshakeTimeout(cfg.PGSrvHandshakeTimeout),
	}, sessionLimits(cfg)...)
}

// sessionLimits are the per-session deadlines, also applied to each
// connection of the protected server.
func sessionLimits(cfg dto.RuntimeCtx) []wire.OptionFn {
	return []wire.OptionFn{
		wire.IdleTimeout(cfg.PGSrvIdleTimeout),
		wire.StatementTimeout(cfg.PGSrvStatementTimeout),
	}
}

func newTLSServer(sbe sqlbackend.SQLBackendFactory, tlsCfg dto.PgTLSCfg, cfg dto.RuntimeCtx) (*wire.Server, error) {
	cert, err := tlsCfg.GetKeyPair()
	if err != nil {
		return nil, err
	}
	certs := []tls.Certificate{cert}
	server, err := wire.NewServer(append([]wire.OptionFn{
		wire.SQLBackendFactory(sbe),
		wire.Certificates(certs),
		wire.Logger(logging.GetLogger()),
	}, connectionLimits(cfg)...)...)
	if err != nil {
		return nil, err
	}
	if len(tlsCfg.ClientCAs) > 0 {
		cp := x509.NewCertPool()
		for _, pemStr := range tlsCfg.ClientCAs {
			var b []byte
			b, err = base64.StdEncoding.DecodeString(pemStr)
			if err != nil {
				return nil, fmt.Errorf("failed to decode Client CA PEM: %w", err)
			}
			ok := cp.AppendCertsFromPEM(b)
			if !ok {
				return nil, fmt.Errorf("failed loading client CA")
			}
		}
		server.ClientCAs = cp
		// The strongest assertion a server can provide, per https://smallstep.com/hello-mtls/doc/server/go
		server.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return server, nil
}

func (sws *SimpleWireServer) Serve() error {
	sws.logger.Info(
		fmt.Sprintf("PostgreSQL server is up and running at [%s:%d]",
			sws.rtCtx.PGSrvAddress,
			sws.rtCtx.PGSrvPort),
	)
	if sws.authority != nil {
		return sws.serveProtected(fmt.Sprintf("%s:%d", sws.rtCtx.PGSrvAddress, sws.rtCtx.PGSrvPort))
	}
	return sws.server.ListenAndServe(fmt.Sprintf("%s:%d", sws.rtCtx.PGSrvAddress, sws.rtCtx.PGSrvPort))
}
