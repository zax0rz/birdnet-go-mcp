package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeBackend struct {
	mu            sync.Mutex
	cfg           Config
	lastSaved     Config
	lastTest      Config
	lastMode      string
	lastInstallID string
	diag          ConnectionDiagnostic
	harnesses     []HarnessInfo
	installRes    InstallResult
	snapshot      StationSnapshot
	updateStatus  UpdateStatus
	updateApply   UpdateApplyResult
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		cfg: Config{
			BirdNETURL:      "http://192.0.2.10:8080",
			ClipsURL:        "http://192.0.2.10:8091",
			AuthMode:        "none",
			TimeoutSeconds:  5,
			AutoUpdateCheck: true,
			ConfigPath:      "/home/test/.config/birdnet-mcp/config.json",
		},
		diag: ConnectionDiagnostic{
			Reachable:  true,
			LatencyMs:  14,
			BirdNETURL: "http://192.0.2.10:8080",
			StatusCode: 200,
			Streams:    []StreamStatus{{Name: "mic-1", Type: "rtsp", IsHealthy: true, ProcessState: "running", BytesPerSecond: 75000}},
			ClipsProbe: &ClipProbe{URL: "http://192.0.2.10:8091", Checked: true, Reachable: false, StatusCode: 403},
			ErrorCode:  "clips_403",
		},
		harnesses: []HarnessInfo{
			{ID: "claude-desktop", Name: "Claude Desktop", Transport: "stdio", Snippet: "{}", CanAutoInstall: true},
		},
		installRes: InstallResult{
			ID:         "claude-desktop",
			Installed:  true,
			ConfigPath: "/tmp/claude_desktop_config.json",
			BackupPath: "/tmp/claude_desktop_config.json.bak",
			Message:    "Installed successfully.",
		},
		snapshot: StationSnapshot{
			Online:           false,
			CheckedAt:        "2026-12-20T02:15:00Z",
			BirdNETURL:       "http://192.0.2.10:8080",
			Error:            "connection refused",
			CurrentVersion:   "v1.0.0",
			InstallMethod:    "binary",
			RecentDetections: nil, // ensure server normalizes nil -> []
		},
		updateStatus: UpdateStatus{
			CurrentVersion:  "v1.0.0",
			LatestVersion:   "v1.1.0",
			UpdateAvailable: true,
			InstallMethod:   "binary",
			CanApply:        true,
			CheckedAt:       "2026-12-20T02:15:00Z",
		},
		updateApply: UpdateApplyResult{
			Applied:        true,
			CurrentVersion: "v1.1.0",
			TargetVersion:  "v1.1.0",
			Message:        "Updated to v1.1.0",
			RestartNeeded:  true,
		},
	}
}

func (f *fakeBackend) GetConfig(context.Context) (Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg, nil
}

func (f *fakeBackend) SaveConfig(_ context.Context, cfg Config) (Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSaved = cfg
	f.cfg = cfg
	return cfg, nil
}

func (f *fakeBackend) TestConnection(_ context.Context, cfg Config) (ConnectionDiagnostic, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastTest = cfg
	return f.diag, nil
}

func (f *fakeBackend) ListHarnesses(_ context.Context, mode string) ([]HarnessInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastMode = mode
	out := make([]HarnessInfo, len(f.harnesses))
	for i, h := range f.harnesses {
		h.Mode = mode
		out[i] = h
	}
	return out, nil
}

func (f *fakeBackend) InstallHarness(_ context.Context, id, mode string) (InstallResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastInstallID = id
	f.lastMode = mode
	return f.installRes, nil
}

func (f *fakeBackend) GetStationSnapshot(context.Context) (StationSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshot, nil
}

func (f *fakeBackend) CheckUpdate(context.Context) (UpdateStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.updateStatus, nil
}

func (f *fakeBackend) ApplyUpdate(context.Context) (UpdateApplyResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.updateApply, nil
}

func newTestServer(t *testing.T, opts ...Option) (*Server, *fakeBackend) {
	t.Helper()
	fb := newFakeBackend()
	srv, err := NewServer(fb, opts...)
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	return srv, fb
}

