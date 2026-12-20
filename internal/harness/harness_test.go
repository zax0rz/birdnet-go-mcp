package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testOptions(t *testing.T) Options {
	t.Helper()
	base := t.TempDir()
	return Options{
		HomeDir:   filepath.Join(base, "home"),
		ConfigDir: filepath.Join(base, "config"),
		WorkDir:   filepath.Join(base, "work"),
		GOOS:      "linux",
	}
}

func TestListAllTargetsAndModes(t *testing.T) {
	opts := testOptions(t)
	targets := List(opts)

	wantIDs := []string{
		"claude-desktop",
		"claude-code",
		"cursor",
		"vscode",
		"windsurf",
		"antigravity",
		"openclaw",
		"http",
	}
	if len(targets) != len(wantIDs) {
		t.Fatalf("len(List()) = %d, want %d", len(targets), len(wantIDs))
	}
	for i, id := range wantIDs {
		if targets[i].ID != id {
			t.Errorf("targets[%d].ID = %q, want %q", i, targets[i].ID, id)
		}
		if targets[i].Snippet == "" {
			t.Errorf("target %q has empty snippet", id)
		}
		if targets[i].Installed {
			t.Errorf("target %q unexpectedly marked installed", id)
		}
	}

	// Verify npx default command.
	cd, _ := Get("claude-desktop", opts)
	if !strings.Contains(cd.Snippet, `"npx"`) || !strings.Contains(cd.Snippet, `"birdnet-go-mcp"`) {
		t.Errorf("expected npx snippet for claude-desktop, got:\n%s", cd.Snippet)
	}

	// Verify claude-code CLI command.
	cc, _ := Get("claude-code", opts)
	if !strings.HasPrefix(cc.CLICommand, "claude mcp add birdnet -- npx -y birdnet-go-mcp serve") {
		t.Errorf("unexpected claude-code CLI command: %q", cc.CLICommand)
	}

	// Verify vscode uses "servers" root key and type "stdio".
	vs, _ := Get("vscode", opts)
	if !strings.Contains(vs.Snippet, `"servers"`) || !strings.Contains(vs.Snippet, `"stdio"`) {
		t.Errorf("expected vscode servers/stdio snippet, got:\n%s", vs.Snippet)
	}

	// Verify http target uses streamable-http transport.
	httpTarget, _ := Get("http", opts)
	if !strings.Contains(httpTarget.Snippet, `"streamable-http"`) || httpTarget.SupportsAutoInstall {
		t.Errorf("unexpected http target: %+v", httpTarget)
	}

	// Verify binary mode.
	binOpts := opts
	binOpts.Mode = ModeBinary
	binOpts.BinaryPath = "/usr/local/bin/birdnet-mcp"
	binOpts.BirdNETURL = "http://pi.local:8080"
	cdBin, _ := Get("claude-desktop", binOpts)
	if !strings.Contains(cdBin.Snippet, `"/usr/local/bin/birdnet-mcp"`) || !strings.Contains(cdBin.Snippet, `"BIRDNET_BASE_URL"`) {
		t.Errorf("expected binary snippet with env, got:\n%s", cdBin.Snippet)
	}
}

func TestClaudeDesktopOSPaths(t *testing.T) {
	opts := testOptions(t)

	opts.GOOS = "darwin"
	d, _ := Get("claude-desktop", opts)
	if !strings.HasSuffix(d.ConfigPath, filepath.Join("Library", "Application Support", "Claude", "claude_desktop_config.json")) {
		t.Errorf("darwin path = %q", d.ConfigPath)
	}

	opts.GOOS = "windows"
	w, _ := Get("claude-desktop", opts)
	if !strings.HasSuffix(w.ConfigPath, filepath.Join("Claude", "claude_desktop_config.json")) {
		t.Errorf("windows path = %q", w.ConfigPath)
	}

	opts.GOOS = "linux"
	l, _ := Get("claude-desktop", opts)
	if !strings.HasSuffix(l.ConfigPath, filepath.Join("Claude", "claude_desktop_config.json")) {
		t.Errorf("linux path = %q", l.ConfigPath)
	}
}

