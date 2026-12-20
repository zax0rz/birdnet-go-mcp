// Package mockbirdnet provides an offline mock BirdNET-Go v2 HTTP server with
// synthetic test fixtures for unit tests, integration checks, and local demos.
// All fixture records returned by this package are synthetic test data.
package mockbirdnet

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zax0rz/birdnet-go-mcp/internal/client"
)

// FailMode values accepted by Options.FailMode.
const (
	FailModeNone    = ""
	FailModeOffline = "offline"
	FailModeAuth    = "auth"
	FailModeClip403 = "clip403"
)

// Options configures a mock BirdNET-Go v2 server instance.
type Options struct {
	// Addr is the TCP listen address (defaults to "127.0.0.1:0").
	Addr string
	// FailMode simulates failure conditions:
	//   ""        - normal synthetic responses
	//   "offline" - HTTP 503 on all endpoints
	//   "auth"    - HTTP 401 on all endpoints
	//   "clip403" - HTTP 403 on /clips/... endpoints
	FailMode string
}

// DailySpeciesItem represents a synthetic daily count entry from
// GET /api/v2/analytics/species/daily.
type DailySpeciesItem struct {
	Date           string `json:"date"`
	SpeciesCode    string `json:"species_code"`
	CommonName     string `json:"common_name"`
	ScientificName string `json:"scientific_name"`
	Count          int    `json:"count"`
}

// AccumulationPoint represents a synthetic species accumulation point from
// GET /api/v2/analytics/species/accumulation.
type AccumulationPoint struct {
	Date            string `json:"date"`
	TotalSpecies    int    `json:"total_species"`
	NewSpecies      int    `json:"new_species"`
	TotalDetections int    `json:"total_detections"`
}

// PhenologyItem represents a synthetic seasonal phenology record from
// GET /api/v2/analytics/species/phenology.
type PhenologyItem struct {
	SpeciesCode     string `json:"species_code"`
	CommonName      string `json:"common_name"`
	ScientificName  string `json:"scientific_name"`
	FirstSeenDate   string `json:"first_seen_date"`
	LastSeenDate    string `json:"last_seen_date"`
	FirstSeenDOY    int    `json:"first_seen_doy"`
	LastSeenDOY     int    `json:"last_seen_doy"`
	PeakDOY         int    `json:"peak_doy"`
	TotalDetections int    `json:"total_detections"`
}

// Server wraps a running net/http server exposing synthetic BirdNET-Go v2 routes.
type Server struct {
	URL      string
	handler  http.Handler
	listener net.Listener
	httpSrv  *http.Server
	wg       sync.WaitGroup
	once     sync.Once
}

// New starts an offline mock BirdNET-Go v2 server on opts.Addr (default "127.0.0.1:0").
// It panics if the TCP listener cannot be opened, matching net/http/httptest.NewServer.
func New(opts Options) *Server {
	addr := opts.Addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		panic(fmt.Sprintf("mockbirdnet: failed to listen on %s: %v", addr, err))
	}

	h := NewHandler(opts)
	httpSrv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
	}

	s := &Server{
		URL:      "http://" + ln.Addr().String(),
		handler:  h,
		listener: ln,
		httpSrv:  httpSrv,
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_ = httpSrv.Serve(ln)
	}()

	return s
}

