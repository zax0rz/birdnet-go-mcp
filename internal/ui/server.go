package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// DefaultAddr is the default loopback address for the local web UI server.
const DefaultAddr = "127.0.0.1:8093"

const maxRequestBodyBytes = 1 << 20 // 1 MiB

// Config represents the BirdNET MCP configuration exposed to the web UI.
type Config struct {
	BirdNETURL      string `json:"birdnetUrl"`
	ClipsURL        string `json:"clipsUrl"`
	AuthMode        string `json:"authMode"` // "none" | "basic" | "bearer"
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	HasPassword     bool   `json:"hasPassword,omitempty"`
	ClearPassword   bool   `json:"clearPassword,omitempty"`
	Token           string `json:"token,omitempty"`
	HasToken        bool   `json:"hasToken,omitempty"`
	ClearToken      bool   `json:"clearToken,omitempty"`
	TimeoutSeconds  int    `json:"timeoutSeconds"`
	AutoUpdateCheck bool   `json:"autoUpdateCheck"`
	ConfigPath      string `json:"configPath,omitempty"`
}

// StreamStatus describes a single audio ingest stream reported by BirdNET-Go.
type StreamStatus struct {
	Name                 string  `json:"name"`
	Type                 string  `json:"type"`
	IsHealthy            bool    `json:"isHealthy"`
	ProcessState         string  `json:"processState"`
	BytesPerSecond       float64 `json:"bytesPerSecond"`
	LastDataReceived     string  `json:"lastDataReceived,omitempty"`
	TimeSinceDataSeconds float64 `json:"timeSinceDataSeconds,omitempty"`
	IsReceivingData      bool    `json:"isReceivingData"`
	RestartCount         int     `json:"restartCount"`
}

// ClipProbe reports HTTP reachability of the clips file server.
type ClipProbe struct {
	URL        string `json:"url"`
	Checked    bool   `json:"checked"`
	Reachable  bool   `json:"reachable"`
	StatusCode int    `json:"statusCode,omitempty"`
	Error      string `json:"error,omitempty"`
}

// ConnectionDiagnostic is returned by POST /api/test-connection.
type ConnectionDiagnostic struct {
	Reachable        bool           `json:"reachable"`
	LatencyMs        int64          `json:"latencyMs"`
	BirdNETURL       string         `json:"birdnetUrl"`
	ClipsURL         string         `json:"clipsUrl,omitempty"`
	StatusCode       int            `json:"statusCode,omitempty"`
	Hostname         string         `json:"hostname,omitempty"`
	OSDisplay        string         `json:"osDisplay,omitempty"`
	Environment      string         `json:"environment,omitempty"`
	AppUptimeSeconds int64          `json:"appUptimeSeconds,omitempty"`
	Streams          []StreamStatus `json:"streams"`
	ClipsProbe       *ClipProbe     `json:"clipsProbe,omitempty"`
	Error            string         `json:"error,omitempty"`
	ErrorCode        string         `json:"errorCode,omitempty"` // e.g. "clips_403", "api_401", "unreachable", "timeout"
	Hints            []string       `json:"hints,omitempty"`
}

// HarnessInfo describes an AI client harness setup card.
type HarnessInfo struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	Mode             string `json:"mode"`      // "npx" | "binary"
	Transport        string `json:"transport"` // "stdio" | "http" | "cli"
	ConfigPath       string `json:"configPath,omitempty"`
	SnippetFormat    string `json:"snippetFormat"` // "json" | "bash" | "text"
	Snippet          string `json:"snippet"`
	SecondarySnippet string `json:"secondarySnippet,omitempty"`
	SecondaryLabel   string `json:"secondaryLabel,omitempty"`
	CanAutoInstall   bool   `json:"canAutoInstall"`
	Installed        bool   `json:"installed"`
	InstallNote      string `json:"installNote,omitempty"`
}

// InstallResult is returned by POST /api/harnesses/install.
type InstallResult struct {
	ID         string `json:"id"`
	Installed  bool   `json:"installed"`
	ConfigPath string `json:"configPath,omitempty"`
	BackupPath string `json:"backupPath,omitempty"`
	Message    string `json:"message"`
}

