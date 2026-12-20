package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zax0rz/birdnet-go-mcp/internal/client"
	"github.com/zax0rz/birdnet-go-mcp/internal/config"
	"github.com/zax0rz/birdnet-go-mcp/internal/harness"
	"github.com/zax0rz/birdnet-go-mcp/internal/mockbirdnet"
	"github.com/zax0rz/birdnet-go-mcp/internal/server"
	"github.com/zax0rz/birdnet-go-mcp/internal/ui"
	"github.com/zax0rz/birdnet-go-mcp/internal/updater"
)

var (
	version = "1.1.3"
	commit  = "none"
	date    = "unknown"
	builtBy = "source"
)

func sanitizeTerminal(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inEscape := false
	for _, r := range s {
		if inEscape {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEscape = false
			}
			continue
		}
		if r == 0x1b {
			inEscape = true
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isTerminal(f *os.File) bool {
	stat, err := f.Stat()
	if err != nil {
		return false
	}
	return (stat.Mode() & os.ModeCharDevice) != 0
}

func printBanner() {
	fmt.Fprintf(os.Stderr, "🐦 birdnet-go-mcp v%s (MCP Server & CLI for BirdNET-Go)\n", version)
}

func printHelp() {
	printBanner()
	fmt.Fprintf(os.Stderr, `
USAGE:
  birdnet-mcp [command] [flags]

MCP SERVER COMMANDS:
  serve                 Run as an MCP server (auto-detected when stdin is piped)
    --stdio             Serve over stdio JSON-RPC 2.0 (default)
    --http              Serve over Streamable HTTP (/mcp) + legacy SSE (/sse)
    --sse               Alias for --http (serves both /mcp and /sse)
    --port <port>       Port for HTTP/SSE server (default: 8092)

SETUP, UI & MAINTENANCE:
  ui                    Launch the embedded local web UI for config & harness setup
    --host <host>       Listen host (default: 127.0.0.1)
    --port <port>       Listen port (default: 8093)
    --no-open           Do not automatically open the browser
  setup                 Generate or install MCP config for major AI harnesses
    --list              List supported harnesses and install status
    --harness <id>      Target harness (claude-desktop, claude-code, cursor, vscode, windsurf, antigravity, openclaw, http)
    --mode <mode>       Launch mode: npx (default) or binary
    --install           Write/merge configuration into the harness config file (creates .bak backup)
  update                Check for and install the latest release from GitHub
    --check             Check only without modifying the binary
  mock                  Run a local synthetic BirdNET-Go v2 mock server for offline dev/testing
    --port <port>       Mock server port (default: 8080)
    --fail <mode>       Simulate failure: none, offline, auth, clip403

CLI INSPECTION COMMANDS:
  status, health        Inspect outdoor station stream health, detector host & clips probe
  recent                Display recent detections in a terminal table
    --limit <n>         Number of detections to show (default: 10)
    --min-conf <val>    Minimum confidence threshold 0.0-1.0 (default: 0.70)
    --species <code>    Filter by 6-letter species code (e.g. 'easblu')
  summary               Display species activity leaderboard
  arrivals              Display newly detected species (migration arrivals)
  clip <clip_name>      Resolve and optionally download an audio recording
    --download          Save the WAV audio file to disk
    --out <path>        Output file path (default: current directory)
  version               Display version and build information

GLOBAL FLAGS (override env vars and saved config.json):
  --birdnet-url <url>   BirdNET-Go REST API URL (env: BIRDNET_BASE_URL, default: http://localhost:8080)
  --clips-url <url>     Audio clips server URL (env: CLIPS_BASE_URL, default: http://localhost:8091)
  --user <user>         HTTP Basic Auth username (env: BIRDNET_USERNAME)
  --pass <pass>         HTTP Basic Auth password (env: BIRDNET_PASSWORD)
  --token <token>       Bearer authorization token (env: BIRDNET_AUTH_TOKEN)

EXAMPLES:
  # Open the local field-report configuration & harness setup UI
  birdnet-mcp ui

  # Auto-configure Claude Desktop or Cursor
  birdnet-mcp setup --harness cursor --install

  # Run as MCP server in Claude Desktop / Cursor / Antigravity (stdio mode)
  birdnet-mcp serve --stdio

  # Start Streamable HTTP + SSE server for remote agents
  birdnet-mcp serve --http --port 8092

  # Check for and install updates
  birdnet-mcp update --check
`)
}

func main() {
	// If stdin is piped/redirected and no arguments were passed, automatically run MCP stdio server.
	if len(os.Args) == 1 && !isTerminal(os.Stdin) {
		runStdioServer(config.Resolve(config.Overrides{}))
		return
	}

	if len(os.Args) < 2 {
		printHelp()
		return
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "serve":
		handleServe(args)
	case "ui":
		handleUI(args)
	case "setup":
		handleSetup(args)
	case "update":
		handleUpdate(args)
	case "mock":
		handleMock(args)
	case "status", "health":
		maybeNotifyUpdate()
		handleStatus(args)
	case "recent":
		maybeNotifyUpdate()
		handleRecent(args)
	case "summary":
		maybeNotifyUpdate()
		handleSummary(args)
	case "arrivals":
		maybeNotifyUpdate()
		handleArrivals(args)
	case "clip":
		maybeNotifyUpdate()
		handleClip(args)
	case "version", "-v", "--version":
		fmt.Printf("birdnet-go-mcp %s (commit: %s, date: %s, builtBy: %s)\n", version, commit, date, builtBy)
	case "help", "-h", "--help":
		printHelp()
	default:
		if strings.HasPrefix(cmd, "-") {
			if !isTerminal(os.Stdin) {
				handleServe(os.Args[1:])
				return
			}
		}
		fmt.Fprintf(os.Stderr, "Unknown command: %s\nRun 'birdnet-mcp help' for usage.\n", cmd)
		os.Exit(1)
	}
}

// maybeNotifyUpdate checks cached release info for interactive CLI commands only.
// Never called during `serve` to keep MCP stdio 100% pure JSON-RPC.
func maybeNotifyUpdate() {
	cfg := config.Resolve(config.Overrides{})
	if !cfg.IsAutoUpdateCheckEnabled() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if notice := updater.MaybeCheckBackground(ctx, version); notice != "" {
		fmt.Fprintln(os.Stderr, notice)
	}
}

func buildClientFromConfig(cfg *config.Config) *client.BirdNETClient {
	c := client.NewClient(cfg.BirdNETURL, cfg.ClipsURL, cfg.RequestTimeout())
	if cfg.AuthToken != "" {
		c.SetToken(cfg.AuthToken)
	} else if cfg.Username != "" || cfg.Password != "" {
		c.SetAuth(cfg.Username, cfg.Password)
	}
	return c
}

func buildClientFromFlags(birdnetURL, clipsURL, user, pass, token *string) *client.BirdNETClient {
	cfg := config.Resolve(config.Overrides{
		BirdNETURL: *birdnetURL,
		ClipsURL:   *clipsURL,
		Username:   *user,
		Password:   *pass,
		AuthToken:  *token,
	})
	return buildClientFromConfig(cfg)
}

func handleServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	stdioMode := fs.Bool("stdio", true, "Run in stdio mode (JSON-RPC on stdin/stdout)")
	httpMode := fs.Bool("http", false, "Run in Streamable HTTP (/mcp) + SSE (/sse) server mode")
	sseMode := fs.Bool("sse", false, "Alias for --http (serves /mcp and /sse)")
	port := fs.Int("port", 8092, "Port for HTTP/SSE server")
	birdnetURL := fs.String("birdnet-url", "", "BirdNET-Go REST API URL")
	clipsURL := fs.String("clips-url", "", "Audio clips server URL")
	user := fs.String("user", "", "Basic Auth username")
	pass := fs.String("pass", "", "Basic Auth password")
	token := fs.String("token", "", "Bearer token")
	_ = fs.Parse(args)

	// Logging must strictly go to stderr.
	log.SetOutput(os.Stderr)
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)

	apiClient := buildClientFromFlags(birdnetURL, clipsURL, user, pass, token)
	mcpSrv := server.NewServer(apiClient, version)

	if *httpMode || *sseMode {
		addr := fmt.Sprintf("0.0.0.0:%d", *port)
		mux := http.NewServeMux()
		mux.Handle("/mcp", server.NewStreamableHTTPHandler(mcpSrv))
		mux.Handle("/sse", server.NewSSEHandler(mcpSrv))
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte("ok\n"))
			}
		})

		cop := http.NewCrossOriginProtection()
		httpSrv := &http.Server{
			Addr:              addr,
			Handler:           cop.Handler(mux),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}

		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(shutdownCtx)
		}()

		log.Printf("[birdnet-mcp] Starting MCP HTTP server v%s on %s", version, addr)
		log.Printf("[birdnet-mcp] Streamable HTTP endpoint: http://%s/mcp", addr)
		log.Printf("[birdnet-mcp] Legacy SSE endpoint:      http://%s/sse", addr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[birdnet-mcp] HTTP server failed: %v", err)
		}
		return
	}

	if *stdioMode {
		log.Printf("[birdnet-mcp] Initializing MCP server v%s (stdio, official go-sdk)", version)
		log.Printf("[birdnet-mcp] Target API: %s", apiClient.GetBaseURL())
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := mcpSrv.Run(ctx, &mcp.StdioTransport{}); err != nil {
			log.Fatalf("[birdnet-mcp] Server exited: %v", err)
		}
	}
}

