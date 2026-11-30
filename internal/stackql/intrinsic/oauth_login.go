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
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

const (
	oauthLoginTimeout          = 3 * time.Minute
	oauthCallbackHeaderTimeout = 5 * time.Second
)

// interactiveOAuthLogin hosts the callback while Omni handles PKCE and token exchange.
func interactiveOAuthLogin(ctx queryContext, auth *dto.AuthCtx) error {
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
		TokenURL: auth.GetTokenURL(), Scopes: auth.Scopes,
		ClientID: auth.ClientID, ClientIDEnvVar: auth.ClientIDEnvVar,
		ClientSecret: auth.ClientSecret, ClientSecretEnvVar: auth.ClientSecretEnvVar,
		AuthorizationURL: auth.AuthorizationURL, AuthorizationURLEnvVar: auth.AuthorizationURLEnvVar,
		TokenURLEnvVar: auth.TokenURLEnvVar, RedirectURI: redirect, ScopesEnvVar: auth.ScopesEnvVar,
	}).BeginOAuthLogin()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", uri.Host)
	if err != nil {
		return fmt.Errorf("start OAuth callback listener: %w", err)
	}
	defer listener.Close()
	writer := io.Writer(os.Stderr)
	if output, ok := ctx.(interface{ GetOutErrFile() io.Writer }); ok && output.GetOutErrFile() != nil {
		writer = output.GetOutErrFile()
	}
	if _, err = fmt.Fprintf(writer, "Open this URL to sign in: %s\n", address); err != nil {
		return err
	}

	deadline, cancel := context.WithTimeout(executionContext(ctx), oauthLoginTimeout)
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
		session, exchangeErr := login.Complete(deadline, params)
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
