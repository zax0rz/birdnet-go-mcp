package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

const (
	// RepoSlug is the canonical GitHub repository slug for releases.
	RepoSlug = "zax0rz/birdnet-go-mcp"
	// ChecksumFileName matches the checksum asset emitted by GoReleaser.
	ChecksumFileName = "checksums.txt"
	// EnvNoUpdateCheck disables background update checks when set to "1".
	EnvNoUpdateCheck = "BIRDNET_NO_UPDATE_CHECK"
	// CacheDirName is the cache directory name under os.UserCacheDir().
	CacheDirName = "birdnet-go-mcp"
	// CacheFileName is the cached update-check result filename.
	CacheFileName = "update-check.json"
	// CacheTTL is how long background update-check results are cached.
	CacheTTL = 24 * time.Hour

	backgroundCheckTimeout = 2 * time.Second
)

// archiveAssetFilter disambiguates GoReleaser tar.gz/zip archives from raw binary assets.
var (
	archiveAssetFilter = []string{`^birdnet-mcp-.*\.(tar\.gz|zip)$`}
	applyMu            sync.Mutex
)

func sanitizeReleaseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	return u.String()
}

// InstallMethod identifies how the current binary was installed.
type InstallMethod string

const (
	InstallHomebrew  InstallMethod = "homebrew"
	InstallNPX       InstallMethod = "npx"
	InstallDocker    InstallMethod = "docker"
	InstallGoInstall InstallMethod = "go-install"
	InstallBinary    InstallMethod = "binary"
)

// IsManaged returns true when the installation is managed by an external tool
// and should not be overwritten by self-update.
func (m InstallMethod) IsManaged() bool {
	switch m {
	case InstallHomebrew, InstallNPX, InstallDocker, InstallGoInstall:
		return true
	default:
		return false
	}
}

// UpgradeCommand returns the recommended upgrade command for managed installs,
// or an empty string for standalone binaries.
func (m InstallMethod) UpgradeCommand() string {
	switch m {
	case InstallHomebrew:
		return "brew upgrade birdnet-go-mcp"
	case InstallNPX:
		return "npx -y birdnet-go-mcp@latest"
	case InstallDocker:
		return "docker pull ghcr.io/zax0rz/birdnet-go-mcp:latest"
	case InstallGoInstall:
		return "go install github.com/zax0rz/birdnet-go-mcp/cmd/birdnet-mcp@latest"
	default:
		return ""
	}
}

// CheckResult describes the outcome of checking for a newer release.
type CheckResult struct {
	CurrentVersion  string        `json:"current_version"`
	LatestVersion   string        `json:"latest_version"`
	UpdateAvailable bool          `json:"update_available"`
	ReleaseURL      string        `json:"release_url,omitempty"`
	ReleaseNotes    string        `json:"release_notes,omitempty"`
	InstallMethod   InstallMethod `json:"install_method"`
	UpgradeCommand  string        `json:"upgrade_command,omitempty"`
}

// ApplyResult describes the outcome of applying a self-update.
type ApplyResult struct {
	CurrentVersion string        `json:"current_version"`
	UpdatedVersion string        `json:"updated_version"`
	Updated        bool          `json:"updated"`
	ExecPath       string        `json:"exec_path,omitempty"`
	ReleaseURL     string        `json:"release_url,omitempty"`
	ReleaseNotes   string        `json:"release_notes,omitempty"`
	InstallMethod  InstallMethod `json:"install_method"`
	UpgradeCommand string        `json:"upgrade_command,omitempty"`
}

type cacheEntry struct {
	CheckedAt       time.Time `json:"checked_at"`
	LatestVersion   string    `json:"latest_version,omitempty"`
	UpdateAvailable bool      `json:"update_available"`
	ReleaseURL      string    `json:"release_url,omitempty"`
}

type deps struct {
	source     func() (selfupdate.Source, error)
	execPath   func() (string, error)
	goos       string
	goarch     string
	inDocker   func() bool
	codesign   func(exePath string) error
	cachePath  func() (string, error)
	now        func() time.Time
	checkFn    func(ctx context.Context, currentVersion string) (*CheckResult, error)
	repoSlug   string
	assetRegex []string
}

