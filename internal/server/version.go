package server

import (
	"context"

	"github.com/zax0rz/birdnet-go-mcp/internal/client"
	"github.com/zax0rz/birdnet-go-mcp/internal/updater"
)

// ServerVersionInfo summarizes the running MCP server version and cached update status.
type ServerVersionInfo struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	InstallMethod   string `json:"install_method,omitempty"`
	UpgradeCommand  string `json:"upgrade_command,omitempty"`
	ReleaseURL      string `json:"release_url,omitempty"`
}

// StationHealthResponse combines BirdNET-Go station diagnostics with MCP server version status.
type StationHealthResponse struct {
	*client.HealthDiagnostic
	MCPServer *ServerVersionInfo `json:"mcp_server,omitempty"`
}

type updateCheckFunc func(ctx context.Context, currentVersion string) *updater.CheckResult

func resolveServerVersionInfo(ctx context.Context, version string, checkFn updateCheckFunc) *ServerVersionInfo {
	if version == "" {
		version = defaultServerVersion
	}
	if checkFn == nil {
		checkFn = updater.CheckCached
	}
	res := checkFn(ctx, version)
	if res == nil {
		return &ServerVersionInfo{CurrentVersion: version}
	}
	upgradeCmd := res.UpgradeCommand
	if res.UpdateAvailable && upgradeCmd == "" {
		upgradeCmd = "birdnet-mcp update"
	}
	return &ServerVersionInfo{
		CurrentVersion:  res.CurrentVersion,
		LatestVersion:   res.LatestVersion,
		UpdateAvailable: res.UpdateAvailable,
		InstallMethod:   string(res.InstallMethod),
		UpgradeCommand:  upgradeCmd,
		ReleaseURL:      res.ReleaseURL,
	}
}
