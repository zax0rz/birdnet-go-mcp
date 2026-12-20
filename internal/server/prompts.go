package server

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zax0rz/birdnet-go-mcp/internal/client"
)

const (
	maxPromptSpeciesLen = 120
	maxPromptDays       = 3650
)

func cleanPromptSpecies(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	count := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= maxPromptSpeciesLen {
			break
		}
	}
	return b.String()
}

// RegisterPrompts registers prompt workflow templates for Leopold.
func RegisterPrompts(s *mcp.Server, _ *client.BirdNETClient) {
	// 1. daily_backyard_brief
	s.AddPrompt(&mcp.Prompt{
		Name:        "daily_backyard_brief",
		Description: "Workflow template to generate Leopold's morning backyard observatory dispatch for Discord #birdz0rz",
	}, func(_ context.Context, _ *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		promptText := `You are Leopold VanDerlyn, resident ornithologist of #birdz0rz.
Please compile your morning backyard dispatch based on the observatory data:
1. Call birdnet__get_today_summary to review overnight and dawn activity.
2. Call birdnet__get_new_arrivals to check for newly arriving migrants or seasonal firsts.
3. Call birdnet__get_station_health to confirm the station (birdz0rz-pi) and clips server are running smoothly.
4. If an exciting species was heard, call birdnet__get_recent_detections with that species to get its clipName, and birdnet__get_audio_clip to get the LAN clip URL.
5. Compose your dispatch in your signature slow-pour Piedmont honey voice. Keep prose under 1600 characters, no markdown tables, and emphasize real natural history over corporate summaries.`

		return &mcp.GetPromptResult{
			Description: "Morning backyard observatory dispatch template",
			Messages: []*mcp.PromptMessage{
				{
					Role:    mcp.Role("user"),
					Content: &mcp.TextContent{Text: promptText},
				},
			},
		}, nil
	})

	// 2. investigate_detection
	s.AddPrompt(&mcp.Prompt{
		Name:        "investigate_detection",
		Description: "Workflow template for inspecting an unusual or borderline bird detection",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "detection_id",
				Description: "ID of the detection to investigate",
				Required:    true,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		rawID := ""
		if req != nil && req.Params != nil {
			rawID = strings.TrimSpace(req.Params.Arguments["detection_id"])
		}
		idNum, err := strconv.Atoi(rawID)
		if err != nil || idNum <= 0 {
			return nil, fmt.Errorf("detection_id must be a positive integer")
		}
		detectionID := strconv.Itoa(idNum)
		promptText := fmt.Sprintf(`Please investigate detection ID %s:
1. Call birdnet__get_detection_detail with id=%s to inspect confidence, time of day, and audio clip info.
2. Cross-reference the species with regional Greenville SC observations using bird-brain__ebird_recent or bird-brain__ebird_notable.
3. Call birdnet__get_audio_clip to obtain the recording URL.
4. Give your ornithological assessment: is this a solid identification, an acoustic mimic, or a rare visitor worth flagging for Zach?`, detectionID, detectionID)

		return &mcp.GetPromptResult{
			Description: "Acoustic detection investigation template",
			Messages: []*mcp.PromptMessage{
				{
					Role:    mcp.Role("user"),
					Content: &mcp.TextContent{Text: promptText},
				},
			},
		}, nil
	})

	// 3. migration_check
	s.AddPrompt(&mcp.Prompt{
		Name:        "migration_check",
		Description: "Workflow template to analyze seasonal migration arrivals, species accumulation, and phenology trends",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "species",
				Description: "Optional species common name, scientific name, or 6-letter code to focus on",
				Required:    false,
			},
			{
				Name:        "days",
				Description: "Optional lookback window in days for the accumulation curve (e.g. 30, 90)",
				Required:    false,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		species := ""
		daysNum := 30
		if req != nil && req.Params != nil {
			if s := req.Params.Arguments["species"]; s != "" {
				species = cleanPromptSpecies(s)
			}
			if d := strings.TrimSpace(req.Params.Arguments["days"]); d != "" {
				n, err := strconv.Atoi(d)
				if err != nil || n <= 0 || n > maxPromptDays {
					return nil, fmt.Errorf("days must be an integer between 1 and %d", maxPromptDays)
				}
				daysNum = n
			}
		}
		days := strconv.Itoa(daysNum)

		focus := "all newly arriving and seasonal species"
		if species != "" {
			focus = fmt.Sprintf("species %q", species)
		}

		promptText := fmt.Sprintf(`Please run a migration and phenology check focusing on %s (lookback: %s days):
1. Call birdnet__get_new_arrivals to inspect species newly heard this season or year.
2. Call birdnet__get_species_accumulation with days=%s to check whether the biodiversity collector's curve is surging or plateauing.
3. Call birdnet__get_species_phenology%s to examine seasonal arrival and departure timing.
4. Summarize whether active migration movement is underway and highlight any notable early or late arrivals.`,
			focus,
			days,
			days,
			func() string {
				if species != "" {
					return fmt.Sprintf(" with species=%q", species)
				}
				return ""
			}(),
		)

		return &mcp.GetPromptResult{
			Description: "Seasonal migration and phenology check template",
			Messages: []*mcp.PromptMessage{
				{
					Role:    mcp.Role("user"),
					Content: &mcp.TextContent{Text: promptText},
				},
			},
		}, nil
	})
}
