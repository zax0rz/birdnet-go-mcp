<p align="center">
  <img src="assets/icon.svg" alt="birdnet-go-mcp icon" width="96" height="96">
</p>

<h1 align="center">birdnet-go-mcp</h1>

<p align="center">
  <strong>A high-performance Model Context Protocol (MCP) server, CLI & local config UI for <a href="https://github.com/tphakala/birdnet-go">BirdNET-Go</a> bioacoustic observatories.</strong>
  <br>
  <em>Connect Claude Desktop, Claude Code, Cursor, VS Code, Windsurf, Antigravity, and OpenClaw to your backyard bird monitoring station.</em>
</p>

<p align="center">
  <a href="https://github.com/zax0rz/birdnet-go-mcp/releases"><img src="https://img.shields.io/github/v/release/zax0rz/birdnet-go-mcp?style=flat-square&color=2c4a37" alt="Latest Release"></a>
  <a href="https://www.npmjs.com/package/birdnet-go-mcp"><img src="https://img.shields.io/npm/v/birdnet-go-mcp?style=flat-square&color=b34a2f&logo=npm" alt="npm package"></a>
  <a href="https://glama.ai/mcp/servers/zax0rz/birdnet-go-mcp"><img src="https://glama.ai/mcp/servers/zax0rz/birdnet-go-mcp/badges/score.svg" alt="Glama MCP Server"></a>
  <a href="https://github.com/zax0rz/birdnet-go-mcp/blob/main/LICENSE"><img src="https://img.shields.io/badge/license-MIT-4e5530?style=flat-square" alt="MIT License"></a>
  <a href="https://golang.org"><img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go" alt="Go Version"></a>
  <a href="https://modelcontextprotocol.io"><img src="https://img.shields.io/badge/MCP-Official%20Go%20SDK-e3a63a?style=flat-square" alt="Model Context Protocol"></a>
  <a href="https://github.com/tphakala/birdnet-go"><img src="https://img.shields.io/badge/BirdNET--Go-v2-orange?style=flat-square" alt="BirdNET-Go"></a>
</p>

---

## Highlights

