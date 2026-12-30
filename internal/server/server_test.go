package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zax0rz/birdnet-go-mcp/internal/client"
	"github.com/zax0rz/birdnet-go-mcp/internal/updater"
)

func setupTestSession(t *testing.T, clipsStatus int, clipBytes []byte) (*mcp.ClientSession, func()) {
	t.Helper()
	t.Setenv(updater.EnvNoUpdateCheck, "1")

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/detections/recent":
			_ = json.NewEncoder(w).Encode([]client.Detection{
				{ID: 101, Date: "2026-08-29", SpeciesCode: "easblu", CommonName: "Eastern Bluebird", Confidence: 0.94, ClipName: "sialia_sialis_96p_20260829T192351Z.wav"},
			})
		case "/api/v2/detections":
			_ = json.NewEncoder(w).Encode(client.DetectionsResponse{
				Data: []client.Detection{
					{ID: 102, Date: "2026-08-29", SpeciesCode: "carwre", CommonName: "Carolina Wren", Confidence: 0.88, ClipName: "carwre.wav"},
				},
			})
		case "/api/v2/detections/101":
			_ = json.NewEncoder(w).Encode(client.Detection{
				ID: 101, Date: "2026-08-29", SpeciesCode: "easblu", CommonName: "Eastern Bluebird", Confidence: 0.94, ClipName: "sialia_sialis_96p_20260829T192351Z.wav",
			})
		case "/api/v2/analytics/species/daily":
			if r.URL.Query().Get("date") == "2020-01-01" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode([]client.DailySpeciesItem{
				{Date: r.URL.Query().Get("date"), CommonName: "Eastern Bluebird", SpeciesCode: "easblu", Count: 12},
			})
		case "/api/v2/analytics/species/summary":
			_ = json.NewEncoder(w).Encode([]client.SpeciesSummaryItem{
				{CommonName: "Northern Cardinal", SpeciesCode: "norcar", Count: 50},
			})
		case "/api/v2/analytics/species/detections/new":
			_ = json.NewEncoder(w).Encode([]client.NewArrivalItem{
				{CommonName: "Wood Thrush", ScientificName: "Hylocichla mustelina", FirstHeardDate: "2026-04-18", CountInPeriod: 2},
			})
		case "/api/v2/analytics/species/accumulation":
			_ = json.NewEncoder(w).Encode([]client.AccumulationPoint{
				{Date: "2026-08-28", CumulativeSpecies: 52, NewSpecies: 1, TotalDetections: 300},
				{Date: "2026-08-29", CumulativeSpecies: 53, NewSpecies: 1, TotalDetections: 340},
			})
		case "/api/v2/analytics/species/phenology":
			_ = json.NewEncoder(w).Encode([]client.PhenologyItem{
				{CommonName: "Eastern Bluebird", ScientificName: "Sialia sialis", SpeciesCode: "easblu", Month: 8, Count: 42},
			})
		case "/api/v2/streams/health":
			_ = json.NewEncoder(w).Encode([]client.StreamHealthItem{
				{Name: "birdz0rz-pi", IsHealthy: true, IsReceivingData: true},
			})
		case "/api/v2/system/info":
			_ = json.NewEncoder(w).Encode(client.SystemInfo{Hostname: "birdnet-ct122", NumCPU: 4})
		default:
			http.NotFound(w, r)
		}
	}))

	clipsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.URL.Path == "/" {
			w.WriteHeader(clipsStatus)
			return
		}
		if clipsStatus != http.StatusOK {
			w.WriteHeader(clipsStatus)
			return
		}
		_, _ = w.Write(clipBytes)
	}))

	apiClient := client.NewClient(apiSrv.URL, clipsSrv.URL, 2*time.Second)
	srv := NewServer(apiClient, "2.0.0-test")

	if NewStreamableHTTPHandler(srv) == nil {
		t.Fatal("NewStreamableHTTPHandler returned nil")
	}
	if NewSSEHandler(srv) == nil {
		t.Fatal("NewSSEHandler returned nil")
	}

	ctx, cancel := context.WithCancel(context.Background())
	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		cancel()
		apiSrv.Close()
		clipsSrv.Close()
		t.Fatalf("server.Connect failed: %v", err)
	}

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	clientSession, err := mcpClient.Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		cancel()
		apiSrv.Close()
		clipsSrv.Close()
		t.Fatalf("client.Connect failed: %v", err)
	}

	cleanup := func() {
		_ = clientSession.Close()
		_ = serverSession.Close()
		cancel()
		apiSrv.Close()
		clipsSrv.Close()
	}

	return clientSession, cleanup
}