func TestInstallCreatesAndMergesWithBackup(t *testing.T) {
	opts := testOptions(t)

	// Fresh install for cursor.
	res1, err := Install("cursor", opts)
	if err != nil {
		t.Fatalf("Install(cursor) fresh error = %v", err)
	}
	if !res1.Created || res1.BackupPath != "" {
		t.Fatalf("unexpected fresh InstallResult: %+v", res1)
	}
	cur, _ := Get("cursor", opts)
	if !cur.Installed {
		t.Fatal("expected cursor to report Installed = true after Install")
	}

	// Seed an existing config with another server and top-level key.
	vscodePath := filepath.Join(opts.WorkDir, ".vscode", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(vscodePath), 0o755); err != nil {
		t.Fatalf("mkdir .vscode: %v", err)
	}
	orig := `{
  "inputs": [{"id": "keep-me"}],
  "servers": {
    "other-server": {
      "command": "other",
      "args": []
    }
  }
}
`
	if err := os.WriteFile(vscodePath, []byte(orig), 0o644); err != nil {
		t.Fatalf("write existing vscode config: %v", err)
	}

	opts.AuthToken = "secret-tok"
	res2, err := Install("vscode", opts)
	if err != nil {
		t.Fatalf("Install(vscode) merge error = %v", err)
	}
	if res2.Created {
		t.Errorf("expected Created = false when merging")
	}
	if res2.BackupPath != vscodePath+".bak" {
		t.Fatalf("BackupPath = %q, want %q", res2.BackupPath, vscodePath+".bak")
	}

	bakBytes, err := os.ReadFile(res2.BackupPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if string(bakBytes) != orig {
		t.Fatalf("backup content mismatch:\ngot:  %q\nwant: %q", string(bakBytes), orig)
	}

	mergedBytes, err := os.ReadFile(vscodePath)
	if err != nil {
		t.Fatalf("read merged config: %v", err)
	}
	var merged map[string]any
	if err := json.Unmarshal(mergedBytes, &merged); err != nil {
		t.Fatalf("parse merged config: %v", err)
	}
	if _, ok := merged["inputs"]; !ok {
		t.Errorf("existing top-level key 'inputs' was lost")
	}
	servers, ok := merged["servers"].(map[string]any)
	if !ok {
		t.Fatalf("servers key missing or wrong type: %+v", merged)
	}
	if _, ok := servers["other-server"]; !ok {
		t.Errorf("existing server 'other-server' was clobbered")
	}
	birdnet, ok := servers["birdnet"].(map[string]any)
	if !ok {
		t.Fatalf("birdnet server entry missing: %+v", servers)
	}
	if birdnet["type"] != "stdio" {
		t.Errorf("birdnet type = %v, want stdio", birdnet["type"])
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(vscodePath)
		if err != nil {
			t.Fatalf("stat vscodePath: %v", err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("config with credentials perm = %o, want 600", mode)
		}
	}
}

func TestInstallSafetyErrors(t *testing.T) {
	opts := testOptions(t)

	if _, err := Install("does-not-exist", opts); err == nil {
		t.Fatal("expected error for unknown target")
	}
	if _, err := Install("http", opts); err == nil {
		t.Fatal("expected error for non-auto-installable target 'http'")
	}
	if _, err := Install("openclaw", opts); err == nil {
		t.Fatal("expected error for non-auto-installable target 'openclaw'")
	}

	// Refuse to overwrite invalid JSON.
	agPath := filepath.Join(opts.HomeDir, ".gemini", "antigravity", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(agPath), 0o755); err != nil {
		t.Fatalf("mkdir antigravity: %v", err)
	}
	badContent := "{broken json"
	if err := os.WriteFile(agPath, []byte(badContent), 0o644); err != nil {
		t.Fatalf("write bad json: %v", err)
	}
	if _, err := Install("antigravity", opts); err == nil {
		t.Fatal("expected error when existing JSON is invalid")
	}
	after, _ := os.ReadFile(agPath)
	if string(after) != badContent {
		t.Fatalf("invalid JSON file was modified: %q", after)
	}
}
