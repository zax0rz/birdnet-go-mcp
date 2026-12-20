package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthHeaders(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, srv.URL, 2*time.Second)

	// Basic auth
	c.SetAuth("leopold", "secret")
	if _, err := c.GetSpeciesSummary(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(gotAuth, "Basic ") {
		t.Fatalf("expected Basic auth header, got %q", gotAuth)
	}

	// Bearer token overrides Basic auth
	c.SetToken("tok-123")
	if _, err := c.GetSpeciesSummary(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotAuth != "Bearer tok-123" {
		t.Fatalf("expected Bearer auth header, got %q", gotAuth)
	}
}

func TestGetRecentDetectionsAndFallback(t *testing.T) {
	t.Run("recent endpoint", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v2/detections/recent" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			_ = json.NewEncoder(w).Encode([]Detection{
				{ID: 1, Date: "2026-08-29", SpeciesCode: "easblu", CommonName: "Eastern Bluebird", Confidence: 0.92, ClipName: "sialia_sialis_96p_20260829T192351Z.wav"},
				{ID: 2, Date: "2026-08-29", SpeciesCode: "blujay", CommonName: "Blue Jay", Confidence: 0.55, ClipName: "cyanocitta_cristata_96p_20260829T192451Z.wav"},
			})
		}))
		defer srv.Close()

		c := NewClient(srv.URL, "http://clips.local:8091", 2*time.Second)
		got, err := c.GetRecentDetections(context.Background(), 5, 0.70, "")
		if err != nil {
			t.Fatalf("GetRecentDetections failed: %v", err)
		}
		if len(got) != 1 || got[0].ID != 1 {
			t.Fatalf("expected 1 filtered detection (ID 1), got %+v", got)
		}
		wantURL := "http://clips.local:8091/2026/08/sialia_sialis_96p_20260829T192351Z.wav"
		if got[0].ClipURL != wantURL {
			t.Fatalf("ClipURL = %q, want %q", got[0].ClipURL, wantURL)
		}
	})

	t.Run("fallback to paginated endpoint", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/detections/recent":
				http.NotFound(w, r)
			case "/api/v2/detections":
				if r.URL.Query().Get("species_code") != "easblu" {
					t.Errorf("expected species_code=easblu, got %q", r.URL.Query().Get("species_code"))
				}
				_ = json.NewEncoder(w).Encode(DetectionsResponse{
					Data: []Detection{
						{ID: 10, Date: "2026-08-29", SpeciesCode: "easblu", Confidence: 0.88, ClipName: "easblu.wav"},
					},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := NewClient(srv.URL, "http://clips.local:8091", 2*time.Second)
		got, err := c.GetRecentDetections(context.Background(), 5, 0.70, "easblu")
		if err != nil {
			t.Fatalf("GetRecentDetections fallback failed: %v", err)
		}
		if len(got) != 1 || got[0].ID != 10 {
			t.Fatalf("unexpected fallback detections: %+v", got)
		}
	})
}

func TestSearchDetectionsAndDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/detections":
			q := r.URL.Query()
			if q.Get("date") != "2026-08-29" {
				t.Errorf("expected date=2026-08-29, got %q", q.Get("date"))
			}
			if q.Get("common_name") != "Eastern Bluebird" {
				t.Errorf("expected common_name='Eastern Bluebird', got %q", q.Get("common_name"))
			}
			_ = json.NewEncoder(w).Encode(DetectionsResponse{
				Data: []Detection{
					{ID: 42, Date: "2026-08-29", CommonName: "Eastern Bluebird", Confidence: 0.91, ClipName: "eb.wav"},
					{ID: 43, Date: "2026-08-29", CommonName: "Eastern Bluebird", Confidence: 0.40, ClipName: "eb2.wav"},
				},
			})
		case "/api/v2/detections/42":
			_ = json.NewEncoder(w).Encode(Detection{
				ID: 42, Date: "2026-08-29", CommonName: "Eastern Bluebird", Confidence: 0.91, ClipName: "eb.wav",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "http://clips.local:8091", 2*time.Second)

	results, err := c.SearchDetections(context.Background(), "2026-08-29", "Eastern Bluebird", 0.70, 10)
	if err != nil {
		t.Fatalf("SearchDetections failed: %v", err)
	}
	if len(results) != 1 || results[0].ID != 42 {
		t.Fatalf("unexpected search results: %+v", results)
	}

	detail, err := c.GetDetectionDetail(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetDetectionDetail failed: %v", err)
	}
	if detail.ID != 42 || detail.ClipURL != "http://clips.local:8091/2026/08/eb.wav" {
		t.Fatalf("unexpected detection detail: %+v", detail)
	}

	if _, err := c.GetDetectionDetail(context.Background(), 0); err == nil {
		t.Fatal("expected error for invalid detection id 0")
	}
}

