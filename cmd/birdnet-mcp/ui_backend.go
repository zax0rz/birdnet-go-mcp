package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/zax0rz/birdnet-go-mcp/internal/client"
	"github.com/zax0rz/birdnet-go-mcp/internal/config"
	"github.com/zax0rz/birdnet-go-mcp/internal/harness"
	"github.com/zax0rz/birdnet-go-mcp/internal/ui"
	"github.com/zax0rz/birdnet-go-mcp/internal/updater"
)

type cliUIBackend struct {
	version string
}

func newUIBackend(ver string) *cliUIBackend {
	return &cliUIBackend{version: ver}
}

func configToUI(cfg *config.Config) ui.Config {
	path, _ := config.DefaultPath()
	authMode := "none"
	if cfg.AuthToken != "" {
		authMode = "bearer"
	} else if cfg.Username != "" || cfg.Password != "" {
		authMode = "basic"
	}
	return ui.Config{
		BirdNETURL:      cfg.BirdNETURL,
		ClipsURL:        cfg.ClipsURL,
		AuthMode:        authMode,
		Username:        cfg.Username,
		HasPassword:     cfg.Password != "",
		HasToken:        cfg.AuthToken != "",
		TimeoutSeconds:  cfg.RequestTimeoutSeconds,
		AutoUpdateCheck: cfg.IsAutoUpdateCheckEnabled(),
		ConfigPath:      path,
	}
}

func (b *cliUIBackend) GetConfig(_ context.Context) (ui.Config, error) {
	cfg := config.Resolve(config.Overrides{})
	return configToUI(cfg), nil
}