func runStdioServer(cfg *config.Config) {
	log.SetOutput(os.Stderr)
	apiClient := buildClientFromConfig(cfg)
	mcpSrv := server.NewServer(apiClient, version)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := mcpSrv.Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Fatalf("[birdnet-mcp] Server exited: %v", err)
	}
}

func handleUI(args []string) {
	cfg := config.Resolve(config.Overrides{})
	fs := flag.NewFlagSet("ui", flag.ExitOnError)
	host := fs.String("host", "127.0.0.1", "Host address to bind")
	port := fs.Int("port", cfg.UIPort, "Port for the local config UI")
	noOpen := fs.Bool("no-open", false, "Do not automatically open the browser")
	_ = fs.Parse(args)

	addr := fmt.Sprintf("%s:%d", *host, *port)
	opts := []ui.Option{ui.WithAddr(addr)}
	if *host != "127.0.0.1" && *host != "localhost" && *host != "::1" {
		opts = append(opts, ui.WithAllowedHosts(addr, *host))
	}

	srv, err := ui.NewServer(newUIBackend(version), opts...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to initialize UI server: %v\n", err)
		os.Exit(1)
	}

	url := fmt.Sprintf("http://%s", addr)
	fmt.Fprintf(os.Stderr, "🐦 birdnet-go-mcp v%s UI listening at %s\n", version, url)
	fmt.Fprintf(os.Stderr, "Press Ctrl+C to stop.\n")

	if !*noOpen {
		go func() {
			time.Sleep(250 * time.Millisecond)
			openBrowser(url)
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.ListenAndServe(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "❌ UI server error: %v\n", err)
		os.Exit(1)
	}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func handleSetup(args []string) {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	list := fs.Bool("list", false, "List all supported harnesses")
	targetID := fs.String("harness", "", "Target harness ID (claude-desktop, claude-code, cursor, vscode, windsurf, antigravity, openclaw, http)")
	mode := fs.String("mode", harness.ModeNPX, "Execution mode: npx or binary")
	install := fs.Bool("install", false, "Write/merge into the target harness config file (creates .bak backup)")
	_ = fs.Parse(args)

	opts := harnessOptionsFromConfig(*mode)

	if *list || *targetID == "" {
		targets := harness.List(opts)
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tAUTO-INSTALL\tINSTALLED\tCONFIG PATH")
		for _, t := range targets {
			auto := "snippet"
			if t.SupportsAutoInstall {
				auto = "yes"
			}
			inst := "no"
			if t.Installed {
				inst = "yes"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, auto, inst, t.ConfigPath)
		}
		w.Flush()
		if *targetID == "" {
			fmt.Println("\nRun `birdnet-mcp setup --harness <id>` to print a config snippet, or add `--install` to apply it.")
		}
		return
	}

	target, ok := harness.Get(*targetID, opts)
	if !ok {
		fmt.Fprintf(os.Stderr, "❌ Unknown harness %q. Run `birdnet-mcp setup --list` to see supported harnesses.\n", *targetID)
		os.Exit(1)
	}

	if *install {
		res, err := harness.Install(*targetID, opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Install failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ Installed %q into %s\n", res.ServerName, res.ConfigPath)
		if res.BackupPath != "" {
			fmt.Printf("   Backup saved to %s\n", res.BackupPath)
		}
		return
	}

	fmt.Printf("# %s (%s)\n", target.Name, target.ConfigPath)
	if target.CLICommand != "" {
		fmt.Printf("\nCLI Command:\n  %s\n", target.CLICommand)
	}
	fmt.Printf("\nConfig Snippet:\n%s\n", target.Snippet)
}

func handleUpdate(args []string) {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	checkOnly := fs.Bool("check", false, "Check for updates without installing")
	_ = fs.Parse(args)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if *checkOnly {
		res, err := updater.Check(ctx, version)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Update check failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Current version: %s\n", sanitizeTerminal(res.CurrentVersion))
		fmt.Printf("Latest version:  %s\n", sanitizeTerminal(res.LatestVersion))
		fmt.Printf("Install method:  %s\n", sanitizeTerminal(string(res.InstallMethod)))
		if res.UpdateAvailable {
			if res.ReleaseURL != "" {
				fmt.Printf("Release URL:     %s\n", sanitizeTerminal(res.ReleaseURL))
			}
			if res.InstallMethod.IsManaged() {
				fmt.Printf("\nUpdate available! Run:\n  %s\n", res.UpgradeCommand)
			} else {
				fmt.Printf("\nUpdate available! Run `birdnet-mcp update` to install.\n")
			}
		} else {
			fmt.Println("✅ You are on the latest version.")
		}
		return
	}

	res, err := updater.Apply(ctx, version)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Update failed: %v\n", err)
		os.Exit(1)
	}
	if !res.Updated {
		fmt.Printf("✅ Already up to date (%s)\n", res.CurrentVersion)
		return
	}
	fmt.Printf("✅ Updated birdnet-mcp from %s to %s (%s)\n", res.CurrentVersion, res.UpdatedVersion, res.ExecPath)
}

func handleMock(args []string) {
	fs := flag.NewFlagSet("mock", flag.ExitOnError)
	port := fs.Int("port", 8080, "Port for mock BirdNET-Go v2 server")
	failMode := fs.String("fail", "", "Simulated failure mode: '', offline, auth, clip403")
	_ = fs.Parse(args)

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	handler := mockbirdnet.NewHandler(mockbirdnet.Options{FailMode: *failMode})
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Fprintf(os.Stderr, "🧪 Synthetic BirdNET-Go v2 mock server listening on http://%s\n", addr)
	fmt.Fprintf(os.Stderr, "   API base URL:   http://%s\n", addr)
	fmt.Fprintf(os.Stderr, "   Clips base URL: http://%s/clips\n", addr)
	if *failMode != "" {
		fmt.Fprintf(os.Stderr, "   Failure mode:   %s\n", *failMode)
	}
	fmt.Fprintf(os.Stderr, "Press Ctrl+C to stop.\n")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "❌ Mock server error: %v\n", err)
		os.Exit(1)
	}
}

