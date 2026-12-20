package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	maxAPIResponseBytes int64 = 5 * 1024 * 1024
	maxErrorBodyBytes         = 512
	maxRedirectHops           = 5
)

type httpStatusError struct {
	endpoint   string
	statusCode int
	body       string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("api error from %s (status %d): %s", e.endpoint, e.statusCode, e.body)
}

func unmarshalSlice[T any](data []byte, label string) ([]T, error) {
	var items []T
	origErr := json.Unmarshal(data, &items)
	if origErr == nil {
		return items, nil
	}
	var wrapped struct {
		Data []T `json:"data"`
	}
	if err := json.Unmarshal(data, &wrapped); err == nil && wrapped.Data != nil {
		return wrapped.Data, nil
	}
	return nil, fmt.Errorf("failed to parse %s json: %w", label, origErr)
}

// BirdNETClient provides typed read-only access to BirdNET-Go v2 API
type BirdNETClient struct {
	baseURL      string
	clipsBaseURL string
	username     string
	password     string
	authToken    string
	httpClient   *http.Client
}

// NewClient constructs a new BirdNETClient, respecting env vars
func NewClient(baseURL, clipsBaseURL string, timeout time.Duration) *BirdNETClient {
	if baseURL == "" {
		baseURL = os.Getenv("BIRDNET_BASE_URL")
		if baseURL == "" {
			baseURL = "http://localhost:8080"
		}
	}
	if clipsBaseURL == "" {
		clipsBaseURL = os.Getenv("CLIPS_BASE_URL")
		if clipsBaseURL == "" {
			clipsBaseURL = "http://localhost:8091"
		}
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	return &BirdNETClient{
		baseURL:      strings.TrimRight(baseURL, "/"),
		clipsBaseURL: strings.TrimRight(clipsBaseURL, "/"),
		username:     os.Getenv("BIRDNET_USERNAME"),
		password:     os.Getenv("BIRDNET_PASSWORD"),
		authToken:    os.Getenv("BIRDNET_AUTH_TOKEN"),
		httpClient: &http.Client{
			Timeout:       timeout,
			CheckRedirect: checkSameOriginRedirect,
		},
	}
}

// SetAuth sets HTTP Basic Auth credentials
func (c *BirdNETClient) SetAuth(username, password string) {
	c.username = username
	c.password = password
}

// SetToken sets Bearer authorization token
func (c *BirdNETClient) SetToken(token string) {
	c.authToken = token
}

// GetBaseURL returns the configured BirdNET-Go API base URL
func (c *BirdNETClient) GetBaseURL() string {
	return c.baseURL
}

// GetClipsBaseURL returns the configured base URL for audio clips
func (c *BirdNETClient) GetClipsBaseURL() string {
	return c.clipsBaseURL
}

func checkSameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirectHops {
		return errors.New("stopped after too many redirects")
	}
	if len(via) == 0 {
		return nil
	}
	orig := via[0].URL
	if !sameOriginURL(orig, req.URL) {
		return errors.New("refusing cross-origin redirect")
	}
	return nil
}

func sameOriginURL(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func (c *BirdNETClient) clipsSameOrigin() bool {
	base, err1 := url.Parse(c.baseURL)
	clips, err2 := url.Parse(c.clipsBaseURL)
	if err1 != nil || err2 != nil {
		return false
	}
	return sameOriginURL(base, clips)
}

func sanitizeStreamURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.User != nil {
		u.User = nil
	}
	return u.String()
}

func truncateErrorBody(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > maxErrorBodyBytes {
		return s[:maxErrorBodyBytes] + "..."
	}
	return s
}

func (c *BirdNETClient) applyAuth(req *http.Request) {
	if c.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.authToken)
	} else if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}
}

