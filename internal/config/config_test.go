package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		EnvConfigPath,
		EnvBirdNETBaseURL,
		EnvClipsBaseURL,
		EnvUsername,
		EnvPassword,
		EnvAuthToken,
		EnvRequestTimeoutSeconds,
	} {
		t.Setenv(k, "")
	}
}

func TestDefaultPathOverride(t *testing.T) {
	clearConfigEnv(t)
	custom := filepath.Join(t.TempDir(), "custom", "cfg.json")
	t.Setenv(EnvConfigPath, custom)

	got, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath() error = %v", err)
	}
	if got != custom {
		t.Fatalf("DefaultPath() = %q, want %q", got, custom)
	}
}

func TestLoadMissingReturnsDefaults(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv(EnvConfigPath, filepath.Join(t.TempDir(), "nonexistent.json"))

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.BirdNETURL != DefaultBirdNETURL {
		t.Errorf("BirdNETURL = %q, want %q", cfg.BirdNETURL, DefaultBirdNETURL)
	}
	if cfg.ClipsURL != DefaultClipsURL {
		t.Errorf("ClipsURL = %q, want %q", cfg.ClipsURL, DefaultClipsURL)
	}
	if cfg.RequestTimeoutSeconds != DefaultRequestTimeoutSeconds {
		t.Errorf("RequestTimeoutSeconds = %d, want %d", cfg.RequestTimeoutSeconds, DefaultRequestTimeoutSeconds)
	}
	if !cfg.IsAutoUpdateCheckEnabled() {
		t.Errorf("AutoUpdateCheck = false, want true")
	}
	if cfg.UIPort != DefaultUIPort {
		t.Errorf("UIPort = %d, want %d", cfg.UIPort, DefaultUIPort)
	}
	if cfg.RequestTimeout() != 5*time.Second {
		t.Errorf("RequestTimeout() = %v, want 5s", cfg.RequestTimeout())
	}
}

func TestSaveAndLoadPermissionsAndRoundTrip(t *testing.T) {
	clearConfigEnv(t)
	dir := filepath.Join(t.TempDir(), "nested", "birdnet-go-mcp")
	path := filepath.Join(dir, "config.json")
	t.Setenv(EnvConfigPath, path)

	want := &Config{
		BirdNETURL:            "http://pi.local:8080",
		ClipsURL:              "http://pi.local:8091",
		Username:              "observer",
		Password:              "s3cr3t!",
		AuthToken:             "tok_abc123",
		RequestTimeoutSeconds: 12,
		AutoUpdateCheck:       BoolPtr(false),
		UIPort:                9093,
	}

	if err := Save(want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat dir: %v", err)
		}
		if mode := dirInfo.Mode().Perm(); mode != 0o700 {
			t.Errorf("dir perm = %o, want 700", mode)
		}
		fileInfo, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat file: %v", err)
		}
		if mode := fileInfo.Mode().Perm(); mode != 0o600 {
			t.Errorf("file perm = %o, want 600", mode)
		}
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.BirdNETURL != want.BirdNETURL ||
		got.ClipsURL != want.ClipsURL ||
		got.Username != want.Username ||
		got.Password != want.Password ||
		got.AuthToken != want.AuthToken ||
		got.RequestTimeoutSeconds != want.RequestTimeoutSeconds ||
		got.UIPort != want.UIPort {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
	if got.AutoUpdateCheck == nil || *got.AutoUpdateCheck != false {
		t.Fatalf("AutoUpdateCheck = %v, want false", got.AutoUpdateCheck)
	}
}

func TestSaveNilConfigErrors(t *testing.T) {
	if err := Save(nil); err == nil {
		t.Fatal("Save(nil) expected error, got nil")
	}
}

func TestLoadInvalidJSONErrors(t *testing.T) {
	clearConfigEnv(t)
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o600); err != nil {
		t.Fatalf("write bad json: %v", err)
	}
	t.Setenv(EnvConfigPath, path)

	if _, err := Load(); err == nil {
		t.Fatal("Load() expected error for invalid JSON, got nil")
	}
}

func TestResolvePrecedence(t *testing.T) {
	clearConfigEnv(t)
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv(EnvConfigPath, path)

	saved := &Config{
		BirdNETURL:            "http://from-file:8080",
		ClipsURL:              "http://from-file:8091",
		Username:              "file-user",
		Password:              "file-pass",
		AuthToken:             "file-token",
		RequestTimeoutSeconds: 10,
		AutoUpdateCheck:       BoolPtr(false),
		UIPort:                8888,
	}
	if err := Save(saved); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	// File over defaults.
	r1 := Resolve(Overrides{})
	if r1.BirdNETURL != "http://from-file:8080" || r1.RequestTimeoutSeconds != 10 || r1.IsAutoUpdateCheckEnabled() || r1.UIPort != 8888 {
		t.Fatalf("file precedence failed: %+v", r1)
	}

	// Env over file.
	t.Setenv(EnvBirdNETBaseURL, "http://from-env:8080")
	t.Setenv(EnvClipsBaseURL, "http://from-env:8091")
	t.Setenv(EnvUsername, "env-user")
	t.Setenv(EnvPassword, "env-pass")
	t.Setenv(EnvAuthToken, "env-token")
	t.Setenv(EnvRequestTimeoutSeconds, "20")

	r2 := Resolve(Overrides{})
	if r2.BirdNETURL != "http://from-env:8080" ||
		r2.ClipsURL != "http://from-env:8091" ||
		r2.Username != "env-user" ||
		r2.Password != "env-pass" ||
		r2.AuthToken != "env-token" ||
		r2.RequestTimeoutSeconds != 20 {
		t.Fatalf("env precedence failed: %+v", r2)
	}

	// Invalid env timeout ignored.
	t.Setenv(EnvRequestTimeoutSeconds, "not-a-number")
	rInvalid := Resolve(Overrides{})
	if rInvalid.RequestTimeoutSeconds != 10 {
		t.Errorf("invalid env timeout should fall back to file (10), got %d", rInvalid.RequestTimeoutSeconds)
	}

	// Explicit overrides over env and file.
	r3 := Resolve(Overrides{
		BirdNETURL:            "http://from-flag:8080",
		ClipsURL:              "http://from-flag:8091",
		Username:              "flag-user",
		Password:              "flag-pass",
		AuthToken:             "flag-token",
		RequestTimeoutSeconds: 30,
		AutoUpdateCheck:       BoolPtr(true),
		UIPort:                9999,
	})
	if r3.BirdNETURL != "http://from-flag:8080" ||
		r3.ClipsURL != "http://from-flag:8091" ||
		r3.Username != "flag-user" ||
		r3.Password != "flag-pass" ||
		r3.AuthToken != "flag-token" ||
		r3.RequestTimeoutSeconds != 30 ||
		!r3.IsAutoUpdateCheckEnabled() ||
		r3.UIPort != 9999 {
		t.Fatalf("override precedence failed: %+v", r3)
	}
}
