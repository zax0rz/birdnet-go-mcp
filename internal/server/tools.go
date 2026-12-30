package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zax0rz/birdnet-go-mcp/internal/client"
	"github.com/zax0rz/birdnet-go-mcp/internal/updater"
)

const (
	// MaxEnvelopeChars caps tool output to ~8KB to protect agent context from flooding
	MaxEnvelopeChars = 8000

	// MaxAudioBase64Bytes caps downloaded audio clip payloads for inline base64 responses
	MaxAudioBase64Bytes = 2 * 1024 * 1024

	maxConcurrentClipDownloads = 2
	maxAccumulationDays        = 3650
)

func boolPtr(b bool) *bool {
	return &b
}

func readOnlyAnnotations() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
	}
}

// formatEnvelope marshals data to indented JSON and enforces the 8KB envelope cap
func formatEnvelope(v any) string {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf(`{"error": "failed to format output: %s"}`, err.Error())
	}

	if len(data) > MaxEnvelopeChars {
		capped := string(data[:MaxEnvelopeChars])
		// find last newline for clean break
		lastNL := strings.LastIndex(capped, "\n")
		if lastNL > MaxEnvelopeChars/2 {
			capped = capped[:lastNL]
		}
		return fmt.Sprintf("%s\n\n... [Response capped at 8KB envelope to protect context window]", capped)
	}

	return string(data)
}

func toolText(text string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}, nil, nil
}

func toolError(msg string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: msg},
		},
	}, nil, nil
}

// RecentDetectionsArgs defines input parameters for get_recent_detections.
type RecentDetectionsArgs struct {
	Limit         int      `json:"limit,omitempty" jsonschema:"Number of detections to return (default: 10, max: 25)"`
	MinConfidence *float64 `json:"min_confidence,omitempty" jsonschema:"Minimum confidence score between 0.0 and 1.0 (default: 0.70)"`
	SpeciesCode   string   `json:"species_code,omitempty" jsonschema:"Optional 6-letter species code filter (e.g. 'easblu', 'blujay', 'rebwoo')"`
}

// SearchDetectionsArgs defines input parameters for search_detections.
type SearchDetectionsArgs struct {
	Date          string   `json:"date,omitempty" jsonschema:"Filter by date in YYYY-MM-DD format (e.g. '2026-08-29')"`
	Species       string   `json:"species,omitempty" jsonschema:"Species common name or 6-letter code (e.g. 'Eastern Bluebird' or 'easblu')"`
	MinConfidence *float64 `json:"min_confidence,omitempty" jsonschema:"Minimum confidence score between 0.0 and 1.0 (default: 0.70)"`
	Limit         int      `json:"limit,omitempty" jsonschema:"Max results to return (default: 10, max: 25)"`
}

// DetectionDetailArgs defines input parameters for get_detection_detail.
type DetectionDetailArgs struct {
	ID int `json:"id" jsonschema:"Numeric detection ID, as returned by get_recent_detections or search_detections"`
}

// TodaySummaryArgs defines input parameters for get_today_summary.
type TodaySummaryArgs struct {
	Date string `json:"date,omitempty" jsonschema:"Optional date in YYYY-MM-DD format (defaults to today)"`
}

// EmptyArgs defines an empty parameter object for zero-argument tools.
type EmptyArgs struct{}

// AudioClipArgs defines input parameters for get_audio_clip and get_audio_clip_base64.
type AudioClipArgs struct {
	DetectionID   *int   `json:"detection_id,omitempty" jsonschema:"Positive station detection ID. Use instead of clip_name and detection_date to retrieve audio directly from BirdNET-Go."`
	ClipName      string `json:"clip_name,omitempty" jsonschema:"Clip file name exactly as returned in a detection record, e.g. 'sialia_sialis_96p_20260829T192351Z.wav'"`
	DetectionDate string `json:"detection_date,omitempty" jsonschema:"Detection date in YYYY-MM-DD format; used as a fallback to locate the clip's folder when the filename embeds no parseable date"`
}

func (args AudioClipArgs) validate() error {
	if args.DetectionID != nil {
		if *args.DetectionID <= 0 {
			return fmt.Errorf("detection_id must be positive")
		}
		if args.ClipName != "" || args.DetectionDate != "" {
			return fmt.Errorf("detection_id cannot be combined with clip_name or detection_date")
		}
	} else if strings.TrimSpace(args.ClipName) == "" {
		return fmt.Errorf("provide detection_id or clip_name")
	}
	return nil
}

// SpeciesAccumulationArgs defines input parameters for get_species_accumulation.
type SpeciesAccumulationArgs struct {
	Days int `json:"days,omitempty" jsonschema:"Number of days to include in the biodiversity accumulation curve (e.g. 30, 90, 365; omit for server default)"`
}

