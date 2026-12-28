package intrinsic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

const (
	oauthLoginTimeout          = 3 * time.Minute
	oauthCallbackHeaderTimeout = 5 * time.Second
)

// credentialDestinations applies the operator's policy to logins and refreshes made outside a query.
func credentialDestinations(ctx queryContext, provider string) context.Context {
	return omnisdk.WithCredentialDestinations(executionContext(ctx), authProviderName(provider),
		dto.GetCredentialDestinations(ctx.GetRuntimeContext().HTTPCredentialDestinations))
}

// interactiveOAuthLogin hosts the callback while Omni handles PKCE and token exchange.
func interactiveOAuthLogin(ctx queryContext, provider string, auth *dto.AuthCtx) error {
	redirect := auth.RedirectURI
	if redirect == "" {
		redirect = os.Getenv(auth.RedirectURIEnvVar)
	}
	if redirect == "" {
		redirect = "http://127.0.0.1:8765/callback"
	}
	uri, err := url.Parse(redirect)
	if err != nil || uri.Scheme != "http" || !net.ParseIP(uri.Hostname()).IsLoopback() ||
		uri.Port() == "" || uri.Port() == "0" || uri.Path == "" || uri.User != nil ||
		uri.RawQuery != "" || uri.Fragment != "" {
		return errors.New("OAuth redirect URI must be an HTTP loopback address with an explicit port and callback path")
	}
	login, address, err := (omnisdk.Auth{
		Type: auth.Type, TokenURL: auth.GetTokenURL(), Scopes: auth.Scopes,
		ClientID: auth.ClientID, ClientIDEnvVar: auth.ClientIDEnvVar,
		ClientSecret: auth.ClientSecret, ClientSecretEnvVar: auth.ClientSecretEnvVar,
		AuthorizationURL: auth.AuthorizationURL, AuthorizationURLEnvVar: auth.AuthorizationURLEnvVar,
		TokenURLEnvVar: auth.TokenURLEnvVar, RedirectURI: redirect, ScopesEnvVar: auth.ScopesEnvVar,
	}).BeginOAuthLogin(clientCall(ctx))
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", uri.Host)
	if err != nil {
		return fmt.Errorf("start OAuth callback listener: %w", err)
	}
	defer listener.Close()
	writer := authPromptWriter(ctx)
	if _, err = fmt.Fprintf(writer, "Open this URL to sign in: %s\n", address); err != nil {
		return err
	}

	deadline, cancel := context.WithTimeout(credentialDestinations(ctx, provider), oauthLoginTimeout)
	defer cancel()
	callback := make(chan url.Values, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != uri.Path {
			http.NotFound(w, r)
			return
		}
		select {
		case callback <- r.URL.Query():
			fmt.Fprintln(w, "Callback received. Return to StackQL for the sign-in result.")
		default:
			http.Error(w, "Callback already received", http.StatusConflict)
		}
	})
	server := &http.Server{ReadHeaderTimeout: oauthCallbackHeaderTimeout, Handler: handler}
	defer func() {
		shutdown, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		_ = server.Shutdown(shutdown)
	}()
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	select {
	case params := <-callback:
		session, exchangeErr := login.Complete(omnisdk.ClientFromContext(deadline), params)
		if exchangeErr != nil {
			return exchangeErr
		}
		auth.OAuthSession = session
		return nil
	case listenErr := <-serveErr:
		return fmt.Errorf("OAuth callback listener: %w", listenErr)
	case <-deadline.Done():
		return deadline.Err()
	}
}

func authPromptWriter(ctx queryContext) io.Writer {
	if output, ok := ctx.(interface{ GetOutErrFile() io.Writer }); ok && output.GetOutErrFile() != nil {
		return output.GetOutErrFile()
	}
	return os.Stderr
}

func interactiveDeviceLogin(ctx queryContext, provider string, auth *dto.AuthCtx) error {
	deadline := credentialDestinations(ctx, provider)
	config := sessionAuth(ctx, auth)
	if strings.EqualFold(auth.Type, dto.AuthAWSIdentityCenter) {
		login, prompt, err := config.BeginAWSDeviceLogin(omnisdk.ClientFromContext(deadline))
		if err != nil {
			return err
		}
		if err = writeDevicePrompt(ctx, prompt); err != nil {
			return err
		}
		if auth.OpenBrowser && openDeviceLoginBrowser(prompt.VerificationURI) != nil {
			_, _ = fmt.Fprintln(authPromptWriter(ctx), "Could not start the default browser. Open the URL above to continue.")
		}
		auth.AWSSSOSession, err = login.Complete(omnisdk.ClientFromContext(deadline))
		return err
	}
	config.ClientID, config.ClientIDEnvVar = auth.ClientID, auth.ClientIDEnvVar
	config.TokenURLEnvVar, config.ScopesEnvVar = auth.TokenURLEnvVar, auth.ScopesEnvVar
	login, prompt, err := config.BeginAzureDeviceLogin(omnisdk.ClientFromContext(deadline))
	if err != nil {
		return err
	}
	if err = writeDevicePrompt(ctx, prompt); err != nil {
		return err
	}
	auth.OAuthSession, err = login.Complete(omnisdk.ClientFromContext(deadline))
	return err
}

func writeDevicePrompt(ctx queryContext, prompt omnisdk.DevicePrompt) error {
	_, err := fmt.Fprintf(authPromptWriter(ctx), "Open this URL to sign in: %s\nEnter code: %s\n",
		prompt.VerificationURI, prompt.UserCode)
	return err
}

func sessionAuth(ctx queryContext, auth *dto.AuthCtx) *omnisdk.Auth {
	config := dto.OmniAuth(auth)
	if strings.EqualFold(auth.Type, dto.AuthAWSIdentityCenter) {
		if root := ctx.GetRuntimeContext().ApplicationFilesRootPath; root != "" {
			config.AWSSSOCacheDir = filepath.Join(root, "aws-sso")
		}
	}
	return config
}

// openDeviceLoginBrowser starts the platform launcher without waiting for the browser to exit.
func openDeviceLoginBrowser(address string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", address)
	case "linux", "freebsd", "netbsd", "openbsd", "dragonfly":
		command = exec.Command("xdg-open", address)
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	default:
		return errors.New("opening the default browser is unsupported on this platform")
	}
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}