func (c *BirdNETClient) get(ctx context.Context, endpoint string) ([]byte, error) {
	reqURL := fmt.Sprintf("%s%s", c.baseURL, endpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "birdnet-go-mcp/1.0")
	if c.clipsSameOrigin() {
		c.applyAuth(req)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request failed for %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxAPIResponseBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	if int64(len(body)) > maxAPIResponseBytes {
		return nil, fmt.Errorf("response body from %s exceeds size limit of %d bytes", endpoint, maxAPIResponseBytes)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, &httpStatusError{
			endpoint:   endpoint,
			statusCode: resp.StatusCode,
			body:       truncateErrorBody(body),
		}
	}

	return body, nil
}

// DownloadClip downloads audio data for a clip up to maxBytes (default 5MB)
func (c *BirdNETClient) DownloadClip(ctx context.Context, clipName, detectionDate string, maxBytes int64) ([]byte, error) {
	clipURL := ResolveClipURL(c.clipsBaseURL, clipName, detectionDate)
	if clipURL == "" {
		return nil, fmt.Errorf("invalid or unsafe clip name: %s", clipName)
	}

	if maxBytes <= 0 {
		maxBytes = 5 * 1024 * 1024 // 5MB limit
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clipURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create clip download request: %w", err)
	}
	req.Header.Set("User-Agent", "birdnet-go-mcp/1.0")
	if c.clipsSameOrigin() {
		c.applyAuth(req)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch clip from %s: %w", clipURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("clip server returned status %d for %s", resp.StatusCode, clipURL)
	}

	limitedReader := io.LimitReader(resp.Body, maxBytes+1)
	data, err := io.ReadAll(limitedReader)
	if err != nil {
		return nil, fmt.Errorf("error reading clip stream: %w", err)
	}

	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("audio clip exceeds size limit of %d bytes", maxBytes)
	}

	return data, nil
}

// GetRecentDetections fetches recent detections from /api/v2/detections/recent or /api/v2/detections
func (c *BirdNETClient) GetRecentDetections(ctx context.Context, limit int, minConfidence float64, speciesCode string) ([]Detection, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	body, err := c.get(ctx, "/api/v2/detections/recent")
	var detections []Detection
	if err == nil {
		_ = json.Unmarshal(body, &detections)
	}

	if len(detections) == 0 {
		params := url.Values{}
		params.Set("limit", strconv.Itoa(limit*2))
		if speciesCode != "" {
			params.Set("species_code", speciesCode)
		}
		endpoint := fmt.Sprintf("/api/v2/detections?%s", params.Encode())
		data, err := c.get(ctx, endpoint)
		if err != nil {
			return nil, err
		}

		var pageResp DetectionsResponse
		if err := json.Unmarshal(data, &pageResp); err != nil {
			return nil, fmt.Errorf("failed to parse detections json: %w", err)
		}
		detections = pageResp.Data
	}

	filtered := make([]Detection, 0, limit)
	for i := range detections {
		d := detections[i]
		if d.Confidence < minConfidence {
			continue
		}
		if speciesCode != "" && !strings.EqualFold(d.SpeciesCode, speciesCode) {
			continue
		}
		d.ClipURL = ResolveClipURL(c.clipsBaseURL, d.ClipName, d.Date)
		filtered = append(filtered, d)
		if len(filtered) >= limit {
			break
		}
	}

	return filtered, nil
}

// SearchDetections queries past detections with filters
func (c *BirdNETClient) SearchDetections(ctx context.Context, date, species string, minConfidence float64, limit int) ([]Detection, error) {
	if limit <= 0 || limit > 50 {
		limit = 15
	}

	params := url.Values{}
	params.Set("limit", strconv.Itoa(limit*2))
	if date != "" {
		params.Set("date", date)
	}
	if species != "" {
		if len(species) <= 6 && !strings.Contains(species, " ") {
			params.Set("species_code", strings.ToLower(species))
		} else {
			params.Set("common_name", species)
		}
	}

	endpoint := fmt.Sprintf("/api/v2/detections?%s", params.Encode())
	data, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	var pageResp DetectionsResponse
	if err := json.Unmarshal(data, &pageResp); err != nil {
		return nil, fmt.Errorf("failed to parse detections search json: %w", err)
	}

	results := make([]Detection, 0, limit)
	for i := range pageResp.Data {
		d := pageResp.Data[i]
		if minConfidence > 0 && d.Confidence < minConfidence {
			continue
		}
		d.ClipURL = ResolveClipURL(c.clipsBaseURL, d.ClipName, d.Date)
		results = append(results, d)
		if len(results) >= limit {
			break
		}
	}

	return results, nil
}