// NewHandler returns the HTTP handler for the mock BirdNET-Go v2 API without
// opening a TCP listener. Useful for unit tests or custom servers.
func NewHandler(opts Options) http.Handler {
	fixtures := buildFixtures()
	wavData := buildMinimalWAV(16000, 1600) // 100 ms, 16-bit mono PCM @ 16 kHz

	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v2/detections/recent", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.detections)
	})

	mux.HandleFunc("GET /api/v2/detections", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		dateFilter := strings.TrimSpace(q.Get("date"))
		codeFilter := strings.TrimSpace(q.Get("species_code"))
		nameFilter := strings.ToLower(strings.TrimSpace(q.Get("common_name")))

		limit := parsePositiveInt(q.Get("limit"), 20)
		if limit > 100 {
			limit = 100
		}
		offset := parseNonNegativeInt(q.Get("offset"), 0)

		filtered := make([]client.Detection, 0, len(fixtures.detections))
		for _, d := range fixtures.detections {
			if dateFilter != "" && d.Date != dateFilter {
				continue
			}
			if codeFilter != "" && !strings.EqualFold(d.SpeciesCode, codeFilter) {
				continue
			}
			if nameFilter != "" && !strings.Contains(strings.ToLower(d.CommonName), nameFilter) {
				continue
			}
			filtered = append(filtered, d)
		}

		total := len(filtered)
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}

		totalPages := 0
		if total > 0 {
			totalPages = (total + limit - 1) / limit
		}
		currentPage := 1
		if limit > 0 {
			currentPage = (offset / limit) + 1
		}

		resp := client.DetectionsResponse{
			Data:        filtered[offset:end],
			Total:       total,
			Limit:       limit,
			Offset:      offset,
			CurrentPage: currentPage,
			TotalPages:  totalPages,
		}
		writeJSON(w, http.StatusOK, resp)
	})

	mux.HandleFunc("GET /api/v2/detections/{id}", func(w http.ResponseWriter, r *http.Request) {
		idStr := r.PathValue("id")
		id, err := strconv.Atoi(idStr)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "invalid detection id (synthetic mock)",
			})
			return
		}
		for _, d := range fixtures.detections {
			if d.ID == id {
				writeJSON(w, http.StatusOK, d)
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "synthetic detection not found",
		})
	})

	mux.HandleFunc("GET /api/v2/analytics/species/summary", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.summary)
	})

	mux.HandleFunc("GET /api/v2/analytics/species/daily", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.daily)
	})

	mux.HandleFunc("GET /api/v2/analytics/species/detections/new", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.newArrivals)
	})

	mux.HandleFunc("GET /api/v2/analytics/species/accumulation", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.accumulation)
	})

	mux.HandleFunc("GET /api/v2/analytics/species/phenology", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.phenology)
	})

	mux.HandleFunc("GET /api/v2/streams/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.streams)
	})

	mux.HandleFunc("GET /api/v2/system/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fixtures.sysInfo)
	})

	mux.HandleFunc("GET /clips/{year}/{month}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if opts.FailMode == FailModeClip403 {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "clip access forbidden (synthetic fail mode: clip403)",
			})
			return
		}

		year := r.PathValue("year")
		month := r.PathValue("month")
		name := r.PathValue("name")
		if len(year) != 4 || !isDigits(year) || len(month) != 2 || !isDigits(month) ||
			name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "invalid clip path (synthetic mock)",
			})
			return
		}

		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Synthetic-Fixture", "true")
		w.Header().Set("Content-Length", strconv.Itoa(len(wavData)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(wavData)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Synthetic-Fixture", "true")

		switch opts.FailMode {
		case FailModeOffline:
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "mock birdnet-go service unavailable (synthetic fail mode: offline)",
			})
			return
		case FailModeAuth:
			w.Header().Set("WWW-Authenticate", `Bearer realm="birdnet-go-mock"`)
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "authentication required (synthetic fail mode: auth)",
			})
			return
		}

		mux.ServeHTTP(w, r)
	})
}

// Handler returns the underlying http.Handler.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ClipsURL returns the base URL for the synthetic clips endpoint (URL + "/clips").
func (s *Server) ClipsURL() string {
	return s.URL + "/clips"
}

// Addr returns the bound listener address string (host:port).
func (s *Server) Addr() string {
	return s.listener.Addr().String()
}

// Close shuts down the mock server and waits for its serving goroutine to exit.
func (s *Server) Close() error {
	var err error
	s.once.Do(func() {
		err = s.httpSrv.Close()
		s.wg.Wait()
	})
	return err
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func parsePositiveInt(raw string, def int) int {
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return def
	}
	return v
}

