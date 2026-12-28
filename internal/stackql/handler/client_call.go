package handler

import (
	"context"
	"errors"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql/stackql/internal/stackql/accessmanagement"
)

// BeginCall runs after transport authentication and directory resolution.
func BeginCall(h HandlerContext, parent context.Context) (omnisdk.ClientContext, error) {
	manager, caller := h.GetAccessManager(), h.GetCaller()
	if manager != nil && caller == nil {
		return nil, authorization.ErrDenied
	}
	f := h.ClientFactory()
	if f == nil {
		return nil, errors.New("missing Omni factory")
	}
	var b omnisdk.CallBinding
	switch {
	case manager != nil:
		p := caller.Principal()
		tenant := p.Attributes()["tenant"]
		if tenant == "" {
			tenant = p.ID()
		}
		b = omnisdk.CallBinding{Issuer: manager.Issuer(), Subject: p.ID(), Tenant: tenant,
			Method: manager.Mode(), Caller: caller}
	case accessmanagement.Remote(parent):
		// The unauthenticated wire endpoint has no individual caller attribution.
		b = omnisdk.CallBinding{Issuer: "stackql", Tenant: "public", Subject: "anonymous", Method: "anonymous"}
		if id, expiry := accessmanagement.OAuthSubject(parent); id != "" {
			b = omnisdk.CallBinding{Issuer: "stackql/mcp", Tenant: id, Subject: id, Method: "oauth", Expires: expiry}
		}
	default:
		var err error
		b, err = omnisdk.LocalBinding()
		if err != nil {
			return nil, err
		}
	}
	return f.NewCall(parent, b)
}