func firstText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("tool returned empty content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected *mcp.TextContent, got %T", res.Content[0])
	}
	return tc.Text
}

func TestToolsEndToEnd(t *testing.T) {
	// >8KB clip payload to verify get_audio_clip_base64 is exempt from 8KB envelope cap
	audioPayload := bytes.Repeat([]byte("RIFF"), 3000) // 12KB raw -> 16KB base64
	session, cleanup := setupTestSession(t, http.StatusOK, audioPayload)
	defer cleanup()

	ctx := context.Background()

	// Verify initialize metadata
	initRes := session.InitializeResult()
	if initRes == nil || initRes.ServerInfo == nil || initRes.ServerInfo.Version != "2.0.0-test" {
		t.Fatalf("unexpected initialize result: %+v", initRes)
	}

	// Verify all 10 tools are listed with read-only annotations
	toolsRes, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	wantTools := map[string]bool{
		"get_recent_detections":    false,
		"search_detections":        false,
		"get_detection_detail":     false,
		"get_today_summary":        false,
		"get_new_arrivals":         false,
		"get_station_health":       false,
		"get_audio_clip":           false,
		"get_audio_clip_base64":    false,
		"get_species_accumulation": false,
		"get_species_phenology":    false,
	}
	for _, tool := range toolsRes.Tools {
		if _, ok := wantTools[tool.Name]; ok {
			wantTools[tool.Name] = true
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
			t.Errorf("tool %s missing read-only/idempotent annotations: %+v", tool.Name, tool.Annotations)
		}
		if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Errorf("tool %s DestructiveHint should be false: %+v", tool.Name, tool.Annotations)
		}
	}
	for name, seen := range wantTools {
		if !seen {
			t.Errorf("missing expected tool: %s", name)
		}
	}

	// 1. get_recent_detections (with explicit min_confidence 0.0 to exercise *float64)
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_recent_detections",
		Arguments: map[string]any{"limit": 5, "min_confidence": 0.0},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_recent_detections failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Eastern Bluebird") {
		t.Fatalf("unexpected get_recent_detections output: %s", firstText(t, res))
	}

	// 2. search_detections
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search_detections",
		Arguments: map[string]any{"date": "2026-08-29", "species": "carwre"},
	})
	if err != nil || res.IsError {
		t.Fatalf("search_detections failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Carolina Wren") {
		t.Fatalf("unexpected search_detections output: %s", firstText(t, res))
	}

	// 3. get_detection_detail
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_detection_detail",
		Arguments: map[string]any{"id": 101},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_detection_detail failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "sialia_sialis_96p_20260829T192351Z.wav") {
		t.Fatalf("unexpected get_detection_detail output: %s", firstText(t, res))
	}

	// 4. get_today_summary (direct + 404 fallback)
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_today_summary",
		Arguments: map[string]any{"date": "2026-08-29"},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_today_summary failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Eastern Bluebird") {
		t.Fatalf("unexpected get_today_summary output: %s", firstText(t, res))
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_today_summary",
		Arguments: map[string]any{"date": "2020-01-01"},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_today_summary fallback failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Northern Cardinal") {
		t.Fatalf("expected fallback species summary, got: %s", firstText(t, res))
	}

	// 5. get_new_arrivals
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "get_new_arrivals"})
	if err != nil || res.IsError {
		t.Fatalf("get_new_arrivals failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Wood Thrush") {
		t.Fatalf("unexpected get_new_arrivals output: %s", firstText(t, res))
	}

	// 6. get_station_health
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "get_station_health"})
	if err != nil || res.IsError {
		t.Fatalf("get_station_health failed: err=%v res=%+v", err, res)
	}
	var diag client.HealthDiagnostic
	if err := json.Unmarshal([]byte(firstText(t, res)), &diag); err != nil {
		t.Fatalf("failed to decode HealthDiagnostic: %v", err)
	}
	if !diag.APIReachable || !diag.ClipsReachable || diag.ClipsHTTPStatus != http.StatusOK {
		t.Fatalf("unexpected diagnostic: %+v", diag)
	}

	// 7. get_audio_clip
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_audio_clip",
		Arguments: map[string]any{"clip_name": "sialia_sialis_96p_20260829T192351Z.wav"},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_audio_clip failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "/2026/08/sialia_sialis_96p_20260829T192351Z.wav") {
		t.Fatalf("unexpected get_audio_clip output: %s", firstText(t, res))
	}

	// 8. get_audio_clip_base64 (exempt from 8KB envelope cap)
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_audio_clip_base64",
		Arguments: map[string]any{"clip_name": "sialia_sialis_96p_20260829T192351Z.wav"},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_audio_clip_base64 failed: err=%v res=%+v", err, res)
	}
	var clipResp struct {
		SizeBytes int    `json:"size_bytes"`
		Base64    string `json:"base64"`
	}
	if err := json.Unmarshal([]byte(firstText(t, res)), &clipResp); err != nil {
		t.Fatalf("base64 response should not be truncated: %v", err)
	}
	if clipResp.SizeBytes != len(audioPayload) {
		t.Fatalf("size_bytes = %d, want %d", clipResp.SizeBytes, len(audioPayload))
	}
	decoded, err := base64.StdEncoding.DecodeString(clipResp.Base64)
	if err != nil || !bytes.Equal(decoded, audioPayload) {
		t.Fatalf("decoded base64 payload mismatch (err=%v)", err)
	}

	// 9. get_species_accumulation
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_species_accumulation",
		Arguments: map[string]any{"days": 30},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_species_accumulation failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), `"cumulative_species": 53`) {
		t.Fatalf("unexpected get_species_accumulation output: %s", firstText(t, res))
	}

	// 10. get_species_phenology
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_species_phenology",
		Arguments: map[string]any{"species": "easblu"},
	})
	if err != nil || res.IsError {
		t.Fatalf("get_species_phenology failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Sialia sialis") {
		t.Fatalf("unexpected get_species_phenology output: %s", firstText(t, res))
	}
}