func handleStatus(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	birdnetURL := fs.String("birdnet-url", "", "BirdNET-Go REST API URL")
	clipsURL := fs.String("clips-url", "", "Audio clips server URL")
	user := fs.String("user", "", "Basic Auth username")
	pass := fs.String("pass", "", "Basic Auth password")
	token := fs.String("token", "", "Bearer token")
	_ = fs.Parse(args)

	apiClient := buildClientFromFlags(birdnetURL, clipsURL, user, pass, token)
	ctx := context.Background()

	fmt.Printf("🔍 Connecting to BirdNET-Go at %s...\n\n", apiClient.GetBaseURL())

	diag := apiClient.CheckHealth(ctx)
	if !diag.APIReachable {
		fmt.Fprintf(os.Stderr, "❌ Failed to reach BirdNET-Go API: %s\n", diag.APIError)
		os.Exit(1)
	}

	fmt.Println("=== AUDIO STREAMS ===")
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NAME\tTYPE\tHEALTH\tSTATE\tTHROUGHPUT\tLAST RECEIVED")
	for _, s := range diag.Streams {
		healthStr := "🟢 HEALTHY"
		if !s.IsHealthy {
			healthStr = "🔴 UNHEALTHY"
		}
		thru := fmt.Sprintf("%.1f KB/s", s.BytesPerSecond/1024.0)
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			sanitizeTerminal(s.Name),
			sanitizeTerminal(s.Type),
			healthStr,
			sanitizeTerminal(s.ProcessState),
			thru,
			sanitizeTerminal(s.LastDataReceived),
		)
	}
	w.Flush()

	if diag.System != nil {
		fmt.Println("\n=== DETECTOR HOST ===")
		fmt.Printf("Host:         %s (%s, %s)\n", sanitizeTerminal(diag.System.Hostname), sanitizeTerminal(diag.System.OSDisplay), sanitizeTerminal(diag.System.Architecture))
		fmt.Printf("CPU:          %s (%d cores)\n", sanitizeTerminal(diag.System.CPUModel), diag.System.NumCPU)
		fmt.Printf("Uptime:       %s (Host) | %s (BirdNET-Go)\n", formatDuration(diag.System.UptimeSeconds), formatDuration(diag.System.AppUptimeSeconds))
		fmt.Printf("Kernel:       %s\n", sanitizeTerminal(diag.System.KernelVersion))
		fmt.Printf("Environment:  %s\n", sanitizeTerminal(diag.System.Environment))
	}

	fmt.Println("\n=== CLIPS SERVER ===")
	if diag.ClipsReachable {
		fmt.Printf("Status:       🟢 Reachable (HTTP %d, %s)\n", diag.ClipsHTTPStatus, apiClient.GetClipsBaseURL())
	} else {
		fmt.Printf("Status:       ⚠️ Unreachable / Blocked (HTTP %d, %s)\n", diag.ClipsHTTPStatus, apiClient.GetClipsBaseURL())
		if diag.ClipsHint != "" {
			fmt.Printf("Hint:         %s\n", diag.ClipsHint)
		}
	}
}

