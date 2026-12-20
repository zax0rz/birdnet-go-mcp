package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	// ModeNPX configures harnesses to invoke birdnet-go-mcp via npx (default).
	ModeNPX = "npx"
	// ModeBinary configures harnesses to invoke the local binary path directly.
	ModeBinary = "binary"

	// DefaultServerName is the MCP server key written into harness configs.
	DefaultServerName = "birdnet"
	// DefaultHTTPURL is the default Streamable HTTP endpoint URL for remote clients.
	DefaultHTTPURL = "http://localhost:8092/mcp"
)

// Options controls snippet generation and installation behavior.
type Options struct {
	Mode       string            // "npx" (default) or "binary"
	BinaryPath string            // optional override for current executable path
	ServerName string            // optional server key override (default "birdnet")
	BirdNETURL string            // sets BIRDNET_BASE_URL when non-empty
	ClipsURL   string            // sets CLIPS_BASE_URL when non-empty
	Username   string            // sets BIRDNET_USERNAME when non-empty
	Password   string            // sets BIRDNET_PASSWORD when non-empty
	AuthToken  string            // sets BIRDNET_AUTH_TOKEN when non-empty
	HTTPURL    string            // Streamable HTTP endpoint URL (default http://localhost:8092/mcp)
	WorkDir    string            // base dir for project-scoped configs (.mcp.json, .vscode/mcp.json)
	HomeDir    string            // optional override for os.UserHomeDir()
	ConfigDir  string            // optional override for os.UserConfigDir()
	GOOS          string            // optional override for runtime.GOOS
	Env           map[string]string // extra environment variables
	RedactSecrets bool              // replace credential values with placeholders in generated snippets
}

// Target describes a supported MCP client harness and its configuration.
type Target struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	ConfigPath          string `json:"config_path,omitempty"`
	Snippet             string `json:"snippet"`
	CLICommand          string `json:"cli_command,omitempty"`
	SupportsAutoInstall bool   `json:"supports_auto_install"`
	Installed           bool   `json:"installed"`
}

// InstallResult describes the result of writing a harness configuration.
type InstallResult struct {
	TargetID   string `json:"target_id"`
	ConfigPath string `json:"config_path"`
	BackupPath string `json:"backup_path,omitempty"`
	Created    bool   `json:"created"`
	ServerName string `json:"server_name"`
}

type targetSpec struct {
	id                  string
	name                string
	rootKey             string
	supportsAutoInstall bool
	isVSCode            bool
	isHTTP              bool
	configPathFn        func(opts normalizedOpts) string
}

type normalizedOpts struct {
	mode          string
	binaryPath    string
	serverName    string
	httpURL       string
	workDir       string
	homeDir       string
	configDir     string
	goos          string
	env           map[string]string
	redactSecrets bool
}