func TestStationHealthClips403Hint(t *testing.T) {
	session, cleanup := setupTestSession(t, http.StatusForbidden, nil)
	defer cleanup()

	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_station_health"})
	if err != nil || res.IsError {
		t.Fatalf("get_station_health failed: err=%v res=%+v", err, res)
	}
	var diag client.HealthDiagnostic
	if err := json.Unmarshal([]byte(firstText(t, res)), &diag); err != nil {
		t.Fatalf("failed to decode HealthDiagnostic: %v", err)
	}
	if diag.ClipsReachable || diag.ClipsHTTPStatus != http.StatusForbidden || diag.ClipsHint == "" {
		t.Fatalf("expected clips 403 diagnostic with hint, got %+v", diag)
	}
}

func TestResourcesAndPromptsEndToEnd(t *testing.T) {
	session, cleanup := setupTestSession(t, http.StatusOK, nil)
	defer cleanup()
	ctx := context.Background()

	// Resources
	listRes, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("ListResources failed: %v", err)
	}
	wantURIs := map[string]bool{
		"birdnet://station/health":    false,
		"birdnet://detections/recent": false,
		"birdnet://species/summary":   false,
		"birdnet://species/daily":     false,
		"birdnet://server/version":    false,
	}
	for _, r := range listRes.Resources {
		if _, ok := wantURIs[r.URI]; ok {
			wantURIs[r.URI] = true
		}
	}
	for uri, seen := range wantURIs {
		if !seen {
			t.Errorf("missing expected resource: %s", uri)
		}
		rr, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
		if err != nil {
			t.Fatalf("ReadResource(%s) failed: %v", uri, err)
		}
		if len(rr.Contents) == 0 || rr.Contents[0].Text == "" {
			t.Fatalf("ReadResource(%s) returned empty content", uri)
		}
	}

	// Prompts
	listPrompts, err := session.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatalf("ListPrompts failed: %v", err)
	}
	wantPrompts := map[string]bool{
		"daily_backyard_brief":  false,
		"investigate_detection": false,
		"migration_check":       false,
	}
	for _, p := range listPrompts.Prompts {
		if _, ok := wantPrompts[p.Name]; ok {
			wantPrompts[p.Name] = true
		}
	}
	for name, seen := range wantPrompts {
		if !seen {
			t.Errorf("missing expected prompt: %s", name)
		}
	}

	gp1, err := session.GetPrompt(ctx, &mcp.GetPromptParams{Name: "daily_backyard_brief"})
	if err != nil || len(gp1.Messages) == 0 {
		t.Fatalf("GetPrompt(daily_backyard_brief) failed: err=%v res=%+v", err, gp1)
	}

	gp2, err := session.GetPrompt(ctx, &mcp.GetPromptParams{
		Name:      "investigate_detection",
		Arguments: map[string]string{"detection_id": "101"},
	})
	if err != nil || len(gp2.Messages) == 0 {
		t.Fatalf("GetPrompt(investigate_detection) failed: err=%v res=%+v", err, gp2)
	}
	if !strings.Contains(gp2.Messages[0].Content.(*mcp.TextContent).Text, "101") {
		t.Fatalf("investigate_detection prompt did not interpolate detection_id")
	}

	gp3, err := session.GetPrompt(ctx, &mcp.GetPromptParams{
		Name:      "migration_check",
		Arguments: map[string]string{"species": "Wood Thrush", "days": "60"},
	})
	if err != nil || len(gp3.Messages) == 0 {
		t.Fatalf("GetPrompt(migration_check) failed: err=%v res=%+v", err, gp3)
	}
	txt3 := gp3.Messages[0].Content.(*mcp.TextContent).Text
	if !strings.Contains(txt3, "Wood Thrush") || !strings.Contains(txt3, "60") {
		t.Fatalf("migration_check prompt did not interpolate args: %s", txt3)
	}
}