func parseNonNegativeInt(raw string, def int) int {
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return def
	}
	return v
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// buildMinimalWAV generates a valid 16-bit signed little-endian mono PCM RIFF/WAVE clip.
func buildMinimalWAV(sampleRate uint32, numSamples int) []byte {
	const (
		numChannels   uint16 = 1
		bitsPerSample uint16 = 16
	)
	blockAlign := numChannels * (bitsPerSample / 8)
	byteRate := sampleRate * uint32(blockAlign)
	dataSize := uint32(numSamples) * uint32(blockAlign)
	riffSize := uint32(36) + dataSize

	buf := make([]byte, 44+int(dataSize))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], riffSize)
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1) // AudioFormat = 1 (PCM)
	binary.LittleEndian.PutUint16(buf[22:24], numChannels)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	binary.LittleEndian.PutUint16(buf[32:34], blockAlign)
	binary.LittleEndian.PutUint16(buf[34:36], bitsPerSample)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], dataSize)

	// Fill with a quiet synthetic sine chirp (1200 Hz -> 2000 Hz) so players see valid audio.
	for i := 0; i < numSamples; i++ {
		t := float64(i) / float64(sampleRate)
		freq := 1200.0 + 800.0*(float64(i)/float64(numSamples))
		sample := int16(math.Sin(2.0*math.Pi*freq*t) * 6000.0)
		binary.LittleEndian.PutUint16(buf[44+i*2:44+i*2+2], uint16(sample))
	}
	return buf
}

type fixtureSet struct {
	detections   []client.Detection
	summary      []client.SpeciesSummaryItem
	daily        []DailySpeciesItem
	newArrivals  []client.NewArrivalItem
	accumulation []AccumulationPoint
	phenology    []PhenologyItem
	streams      []client.StreamHealthItem
	sysInfo      client.SystemInfo
}

