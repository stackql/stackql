package accessmanagement

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql-labs/omnisdk/public/iam"
	"github.com/stackql-labs/omnisdk/public/principal"
	"github.com/stackql/stackql/internal/stackql/sqlengine"
)

type Config struct {
	iam.Config
	Directory     *principal.Config `json:"directory"`
	PostgresUsers map[string]string `json:"postgres_users"`
}

// Manager establishes a fresh directory snapshot for every statement.
type Manager interface {
	Mode() string
	Issuer() string
	TLSConfig() *tls.Config
	Establish(context.Context) (authorization.Session, context.Context, context.CancelFunc, error)
}

type manager struct {
	iam.Manager
	postgres *postgresVerifier
}
type evidenceKey struct{}

// WithEvidence marks a transport boundary, including when no credential was supplied.
// Remote transports must never fall back to the server process's environment token.
func WithEvidence(ctx context.Context, evidence authentication.Evidence) context.Context {
	return context.WithValue(ctx, evidenceKey{}, evidence)
}

//nolint:nilnil // No configuration explicitly disables caller protection.
func NewManager(raw string, engine sqlengine.SQLEngine) (Manager, error) {
	if raw == "" {
		return nil, nil
	}
	path, err := configurationPath(raw)
	if err != nil {
		return nil, err
	}
	directory, err := NewDirectory(engine)
	if err != nil {
		return nil, err
	}
	return loadPolicy(path, directory, false)
}

func configurationPath(raw string) (string, error) {
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return raw, nil
	}
	var source struct {
		Path string `json:"path"`
	}
	if err := decodeStrict([]byte(raw), &source); err != nil {
		return "", err
	}
	if strings.TrimSpace(source.Path) == "" {
		return "", errors.New("caller access configuration requires a nonempty path")
	}
	return source.Path, nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.New("invalid caller access configuration")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("invalid trailing caller access configuration")
	}
	return nil
}

func newManager(cfg iam.Config, directory principal.Directory) (Manager, error) {
	core, err := iam.New(cfg, directory)
	if err != nil {
		return nil, err
	}
	return &manager{Manager: core}, nil
}

func (m *manager) Establish(ctx context.Context) (authorization.Session, context.Context, context.CancelFunc, error) {
	evidence, remote := ctx.Value(evidenceKey{}).(authentication.Evidence)
	if !remote && (m.Mode() == "bearer" || m.Mode() == "jwt") {
		evidence.Token = os.Getenv("STACKQL_CALLER_TOKEN")
	}
	return m.Manager.Establish(ctx, evidence, remote)
}

type oauthKey struct{}
type oauthSubject struct {
	id      string
	expires time.Time
}

// WithOAuthSubject binds the resource server's verified subject to the request.
func WithOAuthSubject(ctx context.Context, id string, expires time.Time) context.Context {
	return context.WithValue(ctx, oauthKey{}, oauthSubject{id, expires})
}
func OAuthSubject(ctx context.Context) (string, time.Time) {
	s, _ := ctx.Value(oauthKey{}).(oauthSubject)
	return s.id, s.expires
}

func Remote(ctx context.Context) bool {
	_, ok := ctx.Value(evidenceKey{}).(authentication.Evidence)
	return ok
}
