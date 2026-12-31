package accessmanagement_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
)

func TestCheckCredentialSourcesGatesRemoteRedirects(t *testing.T) {
	remote := accessmanagement.WithEvidence(context.Background(), authentication.Evidence{})
	operator := map[string]any{"type": "bearer", "credentialsenvvar": "OPERATOR_TOKEN"}
	redirect := map[string]any{"type": "bearer", "credentialsenvvar": "PROBE_TOKEN"}
	nested := map[string]any{"type": "aws", "federation": map[string]any{"token_file": "/var/run/token"}}
	cases := []struct {
		name          string
		ctx           context.Context
		allowed       string
		before, after any
		denied        bool
	}{
		{"local surfaces are trusted", context.Background(), "", operator, redirect, false},
		{"remote redirect denied", remote, "", operator, redirect, true},
		{"remote nested source denied", remote, "", nil, nested, true},
		{"remote file path denied", remote, "", nil, map[string]any{"credentialsfilepath": "/etc/key"}, true},
		{"unchanged source allowed", remote, "", operator, operator, false},
		{"clearing a source allowed", remote, "", operator, map[string]any{"type": "null_auth"}, false},
		{"inline secret allowed", remote, "", operator, map[string]any{"type": "basic", "password": "x"}, false},
		{"named source allowed", remote, "OTHER, PROBE_TOKEN", operator, redirect, false},
		{"wildcard allowed", remote, "*", nil, nested, false},
	}
	for _, tc := range cases {
		err := accessmanagement.CheckCredentialSources(tc.ctx, tc.allowed, tc.before, tc.after)
		if denied := errors.Is(err, accessmanagement.ErrCredentialSourceDenied); denied != tc.denied {
			t.Errorf("%s: denied=%v, want %v (err=%v)", tc.name, denied, tc.denied, err)
		}
	}
}