func handleRecent(args []string) {
	fs := flag.NewFlagSet("recent", flag.ExitOnError)
	limit := fs.Int("limit", 10, "Max detections to display")
	minConf := fs.Float64("min-conf", 0.70, "Minimum confidence (0.0 - 1.0)")
	species := fs.String("species", "", "Filter by species code")
	birdnetURL := fs.String("birdnet-url", "", "BirdNET-Go REST API URL")
	clipsURL := fs.String("clips-url", "", "Audio clips server URL")
	user := fs.String("user", "", "Basic Auth username")
	pass := fs.String("pass", "", "Basic Auth password")
	token := fs.String("token", "", "Bearer token")
	_ = fs.Parse(args)

	apiClient := buildClientFromFlags(birdnetURL, clipsURL, user, pass, token)
	ctx := context.Background()

	detections, err := apiClient.GetRecentDetections(ctx, *limit, *minConf, *species)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to query recent detections: %v\n", err)
		os.Exit(1)
	}

	if len(detections) == 0 {
		fmt.Println("No recent detections matched criteria.")
		return
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "ID\tTIME\tSPECIES\tCOMMON NAME\tCONF\tNEW?\tCLIP URL")
	for _, d := range detections {
		newFlag := "-"
		if d.IsNewSpecies {
			newFlag = "★ NEW"
		} else if d.IsNewThisSeason {
			newFlag = "SEASON"
		}
		confStr := fmt.Sprintf("%.0f%%", d.Confidence*100)
		fmt.Fprintf(w, "#%d\t%s %s\t%s\t%s\t%s\t%s\t%s\n",
			d.ID,
			sanitizeTerminal(d.Date),
			sanitizeTerminal(d.Time),
			sanitizeTerminal(d.SpeciesCode),
			sanitizeTerminal(d.CommonName),
			confStr,
			newFlag,
			sanitizeTerminal(d.ClipURL),
		)
	}
	w.Flush()
}