// SpeciesPhenologyArgs defines input parameters for get_species_phenology.
type SpeciesPhenologyArgs struct {
	Species string `json:"species,omitempty" jsonschema:"Optional species common name, scientific name, or 6-letter code to filter seasonal phenology"`
}

// RegisterTools registers all 10 read-only, parallel-safe tools on the MCP server.
func RegisterTools(s *mcp.Server, api *client.BirdNETClient) {
	registerToolsWithVersion(s, api, defaultServerVersion, updater.CheckCached)
}

func registerToolsWithVersion(s *mcp.Server, api *client.BirdNETClient, version string, checkFn updateCheckFunc) {
	clipSem := make(chan struct{}, maxConcurrentClipDownloads)
	// 1. get_recent_detections
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_recent_detections",
		Description: "Retrieve the most recent bird acoustic detections from the BirdNET-Go observatory. Returns species names, confidence scores, timestamps, and audio clip URLs. Use this as the primary tool for 'what birds were heard recently?' questions; use search_detections for historical lookups or get_today_summary for aggregates. All output is capped at 8KB to protect the agent context window.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args RecentDetectionsArgs) (*mcp.CallToolResult, any, error) {
		limit := args.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 25 {
			limit = 25
		}
		minConf := 0.70
		if args.MinConfidence != nil {
			minConf = *args.MinConfidence
		}
		if minConf < 0.0 || minConf > 1.0 {
			return toolError("min_confidence must be between 0.0 and 1.0")
		}

		detections, err := api.GetRecentDetections(ctx, limit, minConf, args.SpeciesCode)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to query recent detections: %v", err))
		}

		return toolText(formatEnvelope(detections))
	})

	// 2. search_detections
	mcp.AddTool(s, &mcp.Tool{
		Name:        "search_detections",
		Description: "Search historical detection records by date, species name/code, and minimum confidence. Use this to answer questions about a specific day, date range, or species across history. For the latest activity use get_recent_detections instead. Dates must be YYYY-MM-DD.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args SearchDetectionsArgs) (*mcp.CallToolResult, any, error) {
		limit := args.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 25 {
			limit = 25
		}
		minConf := 0.70
		if args.MinConfidence != nil {
			minConf = *args.MinConfidence
		}
		if minConf < 0.0 || minConf > 1.0 {
			return toolError("min_confidence must be between 0.0 and 1.0")
		}

		results, err := api.SearchDetections(ctx, args.Date, args.Species, minConf, limit)
		if err != nil {
			return toolError(fmt.Sprintf("Search failed: %v", err))
		}

		return toolText(formatEnvelope(results))
	})

	// 3. get_detection_detail
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_detection_detail",
		Description: "Get comprehensive details for a single detection by its numeric ID (obtained from get_recent_detections or search_detections): weather conditions at detection time, confidence score, and audio clip URL. Use after an interesting detection ID has been identified.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args DetectionDetailArgs) (*mcp.CallToolResult, any, error) {
		if args.ID <= 0 {
			return toolError(fmt.Sprintf("invalid detection id: %d", args.ID))
		}

		detail, err := api.GetDetectionDetail(ctx, args.ID)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to get detection %d: %v", args.ID, err))
		}

		return toolText(formatEnvelope(detail))
	})

	// 4. get_today_summary
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_today_summary",
		Description: "Get an aggregate summary of today's (or a specified date's) observatory activity: per-species detection counts plus first and last heard times. Uses BirdNET-Go's daily analytics endpoint with graceful fallback to the overall species summary on older instances.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args TodaySummaryArgs) (*mcp.CallToolResult, any, error) {
		summary, err := api.GetDailySummary(ctx, args.Date)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to fetch species summary: %v", err))
		}

		// Cap summary list if large
		if len(summary) > 20 {
			summary = summary[:20]
		}

		return toolText(formatEnvelope(summary))
	})

	// 5. get_new_arrivals
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_new_arrivals",
		Description: "List species detected for the first time ever, or newly arrived this season/year. Use this to spot migration events, rare visitors, or new residents.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyArgs) (*mcp.CallToolResult, any, error) {
		arrivals, err := api.GetNewArrivals(ctx)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to fetch new arrivals: %v", err))
		}

		if len(arrivals) > 20 {
			arrivals = arrivals[:20]
		}

		return toolText(formatEnvelope(arrivals))
	})

	// 6. get_station_health
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_station_health",
		Description: "Run structured health diagnostics for the monitoring station: API reachability and latency, audio stream state and ingest throughput, host uptime/CPU, clips file server reachability (including HTTP 403 permission diagnostics), and cached birdnet-go-mcp version/update status. Use this to diagnose a silent station or missing detections/clips before other tools.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyArgs) (*mcp.CallToolResult, any, error) {
		diag := api.CheckHealth(ctx)
		return toolText(formatEnvelope(&StationHealthResponse{
			HealthDiagnostic: diag,
			MCPServer:        resolveServerVersionInfo(ctx, version, checkFn),
		}))
	})

	// 7. get_audio_clip
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_audio_clip",
		Description: "Resolve a WAV URL using detection_id on the station API or clip_name on the configured file server. Supply exactly one. Use get_audio_clip_base64 instead when the audio data must be returned inline to the model.",
		Annotations: readOnlyAnnotations(),
	}, func(_ context.Context, _ *mcp.CallToolRequest, args AudioClipArgs) (*mcp.CallToolResult, any, error) {
		if err := args.validate(); err != nil {
			return toolError(err.Error())
		}
		if args.DetectionID != nil {
			endpoint, err := api.DetectionAudioURL(*args.DetectionID)
			if err != nil {
				return toolError(err.Error())
			}
			return toolText(formatEnvelope(map[string]any{
				"detection_id": *args.DetectionID, "url": endpoint, "format": "audio/wav",
			}))
		}
		clipURL := client.ResolveClipURL(api.GetClipsBaseURL(), args.ClipName, args.DetectionDate)
		if clipURL == "" {
			return toolError("Invalid or unsafe clip name provided")
		}

		resp := map[string]string{
			"clip_name": args.ClipName,
			"url":       clipURL,
			"format":    "audio/x-wav",
			"notes":     "LAN-accessible URL. Download via curl/http and attach to Discord message.",
		}

		return toolText(formatEnvelope(resp))
	})

	// 8. get_audio_clip_base64
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_audio_clip_base64",
		Description: "Use detection_id for native MCP WAV audio from BirdNET-Go (4 MiB maximum), or clip_name for legacy base64 JSON from the clips server. Supply exactly one. WARNING: a 15-second clip is roughly 350,000-500,000 tokens. Call sparingly for single-clip verification only — never inside high-frequency or scheduled workflows. Use get_audio_clip for a lightweight shareable URL instead.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args AudioClipArgs) (*mcp.CallToolResult, any, error) {
		clipName := strings.TrimSpace(args.ClipName)
		if err := args.validate(); err != nil {
			return toolError(err.Error())
		}
		if args.DetectionID == nil {
			if !strings.HasSuffix(strings.ToLower(clipName), ".wav") {
				return toolError("clip_name must be a .wav audio file")
			}
		}

		select {
		case clipSem <- struct{}{}:
			defer func() { <-clipSem }()
		case <-ctx.Done():
			return toolError("request cancelled while waiting for clip download slot")
		}

		if args.DetectionID != nil {
			data, err := api.DownloadDetectionAudio(ctx, *args.DetectionID)
			if err != nil {
				return toolError(fmt.Sprintf("Failed to fetch station audio: %v", err))
			}
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.AudioContent{MIMEType: "audio/wav", Data: data},
			}}, nil, nil
		}
		// Download up to 2MB for base64 safety
		data, err := api.DownloadClip(ctx, clipName, args.DetectionDate, MaxAudioBase64Bytes)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to fetch clip audio: %v", err))
		}

		encoded := base64.StdEncoding.EncodeToString(data)
		clipURL := client.ResolveClipURL(api.GetClipsBaseURL(), args.ClipName, args.DetectionDate)

		resp := map[string]any{
			"clip_name":  args.ClipName,
			"url":        clipURL,
			"mime_type":  "audio/x-wav",
			"size_bytes": len(data),
			"base64":     encoded,
		}

		// Don't envelope truncate the base64 audio data
		b, err := json.Marshal(resp)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to marshal audio payload: %v", err))
		}
		return toolText(string(b))
	})

	// 9. get_species_accumulation
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_species_accumulation",
		Description: "Fetch the biodiversity species accumulation (collector's) curve over time from BirdNET-Go analytics. Shows cumulative unique species heard by date to track richness trends and seasonal surges.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args SpeciesAccumulationArgs) (*mcp.CallToolResult, any, error) {
		if args.Days < 0 || args.Days > maxAccumulationDays {
			return toolError(fmt.Sprintf("days must be between 0 and %d", maxAccumulationDays))
		}
		points, err := api.GetSpeciesAccumulation(ctx, args.Days)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to fetch species accumulation: %v", err))
		}

		return toolText(formatEnvelope(points))
	})

	// 10. get_species_phenology
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_species_phenology",
		Description: "Fetch seasonal arrival, presence, and departure phenology patterns from BirdNET-Go analytics. Optionally filter by species common name, scientific name, or 6-letter code.",
		Annotations: readOnlyAnnotations(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args SpeciesPhenologyArgs) (*mcp.CallToolResult, any, error) {
		items, err := api.GetSpeciesPhenology(ctx, args.Species)
		if err != nil {
			return toolError(fmt.Sprintf("Failed to fetch species phenology: %v", err))
		}

		return toolText(formatEnvelope(items))
	})
}