func doJSONReq(srv *Server, method, target, host, origin string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	return rr
}

func TestConfigEndpointsAndValidation(t *testing.T) {
	srv, fb := newTestServer(t)

	// GET /api/config
	rr := doJSONReq(srv, http.MethodGet, "/api/config", "127.0.0.1:8093", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/config status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	var got Config
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if got.BirdNETURL != "http://192.0.2.10:8080" {
		t.Fatalf("unexpected birdnetUrl: %q", got.BirdNETURL)
	}

	// POST /api/config valid
	payload := Config{
		BirdNETURL:      "http://192.0.2.20:8080",
		ClipsURL:        "http://192.0.2.20:8091",
		AuthMode:        "bearer",
		Token:           "secret",
		TimeoutSeconds:  10,
		AutoUpdateCheck: false,
	}
	rr = doJSONReq(srv, http.MethodPost, "/api/config", "127.0.0.1:8093", "http://127.0.0.1:8093", payload)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/config status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	if fb.lastSaved.BirdNETURL != "http://192.0.2.20:8080" || fb.lastSaved.TimeoutSeconds != 10 {
		t.Fatalf("backend received unexpected config: %+v", fb.lastSaved)
	}

	// POST /api/config invalid URL
	rr = doJSONReq(srv, http.MethodPost, "/api/config", "127.0.0.1:8093", "http://127.0.0.1:8093", Config{
		BirdNETURL: "ftp://bad.host",
		AuthMode:   "none",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid URL status = %d, want 400; body=%s", rr.Code, rr.Body.String())
	}
}

func TestTestConnectionAndHarnessesAndUpdates(t *testing.T) {
	srv, fb := newTestServer(t)

	// POST /api/test-connection
	rr := doJSONReq(srv, http.MethodPost, "/api/test-connection", "localhost:8093", "http://localhost:8093", Config{
		BirdNETURL: "http://192.0.2.10:8080",
		ClipsURL:   "http://192.0.2.10:8091",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/test-connection status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var diag ConnectionDiagnostic
	if err := json.Unmarshal(rr.Body.Bytes(), &diag); err != nil {
		t.Fatalf("decode diag: %v", err)
	}
	if diag.ErrorCode != "clips_403" || diag.ClipsProbe == nil || diag.ClipsProbe.StatusCode != 403 {
		t.Fatalf("unexpected diagnostic: %+v", diag)
	}

	// GET /api/harnesses?mode=binary
	rr = doJSONReq(srv, http.MethodGet, "/api/harnesses?mode=binary", "localhost:8093", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/harnesses status = %d, body=%s", rr.Code, rr.Body.String())
	}
	if fb.lastMode != "binary" {
		t.Fatalf("lastMode = %q, want binary", fb.lastMode)
	}

	// Invalid harness mode
	rr = doJSONReq(srv, http.MethodGet, "/api/harnesses?mode=pip", "localhost:8093", "", nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid mode status = %d, want 400", rr.Code)
	}

	// POST /api/harnesses/install requires confirmedBackup
	rr = doJSONReq(srv, http.MethodPost, "/api/harnesses/install", "localhost:8093", "http://localhost:8093", map[string]any{
		"id":              "claude-desktop",
		"mode":            "npx",
		"confirmedBackup": false,
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("install without confirm status = %d, want 400", rr.Code)
	}

	// POST /api/harnesses/install with confirmedBackup
	rr = doJSONReq(srv, http.MethodPost, "/api/harnesses/install", "localhost:8093", "http://localhost:8093", map[string]any{
		"id":              "claude-desktop",
		"mode":            "npx",
		"confirmedBackup": true,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("install status = %d, body=%s", rr.Code, rr.Body.String())
	}
	if fb.lastInstallID != "claude-desktop" {
		t.Fatalf("lastInstallID = %q", fb.lastInstallID)
	}

	// GET /api/station normalizes nil slices to []
	rr = doJSONReq(srv, http.MethodGet, "/api/station", "localhost:8093", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/station status = %d, body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"recentDetections":[]`) {
		t.Fatalf("expected empty JSON array for recentDetections, got %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"streams":[]`) {
		t.Fatalf("expected empty JSON array for streams, got %s", rr.Body.String())
	}

	// GET /api/update/check & POST /api/update/apply
	rr = doJSONReq(srv, http.MethodGet, "/api/update/check", "localhost:8093", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/update/check status = %d", rr.Code)
	}
	rr = doJSONReq(srv, http.MethodPost, "/api/update/apply", "localhost:8093", "http://localhost:8093", map[string]any{})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/update/apply status = %d", rr.Code)
	}
}

func TestSecurityHostAndCSRFChecks(t *testing.T) {
	srv, _ := newTestServer(t, WithAllowedOrigins("http://localhost:5173"))

	// Block DNS-rebinding Host header
	rr := doJSONReq(srv, http.MethodGet, "/api/config", "evil.example.com:8093", "", nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("evil Host status = %d, want 403", rr.Code)
	}

	// Block cross-origin POST from untrusted website
	rr = doJSONReq(srv, http.MethodPost, "/api/config", "127.0.0.1:8093", "https://evil.example.com", Config{
		BirdNETURL: "http://192.0.2.10:8080",
	})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("evil Origin status = %d, want 403", rr.Code)
	}

	// Block cross-origin POST from different localhost port unless explicitly allowed
	rr = doJSONReq(srv, http.MethodPost, "/api/config", "127.0.0.1:8093", "http://localhost:3000", Config{
		BirdNETURL: "http://192.0.2.10:8080",
	})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("unlisted localhost Origin status = %d, want 403", rr.Code)
	}

	// Block Sec-Fetch-Site: cross-site
	req := httptest.NewRequest(http.MethodPost, "/api/update/apply", bytes.NewBufferString(`{}`))
	req.Host = "127.0.0.1:8093"
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rr = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("cross-site Sec-Fetch-Site status = %d, want 403", rr.Code)
	}

	// Allow explicitly allowlisted dev origin
	rr = doJSONReq(srv, http.MethodPost, "/api/update/apply", "127.0.0.1:8093", "http://localhost:5173", map[string]any{})
	if rr.Code != http.StatusOK {
		t.Fatalf("allowlisted Origin status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}

	// Block null origin
	rr = doJSONReq(srv, http.MethodPost, "/api/update/apply", "127.0.0.1:8093", "null", map[string]any{})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("null Origin status = %d, want 403", rr.Code)
	}
}

func TestEmbeddedSPAServingAndFallback(t *testing.T) {
	srv, _ := newTestServer(t)

	// Root serves index.html
	rr := doJSONReq(srv, http.MethodGet, "/", "127.0.0.1:8093", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "birdnet-go-mcp") {
		t.Fatalf("expected embedded index.html, got: %s", rr.Body.String())
	}
	if rr.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected no-cache on index.html, got %q", rr.Header().Get("Cache-Control"))
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}

	// Client route falls back to index.html
	rr = doJSONReq(srv, http.MethodGet, "/harnesses", "127.0.0.1:8093", "", nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "<div id=\"root\"></div>") {
		t.Fatalf("SPA fallback failed: status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Embedded icon.svg is served
	rr = doJSONReq(srv, http.MethodGet, "/icon.svg", "127.0.0.1:8093", "", nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "<svg") {
		t.Fatalf("GET /icon.svg failed: status=%d", rr.Code)
	}

	// Missing API endpoint returns JSON 404 (not SPA HTML)
	rr = doJSONReq(srv, http.MethodGet, "/api/does-not-exist", "127.0.0.1:8093", "", nil)
	if rr.Code != http.StatusNotFound || !strings.Contains(rr.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("missing API status=%d ct=%q body=%s", rr.Code, rr.Header().Get("Content-Type"), rr.Body.String())
	}

	// Missing hashed asset returns 404 (not SPA HTML)
	rr = doJSONReq(srv, http.MethodGet, "/assets/missing.js", "127.0.0.1:8093", "", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("missing asset status=%d, want 404", rr.Code)
	}
}