// GetDetectionDetail retrieves full details for a single detection by ID
func (c *BirdNETClient) GetDetectionDetail(ctx context.Context, id int) (*Detection, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid detection id: %d", id)
	}

	endpoint := fmt.Sprintf("/api/v2/detections/%d", id)
	data, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	var d Detection
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("failed to parse detection detail json: %w", err)
	}

	d.ClipURL = ResolveClipURL(c.clipsBaseURL, d.ClipName, d.Date)
	return &d, nil
}

// GetSpeciesSummary fetches aggregated species counts and activity
func (c *BirdNETClient) GetSpeciesSummary(ctx context.Context) ([]SpeciesSummaryItem, error) {
	data, err := c.get(ctx, "/api/v2/analytics/species/summary")
	if err != nil {
		return nil, err
	}

	var items []SpeciesSummaryItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("failed to parse species summary json: %w", err)
	}

	return items, nil
}

// GetNewArrivals fetches species detected for the first time or in the current season
func (c *BirdNETClient) GetNewArrivals(ctx context.Context) ([]NewArrivalItem, error) {
	data, err := c.get(ctx, "/api/v2/analytics/species/detections/new")
	if err != nil {
		return nil, err
	}

	var items []NewArrivalItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("failed to parse new arrivals json: %w", err)
	}

	return items, nil
}

// GetStreamHealth returns RTSP input stream metrics and connection status
func (c *BirdNETClient) GetStreamHealth(ctx context.Context) ([]StreamHealthItem, error) {
	data, err := c.get(ctx, "/api/v2/streams/health")
	if err != nil {
		return nil, err
	}

	var items []StreamHealthItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("failed to parse stream health json: %w", err)
	}
	for i := range items {
		items[i].URL = sanitizeStreamURL(items[i].URL)
	}

	return items, nil
}

// GetSystemInfo returns host and runtime stats from CT 122
func (c *BirdNETClient) GetSystemInfo(ctx context.Context) (*SystemInfo, error) {
	data, err := c.get(ctx, "/api/v2/system/info")
	if err != nil {
		return nil, err
	}

	var info SystemInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("failed to parse system info json: %w", err)
	}

	return &info, nil
}

// GetDailySummary fetches per-species daily detection counts from /api/v2/analytics/species/daily.
// If date (YYYY-MM-DD) is provided it is passed as ?date=. On older BirdNET-Go instances that
// return HTTP 404 for this endpoint, it gracefully falls back to GetSpeciesSummary.
func (c *BirdNETClient) GetDailySummary(ctx context.Context, date string) ([]DailySpeciesItem, error) {
	endpoint := "/api/v2/analytics/species/daily"
	if date != "" {
		params := url.Values{}
		params.Set("date", date)
		endpoint = fmt.Sprintf("%s?%s", endpoint, params.Encode())
	}

	data, err := c.get(ctx, endpoint)
	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.statusCode == http.StatusNotFound {
			summary, fbErr := c.GetSpeciesSummary(ctx)
			if fbErr != nil {
				return nil, fbErr
			}
			items := make([]DailySpeciesItem, 0, len(summary))
			for _, s := range summary {
				items = append(items, DailySpeciesItem{
					Date:           date,
					ScientificName: s.ScientificName,
					CommonName:     s.CommonName,
					SpeciesCode:    s.SpeciesCode,
					Count:          s.Count,
					FirstHeard:     s.FirstHeard,
					LastHeard:      s.LastHeard,
					AvgConfidence:  s.AvgConfidence,
					MaxConfidence:  s.MaxConfidence,
					ThumbnailURL:   s.ThumbnailURL,
				})
			}
			return items, nil
		}
		return nil, err
	}

	return unmarshalSlice[DailySpeciesItem](data, "daily summary")
}