func buildFixtures() fixtureSet {
	src := client.SourceInfo{
		ID:          "synthetic-mic-01",
		Type:        "rtsp",
		DisplayName: "Synthetic Test Station (Mock Data)",
	}

	detections := []client.Detection{
		{
			ID:                 101,
			Date:               "2026-04-12",
			Time:               "06:42:15",
			Timestamp:          "2026-04-12T06:42:15Z",
			Source:             src,
			BeginTime:          "06:42:12",
			EndTime:            "06:42:15",
			SpeciesCode:        "easblu",
			ScientificName:     "Sialia sialis",
			CommonName:         "Eastern Bluebird",
			Confidence:         0.94,
			ClipName:           "eastern_bluebird_94p_20260412T064215Z.wav",
			ModelType:          "BirdNET-Synthetic-v2.4",
			Verified:           "unverified",
			Locked:             false,
			TimeOfDay:          "dawn",
			IsNewSpecies:       false,
			DaysSinceFirstSeen: 41,
			IsNewThisYear:      false,
			IsNewThisSeason:    false,
			DaysThisYear:       22,
			DaysThisSeason:     14,
			CurrentSeason:      "spring",
			Weather: &client.DetectionWeather{
				WeatherMain:      "Clear",
				Description:      "synthetic clear dawn",
				Temperature:      11.4,
				WindSpeed:        2.1,
				Humidity:         68,
				Units:            "metric",
				MoonPhaseName:    "Waning Crescent",
				MoonIllumination: 0.19,
			},
		},
		{
			ID:                 102,
			Date:               "2026-04-12",
			Time:               "07:05:33",
			Timestamp:          "2026-04-12T07:05:33Z",
			Source:             src,
			BeginTime:          "07:05:30",
			EndTime:            "07:05:33",
			SpeciesCode:        "norcar",
			ScientificName:     "Cardinalis cardinalis",
			CommonName:         "Northern Cardinal",
			Confidence:         0.89,
			ClipName:           "northern_cardinal_89p_20260412T070533Z.wav",
			ModelType:          "BirdNET-Synthetic-v2.4",
			Verified:           "confirmed",
			Locked:             false,
			TimeOfDay:          "morning",
			IsNewSpecies:       false,
			DaysSinceFirstSeen: 102,
			IsNewThisYear:      false,
			IsNewThisSeason:    false,
			DaysThisYear:       78,
			DaysThisSeason:     30,
			CurrentSeason:      "spring",
		},
		{
			ID:                 103,
			Date:               "2026-04-11",
			Time:               "08:19:04",
			Timestamp:          "2026-04-11T08:19:04Z",
			Source:             src,
			BeginTime:          "08:19:01",
			EndTime:            "08:19:04",
			SpeciesCode:        "indbun",
			ScientificName:     "Passerina cyanea",
			CommonName:         "Indigo Bunting",
			Confidence:         0.91,
			ClipName:           "indigo_bunting_91p_20260411T081904Z.wav",
			ModelType:          "BirdNET-Synthetic-v2.4",
			Verified:           "unverified",
			Locked:             false,
			TimeOfDay:          "morning",
			IsNewSpecies:       true,
			DaysSinceFirstSeen: 0,
			IsNewThisYear:      true,
			IsNewThisSeason:    true,
			DaysThisYear:       1,
			DaysThisSeason:     1,
			CurrentSeason:      "spring",
		},
		{
			ID:                 104,
			Date:               "2026-04-11",
			Time:               "18:47:20",
			Timestamp:          "2026-04-11T18:47:20Z",
			Source:             src,
			BeginTime:          "18:47:17",
			EndTime:            "18:47:20",
			SpeciesCode:        "amegfi",
			ScientificName:     "Spinus tristis",
			CommonName:         "American Goldfinch",
			Confidence:         0.76,
			ClipName:           "american_goldfinch_76p_20260411T184720Z.wav",
			ModelType:          "BirdNET-Synthetic-v2.4",
			Verified:           "unverified",
			Locked:             false,
			TimeOfDay:          "evening",
			IsNewSpecies:       false,
			DaysSinceFirstSeen: 55,
			IsNewThisYear:      false,
			IsNewThisSeason:    false,
			DaysThisYear:       19,
			DaysThisSeason:     9,
			CurrentSeason:      "spring",
		},
		{
			ID:                 105,
			Date:               "2026-04-10",
			Time:               "22:11:08",
			Timestamp:          "2026-04-10T22:11:08Z",
			Source:             src,
			BeginTime:          "22:11:05",
			EndTime:            "22:11:08",
			SpeciesCode:        "brdowl",
			ScientificName:     "Strix varia",
			CommonName:         "Barred Owl",
			Confidence:         0.96,
			ClipName:           "barred_owl_96p_20260410T221108Z.wav",
			ModelType:          "BirdNET-Synthetic-v2.4",
			Verified:           "confirmed",
			Locked:             true,
			TimeOfDay:          "night",
			IsNewSpecies:       false,
			DaysSinceFirstSeen: 18,
			IsNewThisYear:      false,
			IsNewThisSeason:    true,
			DaysThisYear:       6,
			DaysThisSeason:     4,
			CurrentSeason:      "spring",
		},
	}

	summary := []client.SpeciesSummaryItem{
		{
			SpeciesCode:    "norcar",
			CommonName:     "Northern Cardinal",
			ScientificName: "Cardinalis cardinalis",
			Count:          142,
			FirstHeard:     "2026-01-01",
			LastHeard:      "2026-04-12",
			AvgConfidence:  0.88,
			MaxConfidence:  0.97,
		},
		{
			SpeciesCode:    "easblu",
			CommonName:     "Eastern Bluebird",
			ScientificName: "Sialia sialis",
			Count:          58,
			FirstHeard:     "2026-03-02",
			LastHeard:      "2026-04-12",
			AvgConfidence:  0.91,
			MaxConfidence:  0.98,
		},
		{
			SpeciesCode:    "amegfi",
			CommonName:     "American Goldfinch",
			ScientificName: "Spinus tristis",
			Count:          31,
			FirstHeard:     "2026-02-15",
			LastHeard:      "2026-04-11",
			AvgConfidence:  0.79,
			MaxConfidence:  0.92,
		},
		{
			SpeciesCode:    "brdowl",
			CommonName:     "Barred Owl",
			ScientificName: "Strix varia",
			Count:          12,
			FirstHeard:     "2026-03-23",
			LastHeard:      "2026-04-10",
			AvgConfidence:  0.94,
			MaxConfidence:  0.99,
		},
		{
			SpeciesCode:    "indbun",
			CommonName:     "Indigo Bunting",
			ScientificName: "Passerina cyanea",
			Count:          1,
			FirstHeard:     "2026-04-11",
			LastHeard:      "2026-04-11",
			AvgConfidence:  0.91,
			MaxConfidence:  0.91,
		},
	}

	daily := []DailySpeciesItem{
		{Date: "2026-04-10", SpeciesCode: "brdowl", CommonName: "Barred Owl", ScientificName: "Strix varia", Count: 2},
		{Date: "2026-04-10", SpeciesCode: "norcar", CommonName: "Northern Cardinal", ScientificName: "Cardinalis cardinalis", Count: 8},
		{Date: "2026-04-11", SpeciesCode: "amegfi", CommonName: "American Goldfinch", ScientificName: "Spinus tristis", Count: 5},
		{Date: "2026-04-11", SpeciesCode: "indbun", CommonName: "Indigo Bunting", ScientificName: "Passerina cyanea", Count: 1},
		{Date: "2026-04-12", SpeciesCode: "easblu", CommonName: "Eastern Bluebird", ScientificName: "Sialia sialis", Count: 7},
		{Date: "2026-04-12", SpeciesCode: "norcar", CommonName: "Northern Cardinal", ScientificName: "Cardinalis cardinalis", Count: 11},
	}

	newArrivals := []client.NewArrivalItem{
		{
			ScientificName: "Passerina cyanea",
			CommonName:     "Indigo Bunting",
			FirstHeardDate: "2026-04-11",
			CountInPeriod:  1,
		},
		{
			ScientificName: "Strix varia",
			CommonName:     "Barred Owl",
			FirstHeardDate: "2026-03-23",
			CountInPeriod:  12,
		},
	}

	accumulation := []AccumulationPoint{
		{Date: "2026-04-09", TotalSpecies: 3, NewSpecies: 0, TotalDetections: 210},
		{Date: "2026-04-10", TotalSpecies: 4, NewSpecies: 1, TotalDetections: 220},
		{Date: "2026-04-11", TotalSpecies: 5, NewSpecies: 1, TotalDetections: 236},
		{Date: "2026-04-12", TotalSpecies: 5, NewSpecies: 0, TotalDetections: 254},
	}

	phenology := []PhenologyItem{
		{
			SpeciesCode:     "norcar",
			CommonName:      "Northern Cardinal",
			ScientificName:  "Cardinalis cardinalis",
			FirstSeenDate:   "2026-01-01",
			LastSeenDate:    "2026-04-12",
			FirstSeenDOY:    1,
			LastSeenDOY:     102,
			PeakDOY:         92,
			TotalDetections: 142,
		},
		{
			SpeciesCode:     "easblu",
			CommonName:      "Eastern Bluebird",
			ScientificName:  "Sialia sialis",
			FirstSeenDate:   "2026-03-02",
			LastSeenDate:    "2026-04-12",
			FirstSeenDOY:    61,
			LastSeenDOY:     102,
			PeakDOY:         96,
			TotalDetections: 58,
		},
		{
			SpeciesCode:     "indbun",
			CommonName:      "Indigo Bunting",
			ScientificName:  "Passerina cyanea",
			FirstSeenDate:   "2026-04-11",
			LastSeenDate:    "2026-04-11",
			FirstSeenDOY:    101,
			LastSeenDOY:     101,
			PeakDOY:         101,
			TotalDetections: 1,
		},
	}

	streams := []client.StreamHealthItem{
		{
			Name:                 "synthetic-mic-01",
			Type:                 "rtsp",
			URL:                  "rtsp://192.0.2.10:8554/synthetic",
			IsHealthy:            true,
			ProcessState:         "running",
			LastDataReceived:     "2026-04-12T07:05:34Z",
			TimeSinceDataSeconds: 0.4,
			RestartCount:         0,
			TotalBytesReceived:   142857600,
			BytesPerSecond:       32768.0,
			IsReceivingData:      true,
		},
	}

	sysInfo := client.SystemInfo{
		Hostname:         "mock-birdnet-synthetic",
		PlatformVersion:  "synthetic-fixture-1.0",
		KernelVersion:    "6.8.0-mock",
		UptimeSeconds:    86400,
		BootTime:         "2026-04-11T07:00:00Z",
		AppStartTime:     "2026-04-11T07:00:10Z",
		AppUptimeSeconds: 86390,
		NumCPU:           4,
		TimeZone:         "UTC",
		OSDisplay:        "Synthetic Mock OS",
		Architecture:     "amd64",
		CPUModel:         "Virtual Test CPU (Synthetic Fixture)",
		Environment:      "synthetic-mock",
	}

	return fixtureSet{
		detections:   detections,
		summary:      summary,
		daily:        daily,
		newArrivals:  newArrivals,
		accumulation: accumulation,
		phenology:    phenology,
		streams:      streams,
		sysInfo:      sysInfo,
	}
}
