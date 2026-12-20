package mockbirdnet

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/zax0rz/birdnet-go-mcp/internal/client"
)

func TestMockServerEndpointsWithClient(t *testing.T) {
	srv := New(Options{})
	defer srv.Close()

	api := client.NewClient(srv.URL, srv.ClipsURL(), 5*time.Second)
	ctx := context.Background()

	// Recent detections
	recent, err := api.GetRecentDetections(ctx, 3, 0.80, "")
	if err != nil {
		t.Fatalf("GetRecentDetections failed: %v", err)
	}
	if len(recent) != 3 {
		t.Fatalf("expected 3 recent detections, got %d", len(recent))
	}

	// Filtered search via query params
	byCode, err := api.SearchDetections(ctx, "", "easblu", 0, 10)
	if err != nil {
		t.Fatalf("SearchDetections(species_code) failed: %v", err)
	}
	if len(byCode) != 1 || byCode[0].ID != 101 {
		t.Fatalf("unexpected easblu search result: %+v", byCode)
	}

	byName, err := api.SearchDetections(ctx, "2026-04-12", "Northern Cardinal", 0, 10)
	if err != nil {
		t.Fatalf("SearchDetections(date+common_name) failed: %v", err)
	}
	if len(byName) != 1 || byName[0].ID != 102 {
		t.Fatalf("unexpected common_name search result: %+v", byName)
	}

	// Single detection detail
	detail, err := api.GetDetectionDetail(ctx, 103)
	if err != nil {
		t.Fatalf("GetDetectionDetail failed: %v", err)
	}
	if detail.SpeciesCode != "indbun" || !detail.IsNewSpecies {
		t.Fatalf("unexpected detection detail: %+v", detail)
	}

	// Summary & new arrivals
	summary, err := api.GetSpeciesSummary(ctx)
	if err != nil {
		t.Fatalf("GetSpeciesSummary failed: %v", err)
	}
	if len(summary) == 0 {
		t.Fatal("expected non-empty species summary")
	}

	arrivals, err := api.GetNewArrivals(ctx)
	if err != nil {
		t.Fatalf("GetNewArrivals failed: %v", err)
	}
	if len(arrivals) == 0 {
		t.Fatal("expected non-empty new arrivals")
	}

	// Streams health & system info
	streams, err := api.GetStreamHealth(ctx)
	if err != nil {
		t.Fatalf("GetStreamHealth failed: %v", err)
	}
	if len(streams) != 1 || !streams[0].IsHealthy {
		t.Fatalf("unexpected stream health: %+v", streams)
	}

	sysInfo, err := api.GetSystemInfo(ctx)
	if err != nil {
		t.Fatalf("GetSystemInfo failed: %v", err)
	}
	if sysInfo.Environment != "synthetic-mock" {
		t.Fatalf("expected synthetic-mock environment, got %q", sysInfo.Environment)
	}

	// Download clip & verify valid 16-bit PCM RIFF WAV header
	wav, err := api.DownloadClip(ctx, detail.ClipName, detail.Date, 1024*1024)
	if err != nil {
		t.Fatalf("DownloadClip failed: %v", err)
	}
	if len(wav) <= 44 {
		t.Fatalf("expected WAV longer than 44 bytes, got %d", len(wav))
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[12:16]) != "fmt " || string(wav[36:40]) != "data" {
		t.Fatalf("invalid RIFF/WAVE header: %q %q", wav[0:4], wav[8:12])
	}
	if riffSize := binary.LittleEndian.Uint32(wav[4:8]); int(riffSize)+8 != len(wav) {
		t.Fatalf("RIFF size mismatch: header=%d actual=%d", riffSize+8, len(wav))
	}
	if bits := binary.LittleEndian.Uint16(wav[34:36]); bits != 16 {
		t.Fatalf("expected 16-bit PCM, got %d-bit", bits)
	}
}

func TestMockServerAnalyticsAndQueryFilters(t *testing.T) {
	srv := New(Options{})
	defer srv.Close()

	httpClient := &http.Client{Timeout: 5 * time.Second}

	endpoints := []string{
		"/api/v2/analytics/species/daily",
		"/api/v2/analytics/species/accumulation",
		"/api/v2/analytics/species/phenology",
	}

	for _, ep := range endpoints {
		resp, err := httpClient.Get(srv.URL + ep)
		if err != nil {
			t.Fatalf("GET %s failed: %v", ep, err)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			t.Fatalf("GET %s status = %d, want 200", ep, resp.StatusCode)
		}
		if resp.Header.Get("X-Synthetic-Fixture") != "true" {
			resp.Body.Close()
			t.Fatalf("GET %s missing X-Synthetic-Fixture header", ep)
		}
		var rows []map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
			resp.Body.Close()
			t.Fatalf("GET %s decode failed: %v", ep, err)
		}
		resp.Body.Close()
		if len(rows) == 0 {
			t.Fatalf("GET %s returned empty array", ep)
		}
	}

	// Verify limit param on /api/v2/detections
	resp, err := httpClient.Get(srv.URL + "/api/v2/detections?limit=2")
	if err != nil {
		t.Fatalf("GET /api/v2/detections?limit=2 failed: %v", err)
	}
	defer resp.Body.Close()

	var page client.DetectionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatalf("decode page failed: %v", err)
	}
	if len(page.Data) != 2 || page.Total != 5 || page.Limit != 2 || page.TotalPages != 3 {
		t.Fatalf("unexpected pagination response: len=%d total=%d limit=%d pages=%d",
			len(page.Data), page.Total, page.Limit, page.TotalPages)
	}

	// Verify 404 on unknown ID
	resp404, err := httpClient.Get(srv.URL + "/api/v2/detections/99999")
	if err != nil {
		t.Fatalf("GET unknown id failed: %v", err)
	}
	resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown id, got %d", resp404.StatusCode)
	}
}

func TestMockServerFailModes(t *testing.T) {
	tests := []struct {
		name           string
		failMode       string
		path           string
		wantStatusCode int
	}{
		{
			name:           "offline api",
			failMode:       FailModeOffline,
			path:           "/api/v2/detections/recent",
			wantStatusCode: http.StatusServiceUnavailable,
		},
		{
			name:           "offline clip",
			failMode:       FailModeOffline,
			path:           "/clips/2026/04/test_90p_20260412T000000Z.wav",
			wantStatusCode: http.StatusServiceUnavailable,
		},
		{
			name:           "auth api",
			failMode:       FailModeAuth,
			path:           "/api/v2/system/info",
			wantStatusCode: http.StatusUnauthorized,
		},
		{
			name:           "clip403 allows api",
			failMode:       FailModeClip403,
			path:           "/api/v2/system/info",
			wantStatusCode: http.StatusOK,
		},
		{
			name:           "clip403 blocks clip",
			failMode:       FailModeClip403,
			path:           "/clips/2026/04/test_90p_20260412T000000Z.wav",
			wantStatusCode: http.StatusForbidden,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := New(Options{FailMode: tc.failMode})
			defer srv.Close()

			resp, err := http.Get(srv.URL + tc.path)
			if err != nil {
				t.Fatalf("GET %s failed: %v", tc.path, err)
			}
			resp.Body.Close()

			if resp.StatusCode != tc.wantStatusCode {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatusCode)
			}
		})
	}
}