func TestGetDailySummary(t *testing.T) {
	t.Run("direct daily endpoint with date param", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v2/analytics/species/daily" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			if r.URL.Query().Get("date") != "2026-09-01" {
				t.Errorf("expected date=2026-09-01, got %q", r.URL.Query().Get("date"))
			}
			_ = json.NewEncoder(w).Encode([]DailySpeciesItem{
				{Date: "2026-09-01", CommonName: "Carolina Wren", SpeciesCode: "carwre", Count: 14, AvgConfidence: 0.89},
			})
		}))
		defer srv.Close()

		c := NewClient(srv.URL, srv.URL, 2*time.Second)
		got, err := c.GetDailySummary(context.Background(), "2026-09-01")
		if err != nil {
			t.Fatalf("GetDailySummary failed: %v", err)
		}
		if len(got) != 1 || got[0].SpeciesCode != "carwre" || got[0].Count != 14 {
			t.Fatalf("unexpected daily summary: %+v", got)
		}
	})

	t.Run("wrapped data response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []DailySpeciesItem{
					{CommonName: "Northern Cardinal", SpeciesCode: "norcar", Count: 7},
				},
			})
		}))
		defer srv.Close()

		c := NewClient(srv.URL, srv.URL, 2*time.Second)
		got, err := c.GetDailySummary(context.Background(), "")
		if err != nil {
			t.Fatalf("GetDailySummary wrapped failed: %v", err)
		}
		if len(got) != 1 || got[0].SpeciesCode != "norcar" {
			t.Fatalf("unexpected wrapped daily summary: %+v", got)
		}
	})

	t.Run("graceful 404 fallback to species summary", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/analytics/species/daily":
				http.NotFound(w, r)
			case "/api/v2/analytics/species/summary":
				_ = json.NewEncoder(w).Encode([]SpeciesSummaryItem{
					{ScientificName: "Sialia sialis", CommonName: "Eastern Bluebird", SpeciesCode: "easblu", Count: 9, FirstHeard: "06:12", LastHeard: "18:45", AvgConfidence: 0.90, MaxConfidence: 0.99},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := NewClient(srv.URL, srv.URL, 2*time.Second)
		got, err := c.GetDailySummary(context.Background(), "2026-09-01")
		if err != nil {
			t.Fatalf("GetDailySummary fallback failed: %v", err)
		}
		if len(got) != 1 || got[0].CommonName != "Eastern Bluebird" || got[0].Date != "2026-09-01" {
			t.Fatalf("unexpected fallback daily summary: %+v", got)
		}
	})

	t.Run("non-404 error does not fall back", func(t *testing.T) {
		summaryCalled := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/analytics/species/summary" {
				summaryCalled = true
			}
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		defer srv.Close()

		c := NewClient(srv.URL, srv.URL, 2*time.Second)
		if _, err := c.GetDailySummary(context.Background(), ""); err == nil {
			t.Fatal("expected error on HTTP 500")
		}
		if summaryCalled {
			t.Fatal("should not fall back to species summary on HTTP 500")
		}
	})
}