func handleSummary(args []string) {
	fs := flag.NewFlagSet("summary", flag.ExitOnError)
	birdnetURL := fs.String("birdnet-url", "", "BirdNET-Go REST API URL")
	clipsURL := fs.String("clips-url", "", "Audio clips server URL")
	user := fs.String("user", "", "Basic Auth username")
	pass := fs.String("pass", "", "Basic Auth password")
	token := fs.String("token", "", "Bearer token")
	_ = fs.Parse(args)

	apiClient := buildClientFromFlags(birdnetURL, clipsURL, user, pass, token)
	ctx := context.Background()

	summary, err := apiClient.GetSpeciesSummary(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to query summary: %v\n", err)
		os.Exit(1)
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "RANK\tCOMMON NAME\tSCIENTIFIC NAME\tCOUNT\tAVG CONF\tMAX CONF\tLAST HEARD")
	for i, s := range summary {
		fmt.Fprintf(w, "#%d\t%s\t%s\t%d\t%.0f%%\t%.0f%%\t%s\n",
			i+1,
			sanitizeTerminal(s.CommonName),
			sanitizeTerminal(s.ScientificName),
			s.Count,
			s.AvgConfidence*100,
			s.MaxConfidence*100,
			sanitizeTerminal(s.LastHeard),
		)
	}
	w.Flush()
}

