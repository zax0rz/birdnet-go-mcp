package server

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zax0rz/birdnet-go-mcp/internal/client"
	"github.com/zax0rz/birdnet-go-mcp/internal/updater"
)

// RegisterResources registers standard birdnet:// resources.
func RegisterResources(s *mcp.Server, api *client.BirdNETClient) {
	registerResourcesWithVersion(s, api, defaultServerVersion, updater.CheckCached)
}

func registerResourcesWithVersion(s *mcp.Server, api *client.BirdNETClient, version string, checkFn updateCheckFunc) {
	// 1. birdnet://station/health
	s.AddResource(&mcp.Resource{
		URI:         "birdnet://station/health",
		Name:        "Station Health & Telemetry",
		Description: "Real-time diagnostics and telemetry for the BirdNET-Go API, audio streams, clips server, and MCP server update status",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		diag := api.CheckHealth(ctx)
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      "birdnet://station/health",
					MIMEType: "application/json",
					Text: formatEnvelope(&StationHealthResponse{
						HealthDiagnostic: diag,
						MCPServer:        resolveServerVersionInfo(ctx, version, checkFn),
					}),
				},
			},
		}, nil
	})

	// 2. birdnet://detections/recent
	s.AddResource(&mcp.Resource{
		URI:         "birdnet://detections/recent",
		Name:        "Recent Detections",
		Description: "The 10 most recent bird detections from the backyard observatory",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		detections, err := api.GetRecentDetections(ctx, 10, 0.70, "")
		if err != nil {
			return nil, fmt.Errorf("failed to fetch recent detections: %w", err)
		}

		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      "birdnet://detections/recent",
					MIMEType: "application/json",
					Text:     formatEnvelope(detections),
				},
			},
		}, nil
	})

	// 3. birdnet://species/summary
	s.AddResource(&mcp.Resource{
		URI:         "birdnet://species/summary",
		Name:        "Species Activity Summary",
		Description: "Aggregated species counts and first/last heard timestamps",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		summary, err := api.GetSpeciesSummary(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch species summary: %w", err)
		}
		if len(summary) > 20 {
			summary = summary[:20]
		}

		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      "birdnet://species/summary",
					MIMEType: "application/json",
					Text:     formatEnvelope(summary),
				},
			},
		}, nil
	})

	// 4. birdnet://species/daily
	s.AddResource(&mcp.Resource{
		URI:         "birdnet://species/daily",
		Name:        "Daily Species Summary",
		Description: "Today's per-species detection counts with graceful fallback to the overall species summary",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		daily, err := api.GetDailySummary(ctx, "")
		if err != nil {
			return nil, fmt.Errorf("failed to fetch daily species summary: %w", err)
		}
		if len(daily) > 20 {
			daily = daily[:20]
		}

		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      "birdnet://species/daily",
					MIMEType: "application/json",
					Text:     formatEnvelope(daily),
				},
			},
		}, nil
	})

	// 5. birdnet://server/version
	s.AddResource(&mcp.Resource{
		URI:         "birdnet://server/version",
		Name:        "MCP Server Version & Update Status",
		Description: "Running birdnet-go-mcp version, install method, and cached (24h) update availability with upgrade command",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      "birdnet://server/version",
					MIMEType: "application/json",
					Text:     formatEnvelope(resolveServerVersionInfo(ctx, version, checkFn)),
				},
			},
		}, nil
	})
}
