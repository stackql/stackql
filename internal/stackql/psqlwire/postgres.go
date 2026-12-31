package psqlwire

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	wire "github.com/stackql/psql-wire"
	"github.com/stackql/psql-wire/pkg/pglogin"
	"github.com/stackql/psql-wire/pkg/sqlbackend"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/iqlerror"
)

type boundBackend interface {
	sqlbackend.ISQLBackend
	BindPostgres(func(context.Context) context.Context)
}
type oneBackend struct{ backend boundBackend }

func (f oneBackend) NewSQLBackend() (sqlbackend.ISQLBackend, error) { return f.backend, nil }

// The wire server accepts listeners. Give each authenticated connection its
// own backend, replaying only the startup packet after TLS and authentication.
type authenticatedConn struct {
	net.Conn
	startup io.Reader
	closed  chan struct{}
	once    sync.Once
}

func (c *authenticatedConn) Read(p []byte) (int, error) { return c.startup.Read(p) }
func (c *authenticatedConn) Close() error {
	var err error
	c.once.Do(func() { err = c.Conn.Close(); close(c.closed) })
	return err
}

type oneListener struct {
	conn     *authenticatedConn
	accepted bool
}

func (l *oneListener) Addr() net.Addr { return l.conn.LocalAddr() }
func (l *oneListener) Close() error   { return l.conn.Close() }
func (l *oneListener) Accept() (net.Conn, error) {
	if l.accepted {
		<-l.conn.closed
		return nil, net.ErrClosed
	}
	l.accepted = true
	return l.conn, nil
}

func (s *SimpleWireServer) serveProtected(address string) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	const maxHandshakes = 64
	handshakeSlots := make(chan struct{}, maxHandshakes)
	for {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return acceptErr
		}
		select {
		case handshakeSlots <- struct{}{}:
			go func() {
				defer conn.Close()
				var panicErr error // logged by RecoverAsError; the connection just closes
				defer iqlerror.RecoverAsError(&panicErr, "PostgreSQL connection")
				run := s.authenticate(conn)
				<-handshakeSlots
				if run != nil {
					run()
				}
			}()
		default:
			_ = conn.Close()
		}
	}
}
func (s *SimpleWireServer) authenticate(raw net.Conn) func() {
	const timeout = 20 * time.Second
	deadline := time.Now().Add(timeout)
	if raw.SetDeadline(deadline) != nil {
		return nil
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	conf := s.authority.TLSConfig()
	if conf == nil {
		conf = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		conf = conf.Clone()
	}
	conf.Certificates = s.server.Certificates
	if s.server.ClientAuth == tls.RequireAndVerifyClientCert {
		conf.ClientCAs = s.server.ClientCAs
		conf.ClientAuth = tls.RequireAndVerifyClientCert
	}
	conn, packet, login, err := pglogin.StartTLS(ctx, raw, conf)
	if err != nil {
		return nil
	}
	bind, err := accessmanagement.PostgresBinding(ctx, s.authority, login)
	if err != nil {
		login.Reject()
		return nil
	}
	backend, err := s.server.CreateSQLBackend()
	if err != nil {
		return nil
	}
	bound, ok := backend.(boundBackend)
	if !ok {
		return nil
	}
	bound.BindPostgres(bind)
	srv, err := wire.NewServer(wire.SQLBackendFactory(oneBackend{bound}),
		wire.IsCaptureDebug(s.rtCtx.PGSrvIsDebugNoticesEnabled))
	if err != nil || conn.SetDeadline(time.Time{}) != nil {
		return nil
	}
	listener := &oneListener{conn: &authenticatedConn{Conn: conn,
		startup: io.MultiReader(bytes.NewReader(packet), conn), closed: make(chan struct{})}}
	return func() {
		defer srv.Close()
		if serveErr := srv.Serve(listener); serveErr != nil && !errors.Is(serveErr, net.ErrClosed) {
			s.logger.Warn("PostgreSQL connection ended")
		}
	}
}
