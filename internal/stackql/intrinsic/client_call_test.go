package intrinsic //nolint:testpackage // Implements the private stagingTestCtx fixture.

import (
	"context"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
)

// Test calls exchange handles that are valid only within the same Omni factory.
//
//nolint:gochecknoglobals
var testCallFactory = omnisdk.NewClientContextFactory(omnisdk.ClientOptions{TrustedLocal: true})

func testCall(ctx context.Context) omnisdk.ClientContext {
	if ctx == nil {
		ctx = context.Background()
	}
	c, err := testCallFactory.NewCall(
		ctx, omnisdk.CallBinding{
			Subject: "test", Tenant: "test", Issuer: "test", Method: "test",
			PolicyRevision: "test", BindingRevision: "test"})
	if err != nil {
		panic(err)
	}
	return c
}

func (c *stagingTestCtx) GetExecutionContext() context.Context { return testCall(nil) }
