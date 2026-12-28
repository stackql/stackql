package psqlwire //nolint:testpackage // Exercises the private connection handshake.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql-labs/omnisdk/public/iam"
	"github.com/stackql/psql-wire/pkg/sqlbackend"
	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
	"github.com/xdg-go/scram"
)

type testDB struct {
	sqlengine.SQLEngine
	db *sql.DB
}

func (d testDB) GetDB() (*sql.DB, error) { return d.db, nil }

type loginProbe struct {
	authority accessmanagement.Manager
	factory   omnisdk.ClientContextFactory
	bind      func(context.Context) context.Context
	runs      []string
}

func (p *loginProbe) NewSQLBackend() (sqlbackend.ISQLBackend, error)       { return p, nil }
func (p *loginProbe) BindPostgres(f func(context.Context) context.Context) { p.bind = f }
func (p *loginProbe) GetDebugStr() string                                  { return "" }
func (p *loginProbe) SplitCompoundQuery(q string) ([]string, error)        { return []string{q}, nil }
func (p *loginProbe) HandleSimpleQuery(ctx context.Context, _ string) (sqldata.ISQLResultStream, error) {
	caller, auth, cancel, err := p.authority.Establish(p.bind(ctx))
	if err != nil {
		return nil, err
	}
	defer cancel()
	c, err := p.factory.NewCall(auth, omnisdk.CallBinding{
		Subject: caller.Principal().ID(), Issuer: p.authority.Issuer(),
		Tenant: "example", Method: p.authority.Mode(), Caller: caller})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err = authorization.Check(c, "host/sql/read", "execute"); err != nil {
		return nil, err
	}
	p.runs = append(p.runs, c.Scope().RunID())
	return sqldata.NewSimpleSQLResultStream(sqldata.NewSQLResult(nil, 0, 0, nil)), nil
}

func TestPostgresCaller(t *testing.T) {
	binary, err := exec.LookPath("psql")
	if err != nil {
		t.Skip("psql unavailable")
	}
	for _, mode := range []string{"postgres_scram", "mtls"} {
		t.Run(mode, func(t *testing.T) {
			runPostgresCaller(t, binary, mode)
		})
	}
}

func loginDatabase(t *testing.T) testDB {
	t.Helper()
	db, e := sql.Open("sqlite", ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`CREATE TABLE stackql_access_principals(id TEXT,attributes TEXT);
 CREATE TABLE stackql_access_groups(id TEXT);
 CREATE TABLE stackql_access_identities(issuer TEXT,subject TEXT,principal_id TEXT);
 CREATE TABLE stackql_access_memberships(principal_id TEXT,group_id TEXT);
 INSERT INTO stackql_access_principals VALUES('alice','{}');
 INSERT INTO stackql_access_identities VALUES('example','alice','alice');`)
	if e != nil {
		t.Fatal(e)
	}
	return testDB{db: db}
}

func loginCertificate(t *testing.T, file func(string, []byte) string) (string, string, string) {
	t.Helper()
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1),
		IsCA: true, BasicConstraintsValid: true,
		KeyUsage:  x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"alice"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, e := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if e != nil {
		t.Fatal(e)
	}
	keyDER, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		t.Fatal(e)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	certPath := file("cert.pem", certPEM)
	keyPath := file("key.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	return certPath, keyPath, string(certPEM)
}

func loginConfig(t *testing.T, mode, certPEM, password string) []byte {
	t.Helper()
	cfg := accessmanagement.Config{Config: iam.Config{Type: mode, Issuer: "example",
		Rules: []authorization.Rule{{
			Subject: "user:alice", Resource: "host/sql/read", Action: "execute"}}}}

	if mode == "mtls" {
		cfg.ClientCAPEM = certPEM
		cfg.CertificateIdentity = "dns_san"
	} else {
		client, e := scram.SHA256.NewClient("alice", password, "")
		if e != nil {
			t.Fatal(e)
		}
		cred := client.GetStoredCredentials(scram.KeyFactors{Iters: 4096, Salt: rand.Text()})
		enc := base64.StdEncoding.EncodeToString
		cfg.PostgresUsers = map[string]string{"alice": fmt.Sprintf(
			"SCRAM-SHA-256$4096:%s$%s:%s", enc([]byte(cred.Salt)), enc(cred.StoredKey), enc(cred.ServerKey))}
	}
	raw, e := json.Marshal(cfg)
	if e != nil {
		t.Fatal(e)
	}
	return raw
}

func runPostgresCaller(t *testing.T, binary, mode string) {
	t.Helper()
	dir := t.TempDir()
	file := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, data, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	certPath, keyPath, certPEM := loginCertificate(t, file)
	tlsCfg, err := json.Marshal(dto.PgTLSCfg{CertFilePath: certPath, KeyFilePath: keyPath})
	if err != nil {
		t.Fatal(err)
	}
	password := rand.Text()
	path := file("config.json", loginConfig(t, mode, certPEM, password))
	m, err := accessmanagement.NewManager(path, loginDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg := dto.RuntimeCtx{AccessConfigFile: path, PGSrvRawTLSCfg: string(tlsCfg)}
	for _, valid := range []bool{false, true} {
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		cmd := exec.CommandContext(ctx, binary, "-X", "-w", "-h", "alice", "-U", "alice",
			"-d", "demo", "-c", "select 1", "-c", "select 2")
		cmd.Env = []string{"HOME=" + dir, "PGSSLMODE=verify-full",
			"PGSSLROOTCERT=" + certPath, "PGGSSENCMODE=disable", "PGHOSTADDR=127.0.0.1"}
		if valid {
			cmd.Env = append(cmd.Env, "PGPASSWORD="+password)
			if mode == "mtls" {
				cmd.Env = append(cmd.Env, "PGSSLCERT="+certPath, "PGSSLKEY="+keyPath)
			}
		} else {
			cmd.Env = append(cmd.Env, "PGPASSWORD=wrong")
		}
		checkLogin(t, ctx, cmd, cfg, m, valid)
	}
}

func checkLogin(t *testing.T, ctx context.Context, cmd *exec.Cmd, cfg dto.RuntimeCtx,
	m accessmanagement.Manager, valid bool) {
	t.Helper()
	p := &loginProbe{authority: m, factory: omnisdk.NewClientContextFactory(omnisdk.ClientOptions{})}
	server, e := NewAuthenticatedServer(p, cfg, m)
	if e != nil {
		t.Fatal(e)
	}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, e := listener.Accept()
		if e != nil {
			return
		}
		defer conn.Close()
		if run := server.(*SimpleWireServer).authenticate(conn); run != nil {
			run()
		}
	}()
	cmd.Env = append(cmd.Env, fmt.Sprintf("PGPORT=%d", listener.Addr().(*net.TCPAddr).Port))
	out, e := cmd.CombinedOutput()
	listener.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	if valid && (e != nil || len(p.runs) != 2 || p.runs[0] == p.runs[1]) {
		t.Fatalf("runs=%d err=%v %s", len(p.runs), e, out)
	}
	if !valid && (e == nil || len(p.runs) != 0) {
		t.Fatal("failed login reached backend")
	}
}