func defaultDeps() deps {
	return deps{
		source: func() (selfupdate.Source, error) {
			return selfupdate.NewGitHubSource(selfupdate.GitHubConfig{})
		},
		execPath:   selfupdate.ExecutablePath,
		goos:       runtime.GOOS,
		goarch:     runtime.GOARCH,
		inDocker:   runningInDocker,
		codesign:   defaultCodesign,
		cachePath:  defaultCachePath,
		now:        time.Now,
		repoSlug:   RepoSlug,
		assetRegex: archiveAssetFilter,
	}
}

func runningInDocker() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	data, err := os.ReadFile("/proc/1/cgroup")
	if err == nil {
		s := strings.ToLower(string(data))
		if strings.Contains(s, "docker") || strings.Contains(s, "containerd") || strings.Contains(s, "kubepods") {
			return true
		}
	}
	return false
}

func defaultCodesign(exePath string) error {
	cmd := exec.Command("codesign", "-s", "-", "--force", exePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("codesign %s: %w: %s", exePath, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func defaultCachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache dir: %w", err)
	}
	return filepath.Join(dir, CacheDirName, CacheFileName), nil
}

// DetectInstallMethod classifies how execPath was installed.
func DetectInstallMethod(execPath string) InstallMethod {
	return detectInstallMethod(execPath, runningInDocker())
}

func detectInstallMethod(execPath string, inDocker bool) InstallMethod {
	norm := strings.ToLower(filepath.ToSlash(strings.TrimSpace(execPath)))

	// Check explicit path indicators before environment fallbacks.
	if isHomebrewPath(norm) {
		return InstallHomebrew
	}
	if isNPXPath(norm) {
		return InstallNPX
	}
	if isGoInstallPath(norm) {
		return InstallGoInstall
	}
	if inDocker {
		return InstallDocker
	}
	return InstallBinary
}

func isHomebrewPath(norm string) bool {
	return strings.Contains(norm, "/cellar/") ||
		strings.Contains(norm, "/opt/homebrew/") ||
		strings.Contains(norm, "/home/linuxbrew/") ||
		strings.Contains(norm, "/linuxbrew/")
}

func isNPXPath(norm string) bool {
	return strings.Contains(norm, "/_npx/") ||
		strings.Contains(norm, "/node_modules/") ||
		strings.Contains(norm, "/.npm/") ||
		strings.Contains(norm, "/npm-cache/") ||
		strings.Contains(norm, "/birdnet-go-mcp/v")
}

func isGoInstallPath(norm string) bool {
	if strings.Contains(norm, "/go/bin/") {
		return true
	}
	if gobin := strings.ToLower(filepath.ToSlash(strings.TrimSpace(os.Getenv("GOBIN")))); gobin != "" {
		gobin = strings.TrimSuffix(gobin, "/") + "/"
		if strings.HasPrefix(norm, gobin) {
			return true
		}
	}
	if gopath := strings.ToLower(filepath.ToSlash(strings.TrimSpace(os.Getenv("GOPATH")))); gopath != "" {
		gbin := strings.TrimSuffix(gopath, "/") + "/bin/"
		if strings.HasPrefix(norm, gbin) {
			return true
		}
	}
	return false
}

func (d deps) newUpdater() (*selfupdate.Updater, error) {
	src, err := d.source()
	if err != nil {
		return nil, fmt.Errorf("create release source: %w", err)
	}
	cfg := selfupdate.Config{
		Source:    src,
		Validator: &selfupdate.ChecksumValidator{UniqueFilename: ChecksumFileName},
		Filters:   d.assetRegex,
		OS:        d.goos,
		Arch:      d.goarch,
	}
	up, err := selfupdate.NewUpdater(cfg)
	if err != nil {
		return nil, fmt.Errorf("create updater: %w", err)
	}
	return up, nil
}

// Check queries GitHub Releases for zax0rz/birdnet-go-mcp and reports whether
// a newer version than currentVersion is available.
func Check(ctx context.Context, currentVersion string) (*CheckResult, error) {
	return checkWithDeps(ctx, currentVersion, defaultDeps())
}

func checkWithDeps(ctx context.Context, currentVersion string, d deps) (*CheckResult, error) {
	exePath, _ := d.execPath()
	method := detectInstallMethod(exePath, d.inDocker())

	up, err := d.newUpdater()
	if err != nil {
		return nil, err
	}

	rel, found, err := up.DetectLatest(ctx, selfupdate.ParseSlug(d.repoSlug))
	if err != nil {
		return nil, fmt.Errorf("detect latest release: %w", err)
	}

	normCurrent := normalizeVersion(currentVersion)
	result := &CheckResult{
		CurrentVersion: normCurrent,
		InstallMethod:  method,
		UpgradeCommand: method.UpgradeCommand(),
	}
	if !found || rel == nil {
		result.LatestVersion = normCurrent
		return result, nil
	}

	result.LatestVersion = rel.Version()
	result.ReleaseURL = sanitizeReleaseURL(rel.URL)
	result.ReleaseNotes = rel.ReleaseNotes
	result.UpdateAvailable = isNewerVersion(rel.Version(), normCurrent)
	return result, nil
}

// Apply downloads, checksum-verifies, and atomically replaces the running binary
// if a newer release is available. Managed installs (homebrew, npx, docker,
// go-install) are never overwritten and return an error containing the upgrade command.
func Apply(ctx context.Context, currentVersion string) (*ApplyResult, error) {
	return applyWithDeps(ctx, currentVersion, defaultDeps())
}

func applyWithDeps(ctx context.Context, currentVersion string, d deps) (*ApplyResult, error) {
	if !applyMu.TryLock() {
		return nil, fmt.Errorf("another update is already in progress")
	}
	defer applyMu.Unlock()

	exePath, err := d.execPath()
	if err != nil {
		return nil, fmt.Errorf("resolve executable path: %w", err)
	}

	method := detectInstallMethod(exePath, d.inDocker())
	if method.IsManaged() {
		return nil, fmt.Errorf(
			"self-update is disabled for %s installs; upgrade with: %s",
			method, method.UpgradeCommand(),
		)
	}

	up, err := d.newUpdater()
	if err != nil {
		return nil, err
	}

	rel, found, err := up.DetectLatest(ctx, selfupdate.ParseSlug(d.repoSlug))
	if err != nil {
		return nil, fmt.Errorf("detect latest release: %w", err)
	}

	normCurrent := normalizeVersion(currentVersion)
	res := &ApplyResult{
		CurrentVersion: normCurrent,
		ExecPath:       exePath,
		InstallMethod:  method,
		UpgradeCommand: method.UpgradeCommand(),
	}
	if !found || rel == nil {
		res.UpdatedVersion = normCurrent
		return res, nil
	}

	res.UpdatedVersion = rel.Version()
	res.ReleaseURL = sanitizeReleaseURL(rel.URL)
	res.ReleaseNotes = rel.ReleaseNotes

	if !isNewerVersion(rel.Version(), normCurrent) {
		return res, nil
	}

	if err := up.UpdateTo(ctx, rel, exePath); err != nil {
		return nil, fmt.Errorf("apply update to %s: %w", rel.Version(), err)
	}

	if d.goos == "darwin" {
		if err := d.codesign(exePath); err != nil {
			return nil, fmt.Errorf("ad-hoc sign updated binary: %w", err)
		}
	}

	res.Updated = true
	return res, nil
}

// CheckCached performs a cached (24h TTL) update check and returns structured
// version and upgrade information. It honors BIRDNET_NO_UPDATE_CHECK=1 and
// degrades gracefully to local version and install metadata on network errors.
func CheckCached(ctx context.Context, currentVersion string) *CheckResult {
	return checkCachedWithDeps(ctx, currentVersion, defaultDeps())
}

func checkCachedWithDeps(ctx context.Context, currentVersion string, d deps) *CheckResult {
	normCurrent := normalizeVersion(currentVersion)

	var exePath string
	if d.execPath != nil {
		exePath, _ = d.execPath()
	}
	inDocker := false
	if d.inDocker != nil {
		inDocker = d.inDocker()
	}
	method := detectInstallMethod(exePath, inDocker)

	base := &CheckResult{
		CurrentVersion: normCurrent,
		InstallMethod:  method,
		UpgradeCommand: method.UpgradeCommand(),
	}

	if strings.TrimSpace(os.Getenv(EnvNoUpdateCheck)) == "1" {
		return base
	}

	now := time.Now()
	if d.now != nil {
		now = d.now()
	}

	var cachePath string
	if d.cachePath != nil {
		if p, err := d.cachePath(); err == nil {
			cachePath = p
			if entry, ok := readCache(cachePath); ok && now.Sub(entry.CheckedAt) < CacheTTL {
				base.LatestVersion = entry.LatestVersion
				base.ReleaseURL = entry.ReleaseURL
				base.UpdateAvailable = entry.UpdateAvailable && isNewerVersion(entry.LatestVersion, normCurrent)
				return base
			}
		}
	}

	checkCtx, cancel := context.WithTimeout(ctx, backgroundCheckTimeout)
	defer cancel()

	var (
		result *CheckResult
		err    error
	)
	if d.checkFn != nil {
		result, err = d.checkFn(checkCtx, normCurrent)
	} else {
		result, err = checkWithDeps(checkCtx, normCurrent, d)
	}

	entry := cacheEntry{CheckedAt: now}
	if err == nil && result != nil {
		entry.LatestVersion = result.LatestVersion
		entry.UpdateAvailable = result.UpdateAvailable
		entry.ReleaseURL = result.ReleaseURL
	}
	if cachePath != "" {
		_ = writeCache(cachePath, entry)
	}

	if err != nil || result == nil {
		return base
	}
	if result.InstallMethod == "" {
		result.InstallMethod = method
	}
	if result.UpgradeCommand == "" {
		result.UpgradeCommand = result.InstallMethod.UpgradeCommand()
	}
	return result
}

// MaybeCheckBackground performs a cached (24h TTL) update check for interactive
// CLI runs and returns a concise single-line notice if a newer version exists.
// It honors BIRDNET_NO_UPDATE_CHECK=1 and never writes to stdout or stderr.
func MaybeCheckBackground(ctx context.Context, currentVersion string) string {
	return maybeCheckBackgroundWithDeps(ctx, currentVersion, defaultDeps())
}

func maybeCheckBackgroundWithDeps(ctx context.Context, currentVersion string, d deps) string {
	res := checkCachedWithDeps(ctx, currentVersion, d)
	if res == nil || !res.UpdateAvailable {
		return ""
	}
	return formatNotice(res.CurrentVersion, res.LatestVersion, res.InstallMethod)
}

func formatNotice(current, latest string, method InstallMethod) string {
	cmd := "birdnet-mcp update"
	if upCmd := method.UpgradeCommand(); upCmd != "" {
		cmd = upCmd
	}
	return fmt.Sprintf("Update available: v%s -> v%s (run '%s' to upgrade)", normalizeVersion(current), normalizeVersion(latest), cmd)
}

func readCache(path string) (cacheEntry, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheEntry{}, false
	}
	var entry cacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return cacheEntry{}, false
	}
	if entry.CheckedAt.IsZero() {
		return cacheEntry{}, false
	}
	return entry, true
}