func normalizeOptions(opts Options) normalizedOpts {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != ModeBinary {
		mode = ModeNPX
	}

	serverName := strings.TrimSpace(opts.ServerName)
	if serverName == "" {
		serverName = DefaultServerName
	}

	binaryPath := strings.TrimSpace(opts.BinaryPath)
	if binaryPath == "" {
		if exe, err := os.Executable(); err == nil {
			binaryPath = exe
		} else {
			binaryPath = "birdnet-mcp"
		}
	}

	httpURL := strings.TrimSpace(opts.HTTPURL)
	if httpURL == "" {
		httpURL = DefaultHTTPURL
	}

	goos := strings.TrimSpace(opts.GOOS)
	if goos == "" {
		goos = runtime.GOOS
	}

	homeDir := strings.TrimSpace(opts.HomeDir)
	if homeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			homeDir = h
		}
	}

	configDir := strings.TrimSpace(opts.ConfigDir)
	if configDir == "" {
		if c, err := os.UserConfigDir(); err == nil {
			configDir = c
		}
	}

	workDir := strings.TrimSpace(opts.WorkDir)
	if workDir == "" {
		if wd, err := os.Getwd(); err == nil {
			workDir = wd
		}
	}

	env := make(map[string]string)
	for k, v := range opts.Env {
		if strings.TrimSpace(k) != "" && v != "" {
			env[k] = v
		}
	}
	if v := strings.TrimSpace(opts.BirdNETURL); v != "" {
		env["BIRDNET_BASE_URL"] = v
	}
	if v := strings.TrimSpace(opts.ClipsURL); v != "" {
		env["CLIPS_BASE_URL"] = v
	}
	if v := strings.TrimSpace(opts.Username); v != "" {
		env["BIRDNET_USERNAME"] = v
	}
	if opts.Password != "" {
		env["BIRDNET_PASSWORD"] = opts.Password
	}
	if v := strings.TrimSpace(opts.AuthToken); v != "" {
		env["BIRDNET_AUTH_TOKEN"] = v
	}

	return normalizedOpts{
		mode:          mode,
		binaryPath:    binaryPath,
		serverName:    serverName,
		httpURL:       httpURL,
		workDir:       workDir,
		homeDir:       homeDir,
		configDir:     configDir,
		goos:          goos,
		env:           env,
		redactSecrets: opts.RedactSecrets,
	}
}

func (o normalizedOpts) hasCredentials() bool {
	return o.env["BIRDNET_PASSWORD"] != "" || o.env["BIRDNET_AUTH_TOKEN"] != ""
}

func (o normalizedOpts) commandAndArgs() (string, []string) {
	if o.mode == ModeBinary {
		return o.binaryPath, []string{"serve"}
	}
	return "npx", []string{"-y", "birdnet-go-mcp", "serve"}
}

func (o normalizedOpts) serverEntry(spec targetSpec) map[string]any {
	if spec.isHTTP {
		return map[string]any{
			"url":       o.httpURL,
			"transport": "streamable-http",
		}
	}

	cmd, args := o.commandAndArgs()
	entry := map[string]any{
		"command": cmd,
		"args":    args,
	}
	if spec.isVSCode {
		entry["type"] = "stdio"
	}
	if len(o.env) > 0 {
		envCopy := make(map[string]string, len(o.env))
		for k, v := range o.env {
			envCopy[k] = v
		}
		entry["env"] = envCopy
	}
	return entry
}

func isSecretEnvKey(k string) bool {
	return k == "BIRDNET_PASSWORD" || k == "BIRDNET_AUTH_TOKEN"
}

func (o normalizedOpts) serverEntryForSnippet(spec targetSpec) map[string]any {
	entry := o.serverEntry(spec)
	if !o.redactSecrets {
		return entry
	}
	if envMap, ok := entry["env"].(map[string]string); ok {
		for k := range envMap {
			if isSecretEnvKey(k) {
				envMap[k] = "<" + k + ">"
			}
		}
	}
	return entry
}

func (o normalizedOpts) claudeCodeCommand() string {
	cmd, args := o.commandAndArgs()
	parts := []string{"claude", "mcp", "add", o.serverName}
	keys := make([]string, 0, len(o.env))
	for k := range o.env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if isSecretEnvKey(k) {
			parts = append(parts, "-e", fmt.Sprintf(`%s="$%s"`, k, k))
			continue
		}
		parts = append(parts, "-e", fmt.Sprintf("%s=%s", k, shellQuoteIfNeeded(o.env[k])))
	}
	parts = append(parts, "--", shellQuoteIfNeeded(cmd))
	for _, a := range args {
		parts = append(parts, shellQuoteIfNeeded(a))
	}
	return strings.Join(parts, " ")
}

