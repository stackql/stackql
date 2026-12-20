package mcp_server //nolint:testpackage,revive // exercise httpMCPClient.InspectTools pagination

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirupsen/logrus"
)

func TestHTTPMCPClientInspectToolsPagination(t *testing.T) {
	server := mcp.NewServer(
		&mcp.Implementation{Name: "paginated-test", Version: "1"},
		&mcp.ServerOptions{PageSize: 2},
	)
	const totalTools = 5
	want := make(map[string]string, totalTools)
	for i := 1; i <= totalTools; i++ {
		name := fmt.Sprintf("tool_%d", i)
		desc := fmt.Sprintf("description %d", i)
		want[name] = desc
		server.AddTool(
			&mcp.Tool{
				Name:        name,
				Description: desc,
				InputSchema: map[string]any{"type": "object"},
			},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{}, nil
			},
		)
	}

	endpoint := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, nil))
	defer endpoint.Close()

	logger := logrus.New()
	logger.SetOutput(io.Discard)

	client, err := NewMCPClient(MCPClientTypeHTTP, endpoint.URL, nil, logger)
	if err != nil {
		t.Fatalf("NewMCPClient: %v", err)
	}

	tools, err := client.InspectTools()
	if err != nil {
		t.Fatalf("InspectTools: %v", err)
	}
	if len(tools) != totalTools {
		t.Fatalf("InspectTools returned %d tools, want %d: %v", len(tools), totalTools, tools)
	}
	got := make(map[string]string, len(tools))
	for _, item := range tools {
		name, _ := item["name"].(string)
		desc, _ := item["description"].(string)
		got[name] = desc
	}
	for name, wantDesc := range want {
		if gotDesc, ok := got[name]; !ok || gotDesc != wantDesc {
			t.Errorf("tool %q: got (%q, %v), want (%q, true)", name, gotDesc, ok, wantDesc)
		}
	}
}
