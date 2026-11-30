package intrinsic

import (
	"context"
	"strings"
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

// authFunc translates the SQL command; credential validation belongs to Omni.
func authFunc(ctx queryContext, node *sqlparser.Auth) func() internaldto.ExecutorOutput {
	return func() internaldto.ExecutorOutput {
		configured, err := ctx.GetAuthContext(node.Provider)
		if err != nil {
			return internaldto.NewExecutorOutput(nil, nil, nil, nil, err)
		}
		previousSession := configured.OAuthSession
		candidate := configured.Clone()
		configureAuthCandidate(candidate, node)
		if err = authenticateCandidate(ctx, node.Provider, candidate); err != nil {
			return internaldto.NewErroneousExecutorOutput(err)
		}
		candidate.Active = true
		if host, ok := ctx.(interface{ ReplaceAuthContext(string, *dto.AuthCtx) }); ok {
			host.ReplaceAuthContext(node.Provider, candidate)
		} else {
			*configured = *candidate
		}
		if previousSession != nil {
			previousSession.Close()
		}
		return internaldto.NewExecutorOutput(nil, nil, nil, nil, nil)
	}
}

func configureAuthCandidate(candidate *dto.AuthCtx, node *sqlparser.Auth) {
	if node.KeyFilePath != "" {
		candidate.KeyFilePath = node.KeyFilePath
	}
	if node.KeyEnvVar != "" {
		candidate.KeyEnvVar = node.KeyEnvVar
	}
	candidate.Type = strings.ToLower(node.Type)
	if candidate.Type != "" {
		return
	}
	candidate.Type = dto.AuthNullStr
	if candidate.KeyFilePath != "" || candidate.KeyEnvVar != "" {
		candidate.Type = dto.AuthServiceAccountStr
	}
}

func authenticateCandidate(ctx queryContext, provider string, candidate *dto.AuthCtx) error {
	if candidate.UsesInteractiveOAuth() {
		return interactiveOAuthLogin(ctx, candidate)
	}
	credential := omnisdk.NewCredential(provider, *dto.OmniAuth(candidate))
	if err := credential.Check(); err != nil {
		return err
	}
	candidate.OAuthSession = nil
	if principal, err := credential.Principal(); err == nil {
		candidate.ID = principal
	}
	return nil
}

func authRevokeFunc(ctx queryContext, node *sqlparser.AuthRevoke) func() internaldto.ExecutorOutput {
	return func() internaldto.ExecutorOutput {
		configured, err := ctx.GetAuthContext(node.Provider)
		if err != nil {
			return internaldto.NewExecutorOutput(nil, nil, nil, nil, err)
		}
		deadline, cancel := context.WithTimeout(executionContext(ctx), time.Minute)
		defer cancel()
		if configured.OAuthSession != nil {
			configured.OAuthSession.Close()
			configured.OAuthSession = nil
		} else {
			err = omnisdk.NewCredential(node.Provider, *dto.OmniAuth(configured)).Revoke(deadline)
		}
		if err == nil {
			configured.Active, configured.ID = false, ""
			if host, ok := ctx.(interface{ ReplaceAuthContext(string, *dto.AuthCtx) }); ok {
				host.ReplaceAuthContext(node.Provider, configured)
			}
		}
		return internaldto.NewExecutorOutput(nil, nil, nil, nil, err)
	}
}