// DetectionPreview is a concise recent detection for Activity & Updates.
type DetectionPreview struct {
	ID             int     `json:"id"`
	Timestamp      string  `json:"timestamp"`
	CommonName     string  `json:"commonName"`
	ScientificName string  `json:"scientificName"`
	SpeciesCode    string  `json:"speciesCode"`
	Confidence     float64 `json:"confidence"`
	ClipURL        string  `json:"clipUrl,omitempty"`
	ClipName       string  `json:"clipName,omitempty"`
	IsNewSpecies   bool    `json:"isNewSpecies,omitempty"`
}

// StationSnapshot is returned by GET /api/station.
type StationSnapshot struct {
	Online            bool               `json:"online"`
	CheckedAt         string             `json:"checkedAt"`
	BirdNETURL        string             `json:"birdnetUrl"`
	Hostname          string             `json:"hostname,omitempty"`
	OSDisplay         string             `json:"osDisplay,omitempty"`
	Environment       string             `json:"environment,omitempty"`
	UptimeSeconds     int64              `json:"uptimeSeconds,omitempty"`
	AppUptimeSeconds  int64              `json:"appUptimeSeconds,omitempty"`
	TodayCount        *int               `json:"todayCount,omitempty"`
	TodaySpeciesCount *int               `json:"todaySpeciesCount,omitempty"`
	Streams           []StreamStatus     `json:"streams"`
	RecentDetections  []DetectionPreview `json:"recentDetections"`
	Error             string             `json:"error,omitempty"`
	CurrentVersion    string             `json:"currentVersion,omitempty"`
	InstallMethod     string             `json:"installMethod,omitempty"`
}

