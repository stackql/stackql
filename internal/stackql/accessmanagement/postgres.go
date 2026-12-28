package accessmanagement

import (
	"context"
	"errors"

	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql-labs/omnisdk/public/iam"
	"github.com/stackql-labs/omnisdk/public/principal"
	"github.com/stackql/psql-wire/pkg/pglogin"
)

const postgresMode = "postgres_scram"

var errLoginFailure = errors.New("PostgreSQL authentication failed")

type postgresKey struct{}
type postgresLogin struct {
	authority *postgresVerifier
	identity  principal.Identity
}
type postgresVerifier struct{ passwords pglogin.Passwords }

func newPostgresManager(cfg Config, directory principal.Directory) (Manager, error) {
	passwords, err := pglogin.NewPasswords(cfg.PostgresUsers)
	if err != nil {
		return nil, err
	}
	verifier := &postgresVerifier{passwords}
	core, err := iam.NewExternal(cfg.Config, directory, verifier)
	if err != nil {
		return nil, err
	}
	return &manager{Manager: core, postgres: verifier}, nil
}

func (v *postgresVerifier) Authenticate(ctx context.Context, _ authentication.Evidence) (principal.Identity, error) {
	login, ok := ctx.Value(postgresKey{}).(postgresLogin)
	if !ok || login.authority != v || login.identity == nil {
		return nil, errLoginFailure
	}
	return login.identity, ctx.Err()
}

// PostgresBinding adapts a wire handshake to the host's per-statement authentication.
func PostgresBinding(
	ctx context.Context, authority Manager, login pglogin.Login,
) (func(context.Context) context.Context, error) {
	if policy, ok := authority.(*livePolicy); ok {
		authority = policy.snapshot()
	}
	m, ok := authority.(*manager)
	if !ok || login == nil {
		return nil, errLoginFailure
	}
	var bind func(context.Context) context.Context
	switch m.Mode() {
	case postgresMode:
		user, err := login.Verify(m.postgres.passwords)
		if err != nil {
			return nil, errLoginFailure
		}
		i, err := principal.NewIdentity(m.Issuer(), user)
		if err != nil {
			return nil, errLoginFailure
		}
		bind = func(ctx context.Context) context.Context {
			return context.WithValue(WithEvidence(ctx, authentication.Evidence{}), postgresKey{}, postgresLogin{m.postgres, i})
		}
	case "mtls":
		state := login.TLS()
		if len(state.VerifiedChains) == 0 {
			return nil, errLoginFailure
		}
		bind = func(ctx context.Context) context.Context {
			return WithEvidence(ctx, authentication.Evidence{TLS: &state})
		}
	default:
		return nil, errLoginFailure
	}
	_, _, closeCall, err := m.Establish(bind(ctx))
	if err != nil {
		return nil, errLoginFailure
	}
	closeCall()
	return bind, nil
}