func TestGetSpeciesAccumulationAndPhenology(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/analytics/species/accumulation":
			if r.URL.Query().Get("days") != "90" {
				t.Errorf("expected days=90, got %q", r.URL.Query().Get("days"))
			}
			_ = json.NewEncoder(w).Encode([]AccumulationPoint{
				{Date: "2026-08-01", CumulativeSpecies: 40, NewSpecies: 2, TotalDetections: 120},
				{Date: "2026-08-02", CumulativeSpecies: 41, NewSpecies: 1, TotalDetections: 145},
			})
		case "/api/v2/analytics/species/phenology":
			if r.URL.Query().Get("species") != "Ruby-throated Hummingbird" {
				t.Errorf("expected species query param, got %q", r.URL.Query().Get("species"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []PhenologyItem{
					{CommonName: "Ruby-throated Hummingbird", ScientificName: "Archilochus colubris", SpeciesCode: "rthhum", Month: 4, Count: 18, FirstHeardDate: "2026-04-06"},
				},
			})
		case "/api/v2/analytics/species/detections/new":
			_ = json.NewEncoder(w).Encode([]NewArrivalItem{
				{CommonName: "Wood Thrush", ScientificName: "Hylocichla mustelina", FirstHeardDate: "2026-04-20", CountInPeriod: 3},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, srv.URL, 2*time.Second)

	acc, err := c.GetSpeciesAccumulation(context.Background(), 90)
	if err != nil {
		t.Fatalf("GetSpeciesAccumulation failed: %v", err)
	}
	if len(acc) != 2 || acc[1].CumulativeSpecies != 41 {
		t.Fatalf("unexpected accumulation response: %+v", acc)
	}

	phen, err := c.GetSpeciesPhenology(context.Background(), "Ruby-throated Hummingbird")
	if err != nil {
		t.Fatalf("GetSpeciesPhenology failed: %v", err)
	}
	if len(phen) != 1 || phen[0].SpeciesCode != "rthhum" {
		t.Fatalf("unexpected phenology response: %+v", phen)
	}

	arr, err := c.GetNewArrivals(context.Background())
	if err != nil {
		t.Fatalf("GetNewArrivals failed: %v", err)
	}
	if len(arr) != 1 || arr[0].CommonName != "Wood Thrush" {
		t.Fatalf("unexpected arrivals response: %+v", arr)
	}
}

func TestCheckHealth(t *testing.T) {
	apiOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/streams/health":
			_ = json.NewEncoder(w).Encode([]StreamHealthItem{
				{Name: "porch-mic", IsHealthy: true, IsReceivingData: true, BytesPerSecond: 32000},
			})
		case "/api/v2/system/info":
			_ = json.NewEncoder(w).Encode(SystemInfo{Hostname: "birdnet-ct122", NumCPU: 4})
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiOK.Close()

	t.Run("all healthy", func(t *testing.T) {
		clipsOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer clipsOK.Close()

		c := NewClient(apiOK.URL, clipsOK.URL, 2*time.Second)
		diag := c.CheckHealth(context.Background())
		if !diag.APIReachable {
			t.Fatalf("expected APIReachable=true, got error: %s", diag.APIError)
		}
		if len(diag.Streams) != 1 || diag.Streams[0].Name != "porch-mic" {
			t.Fatalf("unexpected streams: %+v", diag.Streams)
		}
		if diag.System == nil || diag.System.Hostname != "birdnet-ct122" {
			t.Fatalf("unexpected system info: %+v", diag.System)
		}
		if !diag.ClipsReachable || diag.ClipsHTTPStatus != http.StatusOK {
			t.Fatalf("expected clips reachable 200, got %+v", diag)
		}
		if diag.ClipsHint != "" {
			t.Fatalf("expected empty hint on 200, got %q", diag.ClipsHint)
		}
	})

	t.Run("clips 403 caddy permission trap", func(t *testing.T) {
		clips403 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer clips403.Close()

		c := NewClient(apiOK.URL, clips403.URL, 2*time.Second)
		diag := c.CheckHealth(context.Background())
		if !diag.APIReachable {
			t.Fatalf("expected APIReachable=true")
		}
		if diag.ClipsReachable {
			t.Fatalf("expected ClipsReachable=false on 403")
		}
		if diag.ClipsHTTPStatus != http.StatusForbidden {
			t.Fatalf("expected ClipsHTTPStatus=403, got %d", diag.ClipsHTTPStatus)
		}
		if !strings.Contains(strings.ToLower(diag.ClipsHint), "caddy") || !strings.Contains(strings.ToLower(diag.ClipsHint), "permission") {
			t.Fatalf("expected actionable Caddy permission hint, got %q", diag.ClipsHint)
		}
	})

	t.Run("clips 405 HEAD falls back to GET", func(t *testing.T) {
		clipsNoHead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer clipsNoHead.Close()

		c := NewClient(apiOK.URL, clipsNoHead.URL, 2*time.Second)
		diag := c.CheckHealth(context.Background())
		if !diag.ClipsReachable || diag.ClipsHTTPStatus != http.StatusOK {
			t.Fatalf("expected fallback GET 200, got %+v", diag)
		}
	})

	t.Run("unreachable API and clips", func(t *testing.T) {
		dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		deadURL := dead.URL
		dead.Close()

		c := NewClient(deadURL, deadURL, 500*time.Millisecond)
		diag := c.CheckHealth(context.Background())
		if diag.APIReachable || diag.APIError == "" {
			t.Fatalf("expected API unreachable with error, got %+v", diag)
		}
		if diag.ClipsReachable || diag.ClipsError == "" {
			t.Fatalf("expected clips unreachable with error, got %+v", diag)
		}
	})
}

func TestDownloadClip(t *testing.T) {
	payload := bytes.Repeat([]byte("A"), 128)
	clipsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2026/08/sialia_sialis_96p_20260829T192351Z.wav" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer clipsSrv.Close()

	c := NewClient("http://127.0.0.1:1", clipsSrv.URL, 2*time.Second)

	data, err := c.DownloadClip(context.Background(), "sialia_sialis_96p_20260829T192351Z.wav", "2026-08-29", 1024)
	if err != nil {
		t.Fatalf("DownloadClip failed: %v", err)
	}
	if !bytes.Equal(data, payload) {
		t.Fatalf("downloaded payload mismatch")
	}

	if _, err := c.DownloadClip(context.Background(), "sialia_sialis_96p_20260829T192351Z.wav", "2026-08-29", 64); err == nil {
		t.Fatal("expected size limit error")
	}

	if _, err := c.DownloadClip(context.Background(), "missing.wav", "2026-08-29", 1024); err == nil {
		t.Fatal("expected error for 404 clip")
	}

	if _, err := c.DownloadClip(context.Background(), "", "2026-08-29", 1024); err == nil {
		t.Fatal("expected error for empty clip name")
	}
}