func shellQuoteIfNeeded(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\n'\"\\$`&|;()<>") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func claudeDesktopPath(o normalizedOpts) string {
	switch o.goos {
	case "darwin":
		if o.homeDir != "" {
			return filepath.Join(o.homeDir, "Library", "Application Support", "Claude", "claude_desktop_config.json")
		}
	case "windows":
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" && o.configDir == "" {
			return filepath.Join(appData, "Claude", "claude_desktop_config.json")
		}
		if o.configDir != "" {
			return filepath.Join(o.configDir, "Claude", "claude_desktop_config.json")
		}
	default:
		if o.configDir != "" {
			return filepath.Join(o.configDir, "Claude", "claude_desktop_config.json")
		}
		if o.homeDir != "" {
			return filepath.Join(o.homeDir, ".config", "Claude", "claude_desktop_config.json")
		}
	}
	if o.configDir != "" {
		return filepath.Join(o.configDir, "Claude", "claude_desktop_config.json")
	}
	return "claude_desktop_config.json"
}

func targetSpecs() []targetSpec {
	return []targetSpec{
		{
			id:                  "claude-desktop",
			name:                "Claude Desktop",
			rootKey:             "mcpServers",
			supportsAutoInstall: true,
			configPathFn:        claudeDesktopPath,
		},
		{
			id:                  "claude-code",
			name:                "Claude Code",
			rootKey:             "mcpServers",
			supportsAutoInstall: true,
			configPathFn: func(o normalizedOpts) string {
				return filepath.Join(o.workDir, ".mcp.json")
			},
		},
		{
			id:                  "cursor",
			name:                "Cursor",
			rootKey:             "mcpServers",
			supportsAutoInstall: true,
			configPathFn: func(o normalizedOpts) string {
				return filepath.Join(o.homeDir, ".cursor", "mcp.json")
			},
		},
		{
			id:                  "vscode",
			name:                "VS Code",
			rootKey:             "servers",
			supportsAutoInstall: true,
			isVSCode:            true,
			configPathFn: func(o normalizedOpts) string {
				return filepath.Join(o.workDir, ".vscode", "mcp.json")
			},
		},
		{
			id:                  "windsurf",
			name:                "Windsurf",
			rootKey:             "mcpServers",
			supportsAutoInstall: true,
			configPathFn: func(o normalizedOpts) string {
				return filepath.Join(o.homeDir, ".codeium", "windsurf", "mcp_config.json")
			},
		},
		{
			id:                  "antigravity",
			name:                "Antigravity",
			rootKey:             "mcpServers",
			supportsAutoInstall: true,
			configPathFn: func(o normalizedOpts) string {
				return filepath.Join(o.homeDir, ".gemini", "antigravity", "mcp_config.json")
			},
		},
		{
			id:                  "openclaw",
			name:                "OpenClaw",
			rootKey:             "mcpServers",
			supportsAutoInstall: false,
			configPathFn: func(o normalizedOpts) string {
				return filepath.Join(o.homeDir, ".openclaw", "openclaw.json")
			},
		},
		{
			id:                  "http",
			name:                "Streamable HTTP (remote / headless)",
			rootKey:             "mcpServers",
			supportsAutoInstall: false,
			isHTTP:              true,
			configPathFn:        func(_ normalizedOpts) string { return "" },
		},
	}
}

func findSpec(id string) (targetSpec, bool) {
	want := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range targetSpecs() {
		if spec.id == want {
			return spec, true
		}
	}
	return targetSpec{}, false
}

func buildTarget(spec targetSpec, o normalizedOpts) Target {
	cfgPath := spec.configPathFn(o)
	snippetObj := map[string]any{
		spec.rootKey: map[string]any{
			o.serverName: o.serverEntryForSnippet(spec),
		},
	}
	snippetBytes, _ := json.MarshalIndent(snippetObj, "", "  ")

	t := Target{
		ID:                  spec.id,
		Name:                spec.name,
		ConfigPath:          cfgPath,
		Snippet:             string(snippetBytes),
		SupportsAutoInstall: spec.supportsAutoInstall,
		Installed:           isInstalled(cfgPath, spec.rootKey, o.serverName),
	}
	if spec.id == "claude-code" {
		t.CLICommand = o.claudeCodeCommand()
	}
	return t
}