func TestFormatEnvelopeCap(t *testing.T) {
	large := map[string]string{
		"blob": strings.Repeat("birdsong ", 2000),
	}
	out := formatEnvelope(large)
	if !strings.Contains(out, "Response capped at 8KB envelope") {
		t.Fatalf("expected 8KB envelope truncation notice, got len=%d", len(out))
	}
	if len(out) > MaxEnvelopeChars+200 {
		t.Fatalf("capped output unexpectedly large: %d", len(out))
	}
}

func TestServerVersionAndUpdateStatus(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/streams/health":
			_ = json.NewEncoder(w).Encode([]client.StreamHealthItem{{Name: "mic", IsHealthy: true}})
		case "/api/v2/system/info":
			_ = json.NewEncoder(w).Encode(client.SystemInfo{Hostname: "birdnet-pi"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	apiClient := client.NewClient(apiSrv.URL, apiSrv.URL, 2*time.Second)

	cases := []struct {
		name           string
		checkResult    *updater.CheckResult
		wantUpgradeCmd string
	}{
		{
			name: "standalone binary update available",
			checkResult: &updater.CheckResult{
				CurrentVersion:  "1.2.0",
				LatestVersion:   "1.3.0",
				UpdateAvailable: true,
				InstallMethod:   updater.InstallBinary,
				ReleaseURL:      "https://github.com/zax0rz/birdnet-go-mcp/releases/tag/v1.3.0",
			},
			wantUpgradeCmd: "birdnet-mcp update",
		},
		{
			name: "homebrew update available",
			checkResult: &updater.CheckResult{
				CurrentVersion:  "1.2.0",
				LatestVersion:   "1.3.0",
				UpdateAvailable: true,
				InstallMethod:   updater.InstallHomebrew,
				UpgradeCommand:  updater.InstallHomebrew.UpgradeCommand(),
				ReleaseURL:      "https://github.com/zax0rz/birdnet-go-mcp/releases/tag/v1.3.0",
			},
			wantUpgradeCmd: "brew upgrade birdnet-go-mcp",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServerWithUpdateCheck(apiClient, "1.2.0", func(_ context.Context, _ string) *updater.CheckResult {
				return tc.checkResult
			})

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			st, ct := mcp.NewInMemoryTransports()
			ss, err := srv.Connect(ctx, st, nil)
			if err != nil {
				t.Fatalf("server.Connect: %v", err)
			}
			defer ss.Close()
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
			if err != nil {
				t.Fatalf("client.Connect: %v", err)
			}
			defer cs.Close()

			// Check birdnet://server/version resource
			rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "birdnet://server/version"})
			if err != nil || len(rr.Contents) != 1 {
				t.Fatalf("ReadResource(birdnet://server/version) failed: err=%v res=%+v", err, rr)
			}
			var ver ServerVersionInfo
			if err := json.Unmarshal([]byte(rr.Contents[0].Text), &ver); err != nil {
				t.Fatalf("unmarshal ServerVersionInfo: %v", err)
			}
			if !ver.UpdateAvailable || ver.CurrentVersion != "1.2.0" || ver.LatestVersion != "1.3.0" || ver.UpgradeCommand != tc.wantUpgradeCmd {
				t.Fatalf("unexpected ServerVersionInfo: %+v", ver)
			}

			// Check get_station_health includes mcp_server alongside station diagnostics
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_station_health"})
			if err != nil || res.IsError {
				t.Fatalf("get_station_health failed: err=%v res=%+v", err, res)
			}
			var health StationHealthResponse
			if err := json.Unmarshal([]byte(firstText(t, res)), &health); err != nil {
				t.Fatalf("unmarshal StationHealthResponse: %v", err)
			}
			if !health.APIReachable || health.MCPServer == nil || !health.MCPServer.UpdateAvailable || health.MCPServer.UpgradeCommand != tc.wantUpgradeCmd {
				t.Fatalf("unexpected StationHealthResponse: %+v (mcp_server=%+v)", health, health.MCPServer)
			}
		})
	}
}