func handleArrivals(args []string) {
	fs := flag.NewFlagSet("arrivals", flag.ExitOnError)
	birdnetURL := fs.String("birdnet-url", "", "BirdNET-Go REST API URL")
	clipsURL := fs.String("clips-url", "", "Audio clips server URL")
	user := fs.String("user", "", "Basic Auth username")
	pass := fs.String("pass", "", "Basic Auth password")
	token := fs.String("token", "", "Bearer token")
	_ = fs.Parse(args)

	apiClient := buildClientFromFlags(birdnetURL, clipsURL, user, pass, token)
	ctx := context.Background()

	arrivals, err := apiClient.GetNewArrivals(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to query new arrivals: %v\n", err)
		os.Exit(1)
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "SPECIES\tSCIENTIFIC NAME\tFIRST RECORDED")
	for _, a := range arrivals {
		fmt.Fprintf(w, "%s\t%s\t%s\n",
			sanitizeTerminal(a.CommonName),
			sanitizeTerminal(a.ScientificName),
			sanitizeTerminal(a.FirstHeardDate),
		)
	}
	w.Flush()
}

func handleClip(args []string) {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "Usage: birdnet-mcp clip <clip_name> [--download] [--out <file>]\n")
		os.Exit(1)
	}

	clipName := args[0]
	fs := flag.NewFlagSet("clip", flag.ExitOnError)
	download := fs.Bool("download", false, "Download the audio recording to disk")
	outPath := fs.String("out", "", "Output filename")
	clipsURL := fs.String("clips-url", "", "Audio clips server URL")
	user := fs.String("user", "", "Basic Auth username")
	pass := fs.String("pass", "", "Basic Auth password")
	token := fs.String("token", "", "Bearer token")
	_ = fs.Parse(args[1:])

	empty := ""
	apiClient := buildClientFromFlags(&empty, clipsURL, user, pass, token)
	resolvedURL := client.ResolveClipURL(apiClient.GetClipsBaseURL(), clipName, "")

	fmt.Printf("Clip Name: %s\n", clipName)
	fmt.Printf("LAN URL:   %s\n", resolvedURL)

	if *download {
		targetFile := strings.TrimSpace(*outPath)
		if targetFile == "" {
			clean := strings.TrimSpace(filepath.Base(clipName))
			if clean == "" || clean == "." || clean == ".." || strings.Contains(clean, "..") || strings.ContainsAny(clean, `/\`) {
				fmt.Fprintf(os.Stderr, "❌ Invalid clip filename: %s\n", sanitizeTerminal(clipName))
				os.Exit(1)
			}
			targetFile = clean
		}
		if info, err := os.Lstat(targetFile); err == nil && info.Mode()&os.ModeSymlink != 0 {
			fmt.Fprintf(os.Stderr, "❌ Refusing to write to symlink: %s\n", sanitizeTerminal(targetFile))
			os.Exit(1)
		}
		fmt.Printf("Downloading to %s...\n", sanitizeTerminal(targetFile))
		data, err := apiClient.DownloadClip(context.Background(), clipName, "", 10*1024*1024)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Download failed: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(targetFile, data, 0644); err != nil {
			fmt.Fprintf(os.Stderr, "❌ Saving file failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ Saved %d bytes to %s\n", len(data), sanitizeTerminal(targetFile))
	}
}

func formatDuration(seconds int64) string {
	d := time.Duration(seconds) * time.Second
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	return fmt.Sprintf("%dh %dm", hours, mins)
}
