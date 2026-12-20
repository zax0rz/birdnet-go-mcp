package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// AppDirName is the configuration directory name under os.UserConfigDir().
	AppDirName = "birdnet-go-mcp"
	// ConfigFileName is the configuration file name inside AppDirName.
	ConfigFileName = "config.json"

	// DefaultBirdNETURL is the default BirdNET-Go REST API base URL.
	DefaultBirdNETURL = "http://localhost:8080"
	// DefaultClipsURL is the default audio clips server base URL.
	DefaultClipsURL = "http://localhost:8091"
	// DefaultRequestTimeoutSeconds is the default HTTP request timeout in seconds.
	DefaultRequestTimeoutSeconds = 5
	// DefaultAutoUpdateCheck is the default setting for background update checks.
	DefaultAutoUpdateCheck = true
	// DefaultUIPort is the default port for the local setup/config UI.
	DefaultUIPort = 8093

	// EnvConfigPath overrides the config file path (primarily for testing).
	EnvConfigPath = "BIRDNET_CONFIG_PATH"
	// EnvBirdNETBaseURL overrides BirdNETURL.
	EnvBirdNETBaseURL = "BIRDNET_BASE_URL"
	// EnvClipsBaseURL overrides ClipsURL.
	EnvClipsBaseURL = "CLIPS_BASE_URL"
	// EnvUsername overrides Username.
	EnvUsername = "BIRDNET_USERNAME"
	// EnvPassword overrides Password.
	EnvPassword = "BIRDNET_PASSWORD"
	// EnvAuthToken overrides AuthToken.
	EnvAuthToken = "BIRDNET_AUTH_TOKEN"
	// EnvRequestTimeoutSeconds overrides RequestTimeoutSeconds.
	EnvRequestTimeoutSeconds = "REQUEST_TIMEOUT_SECONDS"
)

// Config holds persistent configuration for birdnet-go-mcp.
type Config struct {
	BirdNETURL            string `json:"birdnet_url,omitempty"`
	ClipsURL              string `json:"clips_url,omitempty"`
	Username              string `json:"username,omitempty"`
	Password              string `json:"password,omitempty"`
	AuthToken             string `json:"auth_token,omitempty"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds,omitempty"`
	AutoUpdateCheck       *bool  `json:"auto_update_check,omitempty"`
	UIPort                int    `json:"ui_port,omitempty"`
}

// Overrides carries explicit CLI flag values passed to Resolve.
// Non-empty strings, positive ints, and non-nil *bool values take highest precedence.
type Overrides struct {
	BirdNETURL            string
	ClipsURL              string
	Username              string
	Password              string
	AuthToken             string
	RequestTimeoutSeconds int
	AutoUpdateCheck       *bool
	UIPort                int
}

// BoolPtr returns a pointer to the given bool value.
func BoolPtr(v bool) *bool {
	return &v
}

// Default returns a new Config populated with default values.
func Default() *Config {
	return &Config{
		BirdNETURL:            DefaultBirdNETURL,
		ClipsURL:              DefaultClipsURL,
		RequestTimeoutSeconds: DefaultRequestTimeoutSeconds,
		AutoUpdateCheck:       BoolPtr(DefaultAutoUpdateCheck),
		UIPort:                DefaultUIPort,
	}
}

// IsAutoUpdateCheckEnabled returns whether background update checking is enabled.
func (c *Config) IsAutoUpdateCheckEnabled() bool {
	if c == nil || c.AutoUpdateCheck == nil {
		return DefaultAutoUpdateCheck
	}
	return *c.AutoUpdateCheck
}

// RequestTimeout returns RequestTimeoutSeconds as a time.Duration, falling back
// to DefaultRequestTimeoutSeconds when unset or non-positive.
func (c *Config) RequestTimeout() time.Duration {
	if c == nil || c.RequestTimeoutSeconds <= 0 {
		return time.Duration(DefaultRequestTimeoutSeconds) * time.Second
	}
	return time.Duration(c.RequestTimeoutSeconds) * time.Second
}