// UpdateStatus is returned by GET /api/update/check.
type UpdateStatus struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	InstallMethod   string `json:"installMethod"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	CheckedAt       string `json:"checkedAt"`
	CanApply        bool   `json:"canApply"`
	ManualCommand   string `json:"manualCommand,omitempty"`
	Error           string `json:"error,omitempty"`
}

// UpdateApplyResult is returned by POST /api/update/apply.
type UpdateApplyResult struct {
	Applied        bool   `json:"applied"`
	CurrentVersion string `json:"currentVersion"`
	TargetVersion  string `json:"targetVersion,omitempty"`
	Message        string `json:"message"`
	RestartNeeded  bool   `json:"restartNeeded"`
}

// Backend connects the local UI HTTP server to config, client, harness, and updater packages.
// Implement this interface in cmd/birdnet-mcp/main.go to avoid circular dependencies.
type Backend interface {
	GetConfig(ctx context.Context) (Config, error)
	SaveConfig(ctx context.Context, cfg Config) (Config, error)
	TestConnection(ctx context.Context, cfg Config) (ConnectionDiagnostic, error)
	ListHarnesses(ctx context.Context, mode string) ([]HarnessInfo, error)
	InstallHarness(ctx context.Context, id, mode string) (InstallResult, error)
	GetStationSnapshot(ctx context.Context) (StationSnapshot, error)
	CheckUpdate(ctx context.Context) (UpdateStatus, error)
	ApplyUpdate(ctx context.Context) (UpdateApplyResult, error)
}

// Option customizes a Server instance.
type Option func(*Server)

// WithAddr overrides the listen address (defaults to 127.0.0.1:8093).
func WithAddr(addr string) Option {
	return func(s *Server) {
		if addr != "" {
			s.addr = addr
		}
	}
}

// WithAllowedOrigins adds explicit Origin values permitted on mutating API requests.
func WithAllowedOrigins(origins ...string) Option {
	return func(s *Server) {
		for _, o := range origins {
			o = strings.TrimSpace(o)
			if o != "" {
				s.allowedOrigins[strings.ToLower(o)] = struct{}{}
			}
		}
	}
}

// WithAllowedHosts adds explicit Host values (host without port) permitted on API requests.
func WithAllowedHosts(hosts ...string) Option {
	return func(s *Server) {
		for _, h := range hosts {
			h = strings.TrimSpace(strings.ToLower(h))
			if h != "" {
				s.allowedHosts[h] = struct{}{}
			}
		}
	}
}

// WithStaticFS overrides the embedded React build filesystem (primarily for testing).
func WithStaticFS(fsys fs.FS) Option {
	return func(s *Server) {
		s.staticFS = fsys
	}
}

// Server serves the embedded React setup console and local JSON API.
type Server struct {
	backend        Backend
	addr           string
	staticFS       fs.FS
	allowedOrigins map[string]struct{}
	allowedHosts   map[string]struct{}
	handler        http.Handler
}

// NewServer constructs a UI Server wired to backend.
func NewServer(backend Backend, opts ...Option) (*Server, error) {
	if backend == nil {
		return nil, errors.New("ui: backend must not be nil")
	}

	s := &Server{
		backend:        backend,
		addr:           DefaultAddr,
		allowedOrigins: make(map[string]struct{}),
		allowedHosts:   make(map[string]struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}

	if s.staticFS == nil {
		dist, err := DistFS()
		if err != nil {
			return nil, fmt.Errorf("ui: load embedded dist: %w", err)
		}
		s.staticFS = dist
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/test-connection", s.handleTestConnection)
	mux.HandleFunc("/api/harnesses", s.handleListHarnesses)
	mux.HandleFunc("/api/harnesses/install", s.handleInstallHarness)
	mux.HandleFunc("/api/station", s.handleStation)
	mux.HandleFunc("/api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("/api/update/apply", s.handleUpdateApply)
	mux.HandleFunc("/api/", s.handleAPINotFound)
	mux.HandleFunc("/", s.handleSPA)

	s.handler = s.withSecurityHeaders(mux)
	return s, nil
}

// Addr returns the configured bind address.
func (s *Server) Addr() string {
	return s.addr
}

// Handler returns the root http.Handler for embedding or httptest.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ListenAndServe starts the HTTP server on s.addr and shuts down gracefully when ctx ends.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("ui: listen %s: %w", s.addr, err)
	}
	return s.Serve(ctx, ln)
}

// Serve accepts connections on ln and shuts down gracefully when ctx ends.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	httpSrv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return nil
	}
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")

		if strings.HasPrefix(r.URL.Path, "/api/") {
			if !s.isAllowedHost(r.Host) {
				writeError(w, http.StatusForbidden, "host not permitted")
				return
			}
			if isMutatingMethod(r.Method) {
				if err := s.validateCSRF(r); err != nil {
					writeError(w, http.StatusForbidden, err.Error())
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func (s *Server) isAllowedHost(rawHost string) bool {
	host := extractHostname(rawHost)
	if host == "" {
		return false
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	_, ok := s.allowedHosts[host]
	return ok
}

func (s *Server) validateCSRF(r *http.Request) error {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return errors.New("cross-site request blocked")
	}

	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return nil
	}
	if origin == "null" {
		return errors.New("null origin blocked")
	}
	if _, ok := s.allowedOrigins[strings.ToLower(origin)]; ok {
		return nil
	}

	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("invalid origin header")
	}
	if !strings.EqualFold(u.Host, r.Host) {
		return errors.New("cross-origin request blocked")
	}
	return nil
}

func extractHostname(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.ToLower(strings.Trim(h, "[]"))
	}
	return strings.ToLower(strings.Trim(hostport, "[]"))
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.backend.GetConfig(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, cfg)

	case http.MethodPost:
		var cfg Config
		if err := readJSON(w, r, &cfg); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := normalizeAndValidateConfig(&cfg); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		saved, err := s.backend.SaveConfig(r.Context(), cfg)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)

	default:
		writeMethodNotAllowed(w, "GET, POST")
	}
}

func (s *Server) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, "POST")
		return
	}
	var cfg Config
	if err := readJSON(w, r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := normalizeAndValidateConfig(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	diag, err := s.backend.TestConnection(r.Context(), cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if diag.Streams == nil {
		diag.Streams = []StreamStatus{}
	}
	writeJSON(w, http.StatusOK, diag)
}

func (s *Server) handleListHarnesses(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, "GET")
		return
	}
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = "npx"
	}
	if mode != "npx" && mode != "binary" {
		writeError(w, http.StatusBadRequest, "mode must be 'npx' or 'binary'")
		return
	}
	list, err := s.backend.ListHarnesses(r.Context(), mode)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []HarnessInfo{}
	}
	writeJSON(w, http.StatusOK, list)
}

type installHarnessRequest struct {
	ID              string `json:"id"`
	Mode            string `json:"mode"`
	ConfirmedBackup bool   `json:"confirmedBackup"`
}

func (s *Server) handleInstallHarness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, "POST")
		return
	}
	var req installHarnessRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "harness id is required")
		return
	}
	if req.Mode == "" {
		req.Mode = "npx"
	}
	if req.Mode != "npx" && req.Mode != "binary" {
		writeError(w, http.StatusBadRequest, "mode must be 'npx' or 'binary'")
		return
	}
	if !req.ConfirmedBackup {
		writeError(w, http.StatusBadRequest, "backup confirmation is required before modifying client config")
		return
	}
	res, err := s.backend.InstallHarness(r.Context(), req.ID, req.Mode)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, "GET")
		return
	}
	snap, err := s.backend.GetStationSnapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if snap.Streams == nil {
		snap.Streams = []StreamStatus{}
	}
	if snap.RecentDetections == nil {
		snap.RecentDetections = []DetectionPreview{}
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, "GET")
		return
	}
	status, err := s.backend.CheckUpdate(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, "POST")
		return
	}
	res, err := s.backend.ApplyUpdate(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "api endpoint not found")
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, "GET, HEAD")
		return
	}

	clean := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		s.serveStaticFile(w, r, "index.html", true)
		return
	}

	if info, err := fs.Stat(s.staticFS, rel); err == nil && !info.IsDir() {
		isIndex := rel == "index.html"
		s.serveStaticFile(w, r, rel, isIndex)
		return
	}

	// Do not mask missing hashed assets with index.html.
	if strings.HasPrefix(rel, "assets/") {
		http.NotFound(w, r)
		return
	}

	// SPA fallback to index.html for client-side routes.
	s.serveStaticFile(w, r, "index.html", true)
}

func (s *Server) serveStaticFile(w http.ResponseWriter, r *http.Request, name string, noCache bool) {
	data, err := fs.ReadFile(s.staticFS, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if ext := filepath.Ext(name); ext != "" {
		if ct := mime.TypeByExtension(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
	}
	if noCache {
		w.Header().Set("Cache-Control", "no-cache")
	} else if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}

	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

func normalizeAndValidateConfig(cfg *Config) error {
	cfg.BirdNETURL = strings.TrimSpace(cfg.BirdNETURL)
	cfg.ClipsURL = strings.TrimSpace(cfg.ClipsURL)
	cfg.AuthMode = strings.TrimSpace(strings.ToLower(cfg.AuthMode))
	if cfg.AuthMode == "" {
		cfg.AuthMode = "none"
	}

	if err := validateHTTPURL(cfg.BirdNETURL, true); err != nil {
		return fmt.Errorf("birdnetUrl: %w", err)
	}
	if err := validateHTTPURL(cfg.ClipsURL, false); err != nil {
		return fmt.Errorf("clipsUrl: %w", err)
	}

	switch cfg.AuthMode {
	case "none", "basic", "bearer":
	default:
		return errors.New("authMode must be 'none', 'basic', or 'bearer'")
	}

	if cfg.TimeoutSeconds == 0 {
		cfg.TimeoutSeconds = 5
	}
	if cfg.TimeoutSeconds < 1 || cfg.TimeoutSeconds > 60 {
		return errors.New("timeoutSeconds must be between 1 and 60")
	}
	return nil
}

func validateHTTPURL(raw string, required bool) error {
	if raw == "" {
		if required {
			return errors.New("is required")
		}
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("must use http or https scheme")
	}
	if u.Host == "" {
		return errors.New("must include a host")
	}
	return nil
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	defer r.Body.Close()

	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is required")
		}
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeMethodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}
