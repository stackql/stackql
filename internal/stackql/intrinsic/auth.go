package intrinsic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql/stackql-parser/go/vt/sqlparser"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	"github.com/stackql/stackql/internal/stackql/logging"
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
		previousAWS := configured.AWSSSOSession
		candidate := configured.Clone()
		candidate.OAuthSession, candidate.AWSSSOSession = nil, nil
		configureAuthCandidate(candidate, node)
		call := executionContext(ctx)
		if err = accessmanagement.CheckCredentialSources(call,
			ctx.GetRuntimeContext().ClientCredentialSources, configured, candidate); err != nil {
			return internaldto.NewErroneousExecutorOutput(err)
		}
		if err = authenticateCandidate(ctx, node.Provider, candidate); err != nil {
			if accessmanagement.Remote(call) {
				// Source paths and parse details stay in server logs, not client errors.
				logging.GetLogger().Warnf("AUTH for provider %q failed: %v", node.Provider, err)
				err = fmt.Errorf("authentication failed for provider %q", node.Provider)
			}
			return internaldto.NewErroneousExecutorOutput(err)
		}
		candidate.Active = true
		if host, ok := ctx.(interface{ ReplaceAuthContext(string, *dto.AuthCtx) }); ok {
			host.ReplaceAuthContext(node.Provider, candidate)
		} else {
			*configured = *candidate
		}
		if previousAWS != nil {
			previousAWS.Close()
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
	if node.Type == "" || strings.EqualFold(node.Type, dto.AuthInteractiveStr) {
		switch strings.ToLower(candidate.Type) {
		case dto.AuthAWSIdentityCenter, dto.AuthAzureDeviceCode, dto.AuthGoogleSSO:
			return
		}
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
	switch strings.ToLower(candidate.Type) {
	case dto.AuthAWSIdentityCenter, dto.AuthAzureDeviceCode:
		return interactiveDeviceLogin(ctx, provider, candidate)
	}
	if candidate.UsesInteractiveOAuth() {
		return interactiveOAuthLogin(ctx, provider, candidate)
	}
	credential := omnisdk.NewCredential(provider, *dto.OmniAuth(candidate))
	if err := credential.Check(clientCall(ctx)); err != nil {
		return err
	}
	if principal, err := credential.Principal(clientCall(ctx)); err == nil {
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
		switch {
		case strings.EqualFold(configured.Type, dto.AuthAWSIdentityCenter):
			err = sessionAuth(ctx, configured).RevokeAWSSSO(omnisdk.ClientFromContext(deadline))
			if err == nil && configured.AWSSSOSession != nil {
				configured.AWSSSOSession.Close()
				configured.AWSSSOSession = nil
			}
		case configured.OAuthSession != nil:
			configured.OAuthSession.Close()
			configured.OAuthSession = nil
		default:
			err = omnisdk.NewCredential(node.Provider, *dto.OmniAuth(configured)).Revoke(omnisdk.ClientFromContext(deadline))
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