- **Built on the Official Go MCP SDK**: Powered by [`github.com/modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk) with full **stdio**, **Streamable HTTP (`/mcp`)**, and legacy **SSE (`/sse`)** transports.
- **Deep BirdNET-Go v2 Integration**: Interfaces directly with BirdNET-Go's v2 REST API — detections, daily summaries, new arrivals, species accumulation curves, seasonal phenology, RTSP stream telemetry, system health, and audio clips (with built-in Caddy `403` permission diagnostics).
- **Embedded Local Config UI (`birdnet-mcp ui`)**: Zero-dependency React UI embedded straight into the static Go binary (`//go:embed`) — configure your station, test connections, check for updates, and auto-install into AI harnesses from a local `birdz0rz` field-report interface.
- **One-Click Harness Setup (`birdnet-mcp setup`)**: Generates or safely merges (with `.bak` backups) MCP configs for Claude Desktop, Claude Code, Cursor, VS Code / Copilot, Windsurf, Antigravity, OpenClaw, and remote Streamable HTTP clients.
- **Self-Updating (`birdnet-mcp update`)**: Verifies GitHub Release checksums via `go-selfupdate`, respects package-manager installs (`npx`, Homebrew, Docker), and ad-hoc codesigns macOS binaries for Apple Silicon AMFI.
- **Offline Mock Server (`birdnet-mcp mock`)**: Built-in synthetic BirdNET-Go v2 fixture server with failure-mode simulation (`offline`, `auth`, `clip403`) for developing or testing when your outdoor station is offline.
- **Zero-Dependency Static Binary**: Single `CGO_ENABLED=0` binary for Linux, macOS, Windows, and Raspberry Pi (`arm64` / `armv7`), plus instant `npx` and multi-arch GHCR Docker images.
- **Context-Protected (8KB Envelope) & Read-Only**: Hard-capped JSON output with `readOnlyHint` and `idempotentHint` annotations for safe, parallel agent tool calls.

---

## Architecture

```mermaid
flowchart LR
    subgraph Station["Backyard Observatory"]
        MIC["Outdoor Mic (RTSP / Audio)"] --> BNG["BirdNET-Go v2 REST API (:8080)"]
        BNG --> CLIPS["Clips Server (Caddy / Nginx :8091)"]
    end

    MOCK["birdnet-mcp mock (Offline Synthetic Fixtures)"] -. "dev / CI" .-> CORE

    subgraph Binary["birdnet-mcp (Single Static Go Binary)"]
        CORE["BirdNET-Go v2 Client & Health Probe"]
        MCP["Official Go MCP SDK (stdio · /mcp · /sse)"]
        UI["Embedded Web UI (go:embed :8093)"]
        CLI["CLI · setup · update (go-selfupdate)"]
        CFG[("~/.config/birdnet-go-mcp/config.json")]
        CORE --> MCP
        CORE --> UI
        CORE --> CLI
        CFG -.-> CORE
    end

    BNG --> CORE
    CLIPS --> CORE

    subgraph Harnesses["AI Harnesses & Clients"]
        CD["Claude Desktop / Code"]
        IDE["Cursor / VS Code / Windsurf"]
        AG["Antigravity / OpenClaw"]
    end

    MCP <--> CD
    MCP <--> IDE
    MCP <--> AG
```

---

## Quick Start

### 1. Instant Run via NPX (Recommended for Node users)

No Go installation needed. Downloads and caches the native binary for your platform automatically:

```bash
# Open the local web UI to configure your station and AI harnesses
npx -y birdnet-go-mcp ui

# Or check station health directly in your terminal
npx -y birdnet-go-mcp status
```

### 2. Homebrew (macOS & Linux)

```bash
brew install zax0rz/tap/birdnet-mcp
```

### 3. Install via Go

```bash
go install github.com/zax0rz/birdnet-go-mcp/cmd/birdnet-mcp@latest
```

### 4. Docker (Multi-Arch `linux/amd64` & `linux/arm64`)

```bash
docker run --rm -p 8092:8092 \
  -e BIRDNET_BASE_URL="http://192.0.2.10:8080" \
  -e CLIPS_BASE_URL="http://192.0.2.10:8091" \
  ghcr.io/zax0rz/birdnet-go-mcp:latest serve --http --port 8092
```

### 5. Pre-Compiled Binaries

Download static binaries from [GitHub Releases](https://github.com/zax0rz/birdnet-go-mcp/releases) for `darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, `linux-armv7`, and `windows-amd64`.

---

## Visual Setup UI & One-Click Harness Installer

### Local Web UI

Launch the embedded configuration, diagnostics, and harness setup UI (binds to `127.0.0.1:8093` and opens your browser):

```bash
birdnet-mcp ui
```

- **Station & Config**: Save your BirdNET-Go URL, clips URL, and optional Basic/Bearer auth to `~/.config/birdnet-go-mcp/config.json`, then run **Test Connection** to verify API reachability, stream throughput, and clip server permissions.
- **Harness Setup**: Toggle `npx` vs. native binary mode, copy ready-to-paste snippets, or click **Auto-Install** (creates a `.bak` backup before merging).
- **Activity & Updates**: Inspect live station health, recent detections, and release updates.

<p align="center">
  <img src="docs/screenshots/ui-activity.png" alt="birdnet-mcp UI — Activity & Updates tab showing station health and synthetic mock detections" width="49%">
  <img src="docs/screenshots/ui-harnesses.png" alt="birdnet-mcp UI — Harness Setup tab showing one-click MCP configs for Claude Desktop, Claude Code, and other clients" width="49%">
</p>
<p align="center">
  <em>Embedded local web UI (<code>birdnet-mcp ui</code>) shown connected to the built-in synthetic mock server (<code>birdnet-mcp mock</code>).</em>
</p>

### CLI Harness Setup (`birdnet-mcp setup`)

```bash
# List all supported harnesses and whether birdnet is already configured
birdnet-mcp setup --list

# Print config snippet for a specific harness
birdnet-mcp setup --harness claude-desktop

# Auto-install (safely merges into existing JSON with a .bak backup)
birdnet-mcp setup --harness cursor --install
birdnet-mcp setup --harness vscode --install
birdnet-mcp setup --harness antigravity --install
```

Supported harness IDs: `claude-desktop`, `claude-code`, `cursor`, `vscode`, `windsurf`, `antigravity`, `openclaw`, and `http`.

---

## Manual Client & Harness Setup

### Claude Desktop, Cursor, Windsurf & Antigravity

```json
{
  "mcpServers": {
    "birdnet": {
      "command": "npx",
      "args": ["-y", "birdnet-go-mcp", "serve"],
      "env": {
        "BIRDNET_BASE_URL": "http://192.0.2.10:8080",
        "CLIPS_BASE_URL": "http://192.0.2.10:8091"
      }
    }
  }
}
```

### Claude Code

```bash
claude mcp add birdnet -- npx -y birdnet-go-mcp serve
```

### VS Code / GitHub Copilot (`.vscode/mcp.json`)

```json
{
  "servers": {
    "birdnet": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "birdnet-go-mcp", "serve"],
      "env": {
        "BIRDNET_BASE_URL": "http://192.0.2.10:8080",
        "CLIPS_BASE_URL": "http://192.0.2.10:8091"
      }
    }
  }
}
```

### Remote / Headless Agents (Streamable HTTP & Legacy SSE)

```bash
# Start HTTP server on port 8092 (serves /mcp for Streamable HTTP and /sse for legacy SSE)
birdnet-mcp serve --http --port 8092
```

Point modern MCP clients to `http://<your-server-ip>:8092/mcp` (or `http://<your-server-ip>:8092/sse` for legacy SSE clients).

---

## Updating (`birdnet-mcp update`)

```bash
# Check for newer releases without modifying anything
birdnet-mcp update --check

# Download, verify SHA-256 checksum, and atomically update the binary
birdnet-mcp update
```

- On macOS, standalone updates automatically run ad-hoc `codesign -s - --force` to satisfy Apple Silicon AMFI.
- If installed via `npx`, Homebrew, or Docker, `birdnet-mcp update` detects the package manager and prints the native upgrade command instead of mutating managed files.
- Interactive CLI commands perform a cached 24-hour update check (`stderr` only; never runs during `serve`). Disable with `BIRDNET_NO_UPDATE_CHECK=1` or `"auto_update_check": false` in `config.json`.

---

## Interactive CLI & Offline Mock Server

```bash
# Check station health, RTSP mic stream, detector host & clips probe
birdnet-mcp status

# View recent high-confidence detections
birdnet-mcp recent --limit 5 --min-conf 0.80

# Species activity leaderboard & migration arrivals
birdnet-mcp summary
birdnet-mcp arrivals

# Resolve or download an audio recording
birdnet-mcp clip sialia_sialis_95p_20260904T195819Z.wav --download --out bluebird.wav

# Run a local synthetic BirdNET-Go v2 mock server when your station is offline
birdnet-mcp mock --port 8080
birdnet-mcp mock --port 8080 --fail clip403   # simulate Caddy 403 permission error
```

---

## MCP Tool, Resource & Prompt Reference

### Tools (10 Read-Only, Parallel-Safe Tools)

| Tool | Parameters | Description |
| :--- | :--- | :--- |
| `get_recent_detections` | `limit` (1–25), `min_confidence` (0–1), `species_code` | Most recent bird acoustic detections with confidence scores, timestamps, and clip URLs. |
| `search_detections` | `date` (`YYYY-MM-DD`), `species`, `min_confidence`, `limit` | Historical search through BirdNET-Go detection records. |
| `get_detection_detail` | `id` (int, required) | Full metadata for a single detection: weather, confidence, and audio clip info. |
| `get_today_summary` | `date` (optional `YYYY-MM-DD`) | Daily species detection summary via `/api/v2/analytics/species/daily` (with automatic fallback to cumulative summary on older BirdNET-Go versions). |
| `get_new_arrivals` | *(none)* | Species detected for the first time ever or newly arrived this season/year. |
| `get_station_health` | *(none)* | Structured diagnostics: API reachability & latency, RTSP stream telemetry, host uptime, clips file server probe (with Caddy `403` hint), and cached `birdnet-go-mcp` version/update status. |
| `get_species_accumulation` | `days` (optional int) | Biodiversity species accumulation curve over time (`/api/v2/analytics/species/accumulation`). |
| `get_species_phenology` | `species` (optional string) | Seasonal arrival and departure phenology (`/api/v2/analytics/species/phenology`). |
| `get_audio_clip` | `detection_id` or `clip_name` (optional `detection_date` with name) | Resolve a station WAV URL by ID or a file-server URL by name. |
| `get_audio_clip_base64` | `detection_id` or `clip_name` (optional `detection_date` with name) | Return native MCP audio/wav by ID (4 MiB max) or legacy base64 JSON by name (2 MiB max). |

For stations serving WAV files at `/api/v2/audio/{id}`, call
`get_audio_clip_base64` with `{"detection_id":42}` to listen directly in an
audio-capable MCP client. The station handles authentication. No separate
clips server is needed for this call. Use `get_audio_clip` with the same ID
for a link. The recipient needs access to the station. The clips health
check still reports the separate file server. Request individual recordings
only when needed, since inline audio can be large.

### MCP Resources

- `birdnet://station/health` — Live structured health, clips diagnostic, and MCP server update snapshot.
- `birdnet://detections/recent` — The 10 most recent detections.
- `birdnet://species/summary` — Cumulative species occurrence summary.
- `birdnet://species/daily` — Today's per-species detection summary.
- `birdnet://server/version` — Running `birdnet-go-mcp` version, install method, and cached (24h) update availability with upgrade command.

### MCP Prompts

- `daily_backyard_brief` — Morning observatory dispatch workflow template.
- `investigate_detection` — Deep-dive workflow for evaluating borderline or rare detections.
- `migration_check` — Seasonal phenology and new arrivals briefing workflow.

---

## Configuration Precedence

Settings resolve in order: **CLI flags > Environment variables > `~/.config/birdnet-go-mcp/config.json` > Defaults**.

| Environment Variable | CLI Flag | Default | Description |
| :--- | :--- | :--- | :--- |
| `BIRDNET_BASE_URL` | `--birdnet-url` | `http://localhost:8080` | BirdNET-Go v2 REST API base URL |
| `CLIPS_BASE_URL` | `--clips-url` | `http://localhost:8091` | Base URL for audio clips file server |
| `BIRDNET_USERNAME` | `--user` | *(empty)* | Optional HTTP Basic Auth username |
| `BIRDNET_PASSWORD` | `--pass` | *(empty)* | Optional HTTP Basic Auth password |
| `BIRDNET_AUTH_TOKEN` | `--token` | *(empty)* | Optional Bearer authorization token |
| `REQUEST_TIMEOUT_SECONDS` | *(config/env)* | `5` | HTTP client timeout in seconds |
| `BIRDNET_NO_UPDATE_CHECK` | *(env)* | *(unset)* | Set to `1` to disable CLI and MCP background update checks |
| `BIRDNET_CONFIG_PATH` | *(env)* | OS config dir | Override path to `config.json` |

---

## Contributing & Development

```bash
git clone https://github.com/zax0rz/birdnet-go-mcp.git
cd birdnet-go-mcp

# Build the embedded React UI (outputs to internal/ui/dist/)
make ui-build

# Run full Go test suite with race detector
make test

# Start the offline mock BirdNET-Go v2 server
make mock

# Build local static binary
make build
```

---

## Credits & License

- Built with the official [`modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk).
- Self-update powered by [`creativeprojects/go-selfupdate`](https://github.com/creativeprojects/go-selfupdate).
- Designed for [`tphakala/birdnet-go`](https://github.com/tphakala/birdnet-go) with the [`birdz0rz`](https://birdz0rz.com) field-report visual language.
- Licensed under the [MIT License](LICENSE).