func writeCache(path string, entry cacheEntry) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(&entry)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".update-check-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

// isNewerVersion compares candidate against current as semver (major.minor.patch[-pre]).
func isNewerVersion(candidate, current string) bool {
	cMajor, cMinor, cPatch, cPre, cOK := parseSemver(candidate)
	if !cOK {
		return false
	}
	curMajor, curMinor, curPatch, curPre, curOK := parseSemver(current)
	if !curOK {
		return false
	}
	if cMajor != curMajor {
		return cMajor > curMajor
	}
	if cMinor != curMinor {
		return cMinor > curMinor
	}
	if cPatch != curPatch {
		return cPatch > curPatch
	}
	if cPre == curPre {
		return false
	}
	if cPre == "" {
		return true
	}
	if curPre == "" {
		return false
	}
	return cPre > curPre
}

func parseSemver(v string) (major, minor, patch int, pre string, ok bool) {
	v = normalizeVersion(v)
	if v == "" {
		return 0, 0, 0, "", false
	}
	if idx := strings.IndexByte(v, '+'); idx >= 0 {
		v = v[:idx]
	}
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		pre = v[idx+1:]
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, "", false
	}
	var err error
	if major, err = strconv.Atoi(parts[0]); err != nil || major < 0 {
		return 0, 0, 0, "", false
	}
	if minor, err = strconv.Atoi(parts[1]); err != nil || minor < 0 {
		return 0, 0, 0, "", false
	}
	if len(parts) == 3 {
		if patch, err = strconv.Atoi(parts[2]); err != nil || patch < 0 {
			return 0, 0, 0, "", false
		}
	}
	return major, minor, patch, pre, true
}