// DefaultPath returns the configuration file path.
// It honors the BIRDNET_CONFIG_PATH environment variable when set.
func DefaultPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv(EnvConfigPath)); override != "" {
		return override, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(dir, AppDirName, ConfigFileName), nil
}

// applyDefaults fills any zero/nil fields on cfg with defaults.
func applyDefaults(cfg *Config) {
	if strings.TrimSpace(cfg.BirdNETURL) == "" {
		cfg.BirdNETURL = DefaultBirdNETURL
	}
	if strings.TrimSpace(cfg.ClipsURL) == "" {
		cfg.ClipsURL = DefaultClipsURL
	}
	if cfg.RequestTimeoutSeconds <= 0 {
		cfg.RequestTimeoutSeconds = DefaultRequestTimeoutSeconds
	}
	if cfg.AutoUpdateCheck == nil {
		cfg.AutoUpdateCheck = BoolPtr(DefaultAutoUpdateCheck)
	}
	if cfg.UIPort <= 0 {
		cfg.UIPort = DefaultUIPort
	}
}

// Load reads the configuration from DefaultPath().
// If the file does not exist, it returns Default(), nil.
func Load() (*Config, error) {
	path, err := DefaultPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	applyDefaults(&cfg)
	return &cfg, nil
}

// Save writes cfg to DefaultPath() atomically.
// Parent directories are created with mode 0700 and the config file with mode 0600
// because it may contain authentication credentials.
func Save(cfg *Config) error {
	if cfg == nil {
		return errors.New("config is nil")
	}
	path, err := DefaultPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir %s: %w", dir, err)
	}

	toSave := *cfg
	if cfg.AutoUpdateCheck != nil {
		toSave.AutoUpdateCheck = BoolPtr(*cfg.AutoUpdateCheck)
	}

	data, err := json.MarshalIndent(&toSave, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp config file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp config file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace config %s: %w", path, err)
	}
	cleanup = false
	return nil
}

// Resolve computes the effective configuration using the precedence order:
// explicit CLI flag overrides > environment variables > saved config file > defaults.
func Resolve(overrides Overrides) *Config {
	cfg, err := Load()
	if err != nil || cfg == nil {
		cfg = Default()
	}

	// Environment variables override saved config file.
	if v := strings.TrimSpace(os.Getenv(EnvBirdNETBaseURL)); v != "" {
		cfg.BirdNETURL = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvClipsBaseURL)); v != "" {
		cfg.ClipsURL = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvUsername)); v != "" {
		cfg.Username = v
	}
	if v := os.Getenv(EnvPassword); v != "" {
		cfg.Password = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvAuthToken)); v != "" {
		cfg.AuthToken = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvRequestTimeoutSeconds)); v != "" {
		if secs, parseErr := strconv.Atoi(v); parseErr == nil && secs > 0 {
			cfg.RequestTimeoutSeconds = secs
		}
	}

	// Explicit CLI flag overrides have highest precedence.
	if v := strings.TrimSpace(overrides.BirdNETURL); v != "" {
		cfg.BirdNETURL = v
	}
	if v := strings.TrimSpace(overrides.ClipsURL); v != "" {
		cfg.ClipsURL = v
	}
	if v := strings.TrimSpace(overrides.Username); v != "" {
		cfg.Username = v
	}
	if overrides.Password != "" {
		cfg.Password = overrides.Password
	}
	if v := strings.TrimSpace(overrides.AuthToken); v != "" {
		cfg.AuthToken = v
	}
	if overrides.RequestTimeoutSeconds > 0 {
		cfg.RequestTimeoutSeconds = overrides.RequestTimeoutSeconds
	}
	if overrides.AutoUpdateCheck != nil {
		cfg.AutoUpdateCheck = BoolPtr(*overrides.AutoUpdateCheck)
	}
	if overrides.UIPort > 0 {
		cfg.UIPort = overrides.UIPort
	}

	applyDefaults(cfg)
	return cfg
}