func isInstalled(cfgPath, rootKey, serverName string) bool {
	if cfgPath == "" {
		return false
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return false
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return false
	}
	servers, ok := doc[rootKey].(map[string]any)
	if !ok {
		return false
	}
	_, exists := servers[serverName]
	return exists
}

// List returns all supported MCP harness targets with generated snippets and
// current installation status.
func List(opts Options) []Target {
	o := normalizeOptions(opts)
	specs := targetSpecs()
	targets := make([]Target, 0, len(specs))
	for _, spec := range specs {
		targets = append(targets, buildTarget(spec, o))
	}
	return targets
}

// Get returns a single harness target by ID.
func Get(targetID string, opts Options) (Target, bool) {
	spec, ok := findSpec(targetID)
	if !ok {
		return Target{}, false
	}
	return buildTarget(spec, normalizeOptions(opts)), true
}

// Install safely merges the birdnet MCP server configuration into the target
// harness JSON config file. If the file already exists, a .bak backup is
// created before overwriting and all existing servers/keys are preserved.
func Install(targetID string, opts Options) (*InstallResult, error) {
	spec, ok := findSpec(targetID)
	if !ok {
		return nil, fmt.Errorf("unknown harness target %q", targetID)
	}
	if !spec.supportsAutoInstall {
		return nil, fmt.Errorf("harness %q does not support auto-install; copy the generated snippet manually", spec.id)
	}

	o := normalizeOptions(opts)
	cfgPath := spec.configPathFn(o)
	if cfgPath == "" {
		return nil, fmt.Errorf("could not resolve config path for harness %q", spec.id)
	}

	result := &InstallResult{
		TargetID:   spec.id,
		ConfigPath: cfgPath,
		ServerName: o.serverName,
	}

	doc := make(map[string]any)
	fileMode := os.FileMode(0o644)
	if o.hasCredentials() {
		fileMode = 0o600
	}

	existingData, err := os.ReadFile(cfgPath)
	switch {
	case err == nil:
		if info, statErr := os.Stat(cfgPath); statErr == nil && !o.hasCredentials() {
			fileMode = info.Mode().Perm()
		}
		if strings.TrimSpace(string(existingData)) != "" {
			if err := json.Unmarshal(existingData, &doc); err != nil {
				return nil, fmt.Errorf("existing config %s is not valid JSON (refusing to overwrite): %w", cfgPath, err)
			}
			if doc == nil {
				doc = make(map[string]any)
			}
		}
		backupPath := cfgPath + ".bak"
		if err := writeFileAtomic(backupPath, existingData, fileMode); err != nil {
			return nil, fmt.Errorf("create backup %s: %w", backupPath, err)
		}
		result.BackupPath = backupPath
	case errors.Is(err, os.ErrNotExist):
		result.Created = true
	default:
		return nil, fmt.Errorf("read existing config %s: %w", cfgPath, err)
	}

	servers, ok := doc[spec.rootKey].(map[string]any)
	if !ok {
		if _, exists := doc[spec.rootKey]; exists && doc[spec.rootKey] != nil {
			return nil, fmt.Errorf("existing key %q in %s is not a JSON object", spec.rootKey, cfgPath)
		}
		servers = make(map[string]any)
	}
	servers[o.serverName] = o.serverEntry(spec)
	doc[spec.rootKey] = servers

	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal config: %w", err)
	}
	encoded = append(encoded, '\n')

	dir := filepath.Dir(cfgPath)
	dirMode := os.FileMode(0o755)
	if o.hasCredentials() {
		dirMode = 0o700
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, fmt.Errorf("create config dir %s: %w", dir, err)
	}

	if err := writeFileAtomic(cfgPath, encoded, fileMode); err != nil {
		return nil, fmt.Errorf("replace config %s: %w", cfgPath, err)
	}

	return result, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".mcp-config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
