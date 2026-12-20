package server

import (
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zax0rz/birdnet-go-mcp/internal/client"
)

const (
	defaultServerVersion = "1.0.0"
	defaultSessionTTL    = 15 * time.Minute
)

// NewServer builds and registers tools, resources, and prompts for birdnet-go-mcp
// using the official Go MCP SDK.
func NewServer(api *client.BirdNETClient, version string) *mcp.Server {
	if version == "" {
		version = defaultServerVersion
	}

	s := mcp.NewServer(&mcp.Implementation{
		Name:        "birdnet-go",
		Version:     version,
		Description: "BirdNET-Go Model Context Protocol server for Leopold and the birdz0rz observatory",
	}, nil)

	RegisterTools(s, api)
	RegisterResources(s, api)
	RegisterPrompts(s, api)

	return s
}

// NewStreamableHTTPHandler wraps an MCP server in a Streamable HTTP handler.
func NewStreamableHTTPHandler(s *mcp.Server) *mcp.StreamableHTTPHandler {
	return mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return s
	}, &mcp.StreamableHTTPOptions{
		SessionTimeout: defaultSessionTTL,
	})
}

// NewSSEHandler wraps an MCP server in a legacy HTTP SSE handler.
func NewSSEHandler(s *mcp.Server) *mcp.SSEHandler {
	return mcp.NewSSEHandler(func(_ *http.Request) *mcp.Server {
		return s
	}, nil)
}