// GetSpeciesAccumulation fetches the biodiversity species accumulation curve
// from /api/v2/analytics/species/accumulation.
func (c *BirdNETClient) GetSpeciesAccumulation(ctx context.Context, days int) ([]AccumulationPoint, error) {
	endpoint := "/api/v2/analytics/species/accumulation"
	if days > 0 {
		params := url.Values{}
		params.Set("days", strconv.Itoa(days))
		endpoint = fmt.Sprintf("%s?%s", endpoint, params.Encode())
	}

	data, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	return unmarshalSlice[AccumulationPoint](data, "species accumulation")
}

// GetSpeciesPhenology fetches seasonal arrival/departure patterns
// from /api/v2/analytics/species/phenology.
func (c *BirdNETClient) GetSpeciesPhenology(ctx context.Context, species string) ([]PhenologyItem, error) {
	endpoint := "/api/v2/analytics/species/phenology"
	if species != "" {
		params := url.Values{}
		params.Set("species", species)
		endpoint = fmt.Sprintf("%s?%s", endpoint, params.Encode())
	}

	data, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	return unmarshalSlice[PhenologyItem](data, "species phenology")
}

// CheckHealth probes both the BirdNET-Go API and the audio clips file server,
// returning structured diagnostics including latency and actionable hints.
func (c *BirdNETClient) CheckHealth(ctx context.Context) *HealthDiagnostic {
	diag := &HealthDiagnostic{}

	start := time.Now()
	streams, streamErr := c.GetStreamHealth(ctx)
	diag.APILatencyMs = time.Since(start).Milliseconds()

	if streamErr != nil {
		diag.APIError = streamErr.Error()
	} else {
		diag.APIReachable = true
		diag.Streams = streams
	}

	if sysInfo, sysErr := c.GetSystemInfo(ctx); sysErr == nil {
		diag.APIReachable = true
		diag.System = sysInfo
	}

	c.probeClipsServer(ctx, diag)
	return diag
}

func (c *BirdNETClient) probeClipsServer(ctx context.Context, diag *HealthDiagnostic) {
	probe := func(method string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, c.clipsBaseURL+"/", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "birdnet-go-mcp/1.0")
		c.applyAuth(req)
		return c.httpClient.Do(req)
	}

	resp, err := probe(http.MethodHead)
	if err != nil {
		diag.ClipsReachable = false
		diag.ClipsError = fmt.Sprintf("failed to reach clips server at %s: %v", c.clipsBaseURL, err)
		return
	}
	if resp.StatusCode == http.StatusMethodNotAllowed {
		resp.Body.Close()
		resp, err = probe(http.MethodGet)
		if err != nil {
			diag.ClipsReachable = false
			diag.ClipsError = fmt.Sprintf("failed to reach clips server at %s: %v", c.clipsBaseURL, err)
			return
		}
	}
	defer resp.Body.Close()

	diag.ClipsHTTPStatus = resp.StatusCode
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		diag.ClipsReachable = true
	case resp.StatusCode == http.StatusForbidden:
		diag.ClipsReachable = false
		diag.ClipsError = fmt.Sprintf("clips server returned HTTP 403 Forbidden at %s", c.clipsBaseURL)
		diag.ClipsHint = "HTTP 403 on the clips server is commonly a Caddy file-server permission trap: add the Caddy/Nginx user to the clips group and grant group read/traverse permissions (chmod -R g+rX on the clips root and YYYY/MM subdirectories), then check file_server/browse directives."
	case resp.StatusCode == http.StatusUnauthorized:
		diag.ClipsReachable = false
		diag.ClipsError = fmt.Sprintf("clips server returned HTTP 401 Unauthorized at %s", c.clipsBaseURL)
		diag.ClipsHint = "Clips server requires authentication. Set BIRDNET_AUTH_TOKEN or BIRDNET_USERNAME/BIRDNET_PASSWORD."
	case resp.StatusCode == http.StatusNotFound:
		diag.ClipsReachable = true
		diag.ClipsHint = "Clips server responded with HTTP 404 on '/'; this is normal if Caddy directory browsing is disabled while direct /YYYY/MM/<clip>.wav requests still succeed."
	default:
		diag.ClipsReachable = false
		diag.ClipsError = fmt.Sprintf("clips server returned unexpected HTTP status %d at %s", resp.StatusCode, c.clipsBaseURL)
	}
}