func sameURLOrigin(a, b string) bool {
	ua, err1 := url.Parse(strings.TrimSpace(a))
	ub, err2 := url.Parse(strings.TrimSpace(b))
	if err1 != nil || err2 != nil || ua.Scheme == "" || ub.Scheme == "" {
		return false
	}
	portOf := func(u *url.URL) string {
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
	return strings.EqualFold(ua.Scheme, ub.Scheme) &&
		strings.EqualFold(ua.Hostname(), ub.Hostname()) &&
		portOf(ua) == portOf(ub)
}

func (b *cliUIBackend) SaveConfig(_ context.Context, in ui.Config) (ui.Config, error) {
	existing, err := config.Load()
	if err != nil {
		existing = config.Default()
	}

	next := &config.Config{
		BirdNETURL:            strings.TrimSpace(in.BirdNETURL),
		ClipsURL:              strings.TrimSpace(in.ClipsURL),
		RequestTimeoutSeconds: in.TimeoutSeconds,
		AutoUpdateCheck:       config.BoolPtr(in.AutoUpdateCheck),
		UIPort:                existing.UIPort,
	}

	canReuseSecrets := sameURLOrigin(next.BirdNETURL, existing.BirdNETURL)

	switch in.AuthMode {
	case "basic":
		next.Username = strings.TrimSpace(in.Username)
		if in.ClearPassword {
			next.Password = ""
		} else if in.Password != "" {
			next.Password = in.Password
		} else if canReuseSecrets {
			next.Password = existing.Password
		}
		next.AuthToken = ""
	case "bearer":
		next.Username = ""
		next.Password = ""
		if in.ClearToken {
			next.AuthToken = ""
		} else if in.Token != "" {
			next.AuthToken = in.Token
		} else if canReuseSecrets {
			next.AuthToken = existing.AuthToken
		}
	default:
		next.Username = ""
		next.Password = ""
		next.AuthToken = ""
	}

	if err := config.Save(next); err != nil {
		return ui.Config{}, err
	}
	return configToUI(next), nil
}

func buildClientFromUIConfig(in ui.Config, existing *config.Config) *client.BirdNETClient {
	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	c := client.NewClient(in.BirdNETURL, in.ClipsURL, timeout)
	canReuseSecrets := existing != nil && sameURLOrigin(in.BirdNETURL, existing.BirdNETURL)
	switch in.AuthMode {
	case "basic":
		pass := in.Password
		if pass == "" && !in.ClearPassword && canReuseSecrets {
			pass = existing.Password
		}
		c.SetAuth(in.Username, pass)
		c.SetToken("")
	case "bearer":
		tok := in.Token
		if tok == "" && !in.ClearToken && canReuseSecrets {
			tok = existing.AuthToken
		}
		c.SetAuth("", "")
		c.SetToken(tok)
	default:
		c.SetAuth("", "")
		c.SetToken("")
	}
	return c
}

func mapStreams(in []client.StreamHealthItem) []ui.StreamStatus {
	out := make([]ui.StreamStatus, 0, len(in))
	for _, s := range in {
		out = append(out, ui.StreamStatus{
			Name:                 s.Name,
			Type:                 s.Type,
			IsHealthy:            s.IsHealthy,
			ProcessState:         s.ProcessState,
			BytesPerSecond:       s.BytesPerSecond,
			LastDataReceived:     s.LastDataReceived,
			TimeSinceDataSeconds: s.TimeSinceDataSeconds,
			IsReceivingData:      s.IsReceivingData,
			RestartCount:         s.RestartCount,
		})
	}
	return out
}

func (b *cliUIBackend) TestConnection(ctx context.Context, in ui.Config) (ui.ConnectionDiagnostic, error) {
	existing, _ := config.Load()
	api := buildClientFromUIConfig(in, existing)
	diag := api.CheckHealth(ctx)

	res := ui.ConnectionDiagnostic{
		Reachable:  diag.APIReachable,
		LatencyMs:  diag.APILatencyMs,
		BirdNETURL: api.GetBaseURL(),
		ClipsURL:   api.GetClipsBaseURL(),
		Streams:    mapStreams(diag.Streams),
		Error:      diag.APIError,
		ClipsProbe: &ui.ClipProbe{
			URL:        api.GetClipsBaseURL(),
			Checked:    true,
			Reachable:  diag.ClipsReachable,
			StatusCode: diag.ClipsHTTPStatus,
			Error:      diag.ClipsError,
		},
	}

	if diag.System != nil {
		res.Hostname = diag.System.Hostname
		res.OSDisplay = diag.System.OSDisplay
		res.Environment = diag.System.Environment
		res.AppUptimeSeconds = diag.System.AppUptimeSeconds
	}

	if diag.ClipsHTTPStatus == 403 {
		res.ErrorCode = "clips_403"
		if diag.ClipsHint != "" {
			res.Hints = append(res.Hints, diag.ClipsHint)
		}
	} else if !diag.APIReachable {
		res.ErrorCode = "unreachable"
		res.Hints = append(res.Hints,
			"Verify BirdNET-Go is running and reachable from this machine.",
			"For offline testing, run `birdnet-mcp mock --port 8080` and point BirdNET-Go URL to http://127.0.0.1:8080.",
		)
	}
	if diag.ClipsHint != "" && diag.ClipsHTTPStatus != 403 {
		res.Hints = append(res.Hints, diag.ClipsHint)
	}

	return res, nil
}

func harnessOptionsFromConfig(mode string) harness.Options {
	cfg := config.Resolve(config.Overrides{})
	execPath, _ := os.Executable()
	m := harness.ModeNPX
	if mode == harness.ModeBinary {
		m = harness.ModeBinary
	}
	return harness.Options{
		Mode:       m,
		BinaryPath: execPath,
		BirdNETURL: cfg.BirdNETURL,
		ClipsURL:   cfg.ClipsURL,
		Username:   cfg.Username,
		Password:   cfg.Password,
		AuthToken:  cfg.AuthToken,
	}
}

func harnessMeta(id string) (desc, transport, snippetFmt, secondaryLabel string) {
	switch id {
	case "claude-desktop":
		return "Anthropic Claude Desktop app (macOS, Windows, Linux).", "stdio", "json", ""
	case "claude-code":
		return "Anthropic Claude Code CLI (.mcp.json or `claude mcp add`).", "stdio", "json", "CLI command"
	case "cursor":
		return "Cursor IDE global MCP configuration.", "stdio", "json", ""
	case "vscode":
		return "VS Code / GitHub Copilot workspace MCP configuration.", "stdio", "json", ""
	case "windsurf":
		return "Codeium Windsurf IDE MCP configuration.", "stdio", "json", ""
	case "antigravity":
		return "Google Antigravity MCP configuration.", "stdio", "json", ""
	case "openclaw":
		return "OpenClaw autonomous agent mesh configuration snippet.", "stdio", "json", ""
	case "http":
		return "Remote or headless Streamable HTTP transport (`birdnet-mcp serve --http`).", "http", "json", ""
	default:
		return "MCP client configuration.", "stdio", "json", ""
	}
}

func (b *cliUIBackend) ListHarnesses(_ context.Context, mode string) ([]ui.HarnessInfo, error) {
	opts := harnessOptionsFromConfig(mode)
	opts.RedactSecrets = true
	targets := harness.List(opts)
	out := make([]ui.HarnessInfo, 0, len(targets))
	for _, t := range targets {
		desc, transport, snippetFmt, secLabel := harnessMeta(t.ID)
		out = append(out, ui.HarnessInfo{
			ID:               t.ID,
			Name:             t.Name,
			Description:      desc,
			Mode:             opts.Mode,
			Transport:        transport,
			ConfigPath:       t.ConfigPath,
			SnippetFormat:    snippetFmt,
			Snippet:          t.Snippet,
			SecondarySnippet: t.CLICommand,
			SecondaryLabel:   secLabel,
			CanAutoInstall:   t.SupportsAutoInstall,
			Installed:        t.Installed,
		})
	}
	return out, nil
}

func (b *cliUIBackend) InstallHarness(_ context.Context, id, mode string) (ui.InstallResult, error) {
	opts := harnessOptionsFromConfig(mode)
	res, err := harness.Install(id, opts)
	if err != nil {
		return ui.InstallResult{}, err
	}
	msg := fmt.Sprintf("Installed %q into %s", res.ServerName, res.ConfigPath)
	if res.BackupPath != "" {
		msg = fmt.Sprintf("%s (backup saved to %s)", msg, res.BackupPath)
	}
	return ui.InstallResult{
		ID:         res.TargetID,
		Installed:  true,
		ConfigPath: res.ConfigPath,
		BackupPath: res.BackupPath,
		Message:    msg,
	}, nil
}

func (b *cliUIBackend) GetStationSnapshot(ctx context.Context) (ui.StationSnapshot, error) {
	cfg := config.Resolve(config.Overrides{})
	api := buildClientFromConfig(cfg)
	execPath, _ := os.Executable()
	installMethod := string(updater.DetectInstallMethod(execPath))

	snap := ui.StationSnapshot{
		CheckedAt:        time.Now().UTC().Format(time.RFC3339),
		BirdNETURL:       api.GetBaseURL(),
		Streams:          []ui.StreamStatus{},
		RecentDetections: []ui.DetectionPreview{},
		CurrentVersion:   b.version,
		InstallMethod:    installMethod,
	}

	diag := api.CheckHealth(ctx)
	snap.Online = diag.APIReachable
	snap.Streams = mapStreams(diag.Streams)
	if diag.System != nil {
		snap.Hostname = diag.System.Hostname
		snap.OSDisplay = diag.System.OSDisplay
		snap.Environment = diag.System.Environment
		snap.UptimeSeconds = diag.System.UptimeSeconds
		snap.AppUptimeSeconds = diag.System.AppUptimeSeconds
	}
	if !diag.APIReachable {
		snap.Error = diag.APIError
		return snap, nil
	}

	if detections, err := api.GetRecentDetections(ctx, 10, 0.50, ""); err == nil {
		for _, d := range detections {
			ts := d.Timestamp
			if ts == "" {
				ts = strings.TrimSpace(d.Date + " " + d.Time)
			}
			snap.RecentDetections = append(snap.RecentDetections, ui.DetectionPreview{
				ID:             d.ID,
				Timestamp:      ts,
				CommonName:     d.CommonName,
				ScientificName: d.ScientificName,
				SpeciesCode:    d.SpeciesCode,
				Confidence:     d.Confidence,
				ClipURL:        d.ClipURL,
				ClipName:       d.ClipName,
				IsNewSpecies:   d.IsNewSpecies,
			})
		}
	}

	if daily, err := api.GetDailySummary(ctx, ""); err == nil {
		speciesCount := len(daily)
		total := 0
		for _, item := range daily {
			total += item.Count
		}
		snap.TodayCount = &total
		snap.TodaySpeciesCount = &speciesCount
	}

	return snap, nil
}

func (b *cliUIBackend) CheckUpdate(ctx context.Context) (ui.UpdateStatus, error) {
	res, err := updater.Check(ctx, b.version)
	now := time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		execPath, _ := os.Executable()
		method := updater.DetectInstallMethod(execPath)
		return ui.UpdateStatus{
			CurrentVersion: b.version,
			InstallMethod:  string(method),
			CheckedAt:      now,
			CanApply:       !method.IsManaged(),
			ManualCommand:  method.UpgradeCommand(),
			Error:          err.Error(),
		}, nil
	}
	return ui.UpdateStatus{
		CurrentVersion:  res.CurrentVersion,
		LatestVersion:   res.LatestVersion,
		UpdateAvailable: res.UpdateAvailable,
		InstallMethod:   string(res.InstallMethod),
		ReleaseURL:      res.ReleaseURL,
		ReleaseNotes:    res.ReleaseNotes,
		CheckedAt:       now,
		CanApply:        res.UpdateAvailable && !res.InstallMethod.IsManaged(),
		ManualCommand:   res.UpgradeCommand,
	}, nil
}

func (b *cliUIBackend) ApplyUpdate(ctx context.Context) (ui.UpdateApplyResult, error) {
	res, err := updater.Apply(ctx, b.version)
	if err != nil {
		return ui.UpdateApplyResult{
			Applied:        false,
			CurrentVersion: b.version,
			Message:        err.Error(),
		}, nil
	}
	msg := fmt.Sprintf("Updated birdnet-mcp from %s to %s", res.CurrentVersion, res.UpdatedVersion)
	if !res.Updated {
		msg = fmt.Sprintf("Already up to date (%s)", res.CurrentVersion)
	}
	return ui.UpdateApplyResult{
		Applied:        res.Updated,
		CurrentVersion: res.CurrentVersion,
		TargetVersion:  res.UpdatedVersion,
		Message:        msg,
		RestartNeeded:  res.Updated,
	}, nil
}
