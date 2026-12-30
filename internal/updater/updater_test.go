package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

type fakeAsset struct {
	id   int64
	name string
	data []byte
	url  string
}

func (a fakeAsset) GetID() int64                  { return a.id }
func (a fakeAsset) GetName() string               { return a.name }
func (a fakeAsset) GetSize() int                  { return len(a.data) }
func (a fakeAsset) GetBrowserDownloadURL() string { return a.url }

type fakeRelease struct {
	id     int64
	tag    string
	notes  string
	name   string
	url    string
	assets []selfupdate.SourceAsset
}

func (r fakeRelease) GetID() int64                    { return r.id }
func (r fakeRelease) GetTagName() string              { return r.tag }
func (r fakeRelease) GetDraft() bool                  { return false }
func (r fakeRelease) GetPrerelease() bool             { return false }
func (r fakeRelease) GetPublishedAt() time.Time       { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
func (r fakeRelease) GetReleaseNotes() string         { return r.notes }
func (r fakeRelease) GetName() string                 { return r.name }
func (r fakeRelease) GetURL() string                  { return r.url }
func (r fakeRelease) GetAssets() []selfupdate.SourceAsset { return r.assets }

type fakeSource struct {
	releases []selfupdate.SourceRelease
	assets   map[int64][]byte
	listErr  error
}

func (s *fakeSource) ListReleases(_ context.Context, _ selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.releases, nil
}

func (s *fakeSource) DownloadReleaseAsset(_ context.Context, _ *selfupdate.Release, assetID int64) (io.ReadCloser, error) {
	data, ok := s.assets[assetID]
	if !ok {
		return nil, fmt.Errorf("asset %d not found", assetID)
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func makeTarGz(t *testing.T, binName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{
		Name: binName,
		Mode: 0o755,
		Size: int64(len(content)),
	}); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatalf("write tar body: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

func makeFakeReleaseSource(t *testing.T, version string, binBytes []byte, checksumOverride string) *fakeSource {
	t.Helper()
	archiveName := fmt.Sprintf("birdnet-mcp-%s-linux-amd64.tar.gz", version)
	archiveBytes := makeTarGz(t, "birdnet-mcp", binBytes)
	rawBytes := append([]byte(nil), binBytes...)

	sum := sha256.Sum256(archiveBytes)
	checksumLine := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)
	if checksumOverride != "" {
		checksumLine = checksumOverride
	}

	assets := map[int64][]byte{
		1: archiveBytes,
		2: rawBytes,
		3: []byte(checksumLine),
	}

	rel := fakeRelease{
		id:    100,
		tag:   "v" + version,
		name:  "v" + version,
		notes: "Bug fixes and faster bird detection",
		url:   "https://github.com/zax0rz/birdnet-go-mcp/releases/tag/v" + version,
		assets: []selfupdate.SourceAsset{
			fakeAsset{id: 1, name: archiveName, data: archiveBytes, url: "https://example.invalid/" + archiveName},
			fakeAsset{id: 2, name: "birdnet-mcp-linux-amd64", data: rawBytes, url: "https://example.invalid/raw"},
			fakeAsset{id: 3, name: "checksums.txt", data: []byte(checksumLine), url: "https://example.invalid/checksums.txt"},
		},
	}

	return &fakeSource{
		releases: []selfupdate.SourceRelease{rel},
		assets:   assets,
	}
}

func TestDetectInstallMethod(t *testing.T) {
	cases := []struct {
		name     string
		path     string
		inDocker bool
		want     InstallMethod
		managed  bool
	}{
		{"homebrew opt", "/opt/homebrew/Cellar/birdnet-go-mcp/1.0.0/bin/birdnet-mcp", false, InstallHomebrew, true},
		{"homebrew linux", "/home/linuxbrew/.linuxbrew/bin/birdnet-mcp", false, InstallHomebrew, true},
		{"npx cache", "/home/user/.npm/_npx/1234/node_modules/.bin/birdnet-mcp", false, InstallNPX, true},
		{"npx runner cache", "/home/user/.cache/birdnet-go-mcp/v1.0.0/birdnet-mcp-linux-amd64", false, InstallNPX, true},
		{"go install", "/home/user/go/bin/birdnet-mcp", false, InstallGoInstall, true},
		{"docker container", "/usr/local/bin/birdnet-mcp", true, InstallDocker, true},
		{"standalone binary", "/usr/local/bin/birdnet-mcp", false, InstallBinary, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := detectInstallMethod(tc.path, tc.inDocker)
			if got != tc.want {
				t.Errorf("detectInstallMethod(%q, %v) = %q, want %q", tc.path, tc.inDocker, got, tc.want)
			}
			if got.IsManaged() != tc.managed {
				t.Errorf("%q.IsManaged() = %v, want %v", got, got.IsManaged(), tc.managed)
			}
			if tc.managed && got.UpgradeCommand() == "" {
				t.Errorf("%q.UpgradeCommand() must be non-empty for managed install", got)
			}
			if !tc.managed && got.UpgradeCommand() != "" {
				t.Errorf("%q.UpgradeCommand() = %q, want empty for binary", got, got.UpgradeCommand())
			}
		})
	}
}

func TestCheckWithFakeSource(t *testing.T) {
	src := makeFakeReleaseSource(t, "1.2.0", []byte("new-binary"), "")
	d := defaultDeps()
	d.source = func() (selfupdate.Source, error) { return src, nil }
	d.execPath = func() (string, error) { return "/usr/local/bin/birdnet-mcp", nil }
	d.goos = "linux"
	d.goarch = "amd64"
	d.inDocker = func() bool { return false }

	res, err := checkWithDeps(context.Background(), "1.0.0", d)
	if err != nil {
		t.Fatalf("checkWithDeps() error = %v", err)
	}
	if !res.UpdateAvailable {
		t.Fatalf("UpdateAvailable = false, want true")
	}
	if res.LatestVersion != "1.2.0" {
		t.Errorf("LatestVersion = %q, want 1.2.0", res.LatestVersion)
	}
	if res.CurrentVersion != "1.0.0" {
		t.Errorf("CurrentVersion = %q, want 1.0.0", res.CurrentVersion)
	}
	if res.InstallMethod != InstallBinary {
		t.Errorf("InstallMethod = %q, want binary", res.InstallMethod)
	}
	if res.ReleaseURL == "" || res.ReleaseNotes == "" {
		t.Errorf("expected release URL and notes to be populated: %+v", res)
	}

	// Up-to-date case.
	resSame, err := checkWithDeps(context.Background(), "v1.2.0", d)
	if err != nil {
		t.Fatalf("checkWithDeps(same) error = %v", err)
	}
	if resSame.UpdateAvailable {
		t.Errorf("UpdateAvailable = true for equal version, want false")
	}
}

func TestApplyRefusesManagedInstalls(t *testing.T) {
	d := defaultDeps()
	d.execPath = func() (string, error) { return "/opt/homebrew/Cellar/birdnet-go-mcp/1.0.0/bin/birdnet-mcp", nil }
	d.inDocker = func() bool { return false }

	_, err := applyWithDeps(context.Background(), "1.0.0", d)
	if err == nil {
		t.Fatal("expected error for homebrew install, got nil")
	}
	if !strings.Contains(err.Error(), "brew upgrade birdnet-go-mcp") {
		t.Errorf("error %q should include brew upgrade command", err.Error())
	}
}

func TestApplyUpdatesBinaryAndValidatesChecksum(t *testing.T) {
	exePath := filepath.Join(t.TempDir(), "birdnet-mcp")
	if err := os.WriteFile(exePath, []byte("old-binary"), 0o755); err != nil {
		t.Fatalf("write old binary: %v", err)
	}

	wantBin := []byte("new-binary-v1.5.0")
	src := makeFakeReleaseSource(t, "1.5.0", wantBin, "")
	d := defaultDeps()
	d.source = func() (selfupdate.Source, error) { return src, nil }
	d.execPath = func() (string, error) { return exePath, nil }
	d.goos = "linux"
	d.goarch = "amd64"
	d.inDocker = func() bool { return false }

	res, err := applyWithDeps(context.Background(), "1.0.0", d)
	if err != nil {
		t.Fatalf("applyWithDeps() error = %v", err)
	}
	if !res.Updated || res.UpdatedVersion != "1.5.0" {
		t.Fatalf("unexpected ApplyResult: %+v", res)
	}
	gotBin, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("read updated binary: %v", err)
	}
	if !bytes.Equal(gotBin, wantBin) {
		t.Fatalf("updated binary = %q, want %q", gotBin, wantBin)
	}

	// Verify darwin triggers ad-hoc codesign.
	exeDarwin := filepath.Join(t.TempDir(), "birdnet-mcp")
	if err := os.WriteFile(exeDarwin, []byte("old"), 0o755); err != nil {
		t.Fatalf("write darwin binary: %v", err)
	}
	signedPath := ""
	dDarwin := d
	dDarwin.execPath = func() (string, error) { return exeDarwin, nil }
	dDarwin.goos = "darwin"
	dDarwin.codesign = func(p string) error {
		signedPath = p
		return nil
	}
	if _, err := applyWithDeps(context.Background(), "1.0.0", dDarwin); err != nil {
		t.Fatalf("applyWithDeps(darwin) error = %v", err)
	}
	if signedPath != exeDarwin {
		t.Errorf("codesign called with %q, want %q", signedPath, exeDarwin)
	}

	// Verify bad checksum fails and preserves original binary.
	exeBad := filepath.Join(t.TempDir(), "birdnet-mcp")
	if err := os.WriteFile(exeBad, []byte("original"), 0o755); err != nil {
		t.Fatalf("write exeBad: %v", err)
	}
	badSrc := makeFakeReleaseSource(t, "2.0.0", []byte("tampered"), strings.Repeat("0", 64)+"  birdnet-mcp-2.0.0-linux-amd64.tar.gz\n")
	dBad := d
	dBad.source = func() (selfupdate.Source, error) { return badSrc, nil }
	dBad.execPath = func() (string, error) { return exeBad, nil }
	if _, err := applyWithDeps(context.Background(), "1.0.0", dBad); err == nil {
		t.Fatal("expected checksum mismatch error, got nil")
	}
	stillOrig, _ := os.ReadFile(exeBad)
	if string(stillOrig) != "original" {
		t.Fatalf("binary was modified on checksum failure: %q", stillOrig)
	}
}

func TestMaybeCheckBackgroundCachingAndOptOut(t *testing.T) {
	cacheFile := filepath.Join(t.TempDir(), "update-check.json")
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	calls := 0

	d := defaultDeps()
	d.cachePath = func() (string, error) { return cacheFile, nil }
	d.execPath = func() (string, error) { return "/usr/local/bin/birdnet-mcp", nil }
	d.inDocker = func() bool { return false }
	d.now = func() time.Time { return now }
	d.checkFn = func(_ context.Context, cur string) (*CheckResult, error) {
		calls++
		return &CheckResult{
			CurrentVersion:  cur,
			LatestVersion:   "1.3.0",
			UpdateAvailable: true,
			InstallMethod:   InstallBinary,
		}, nil
	}

	// Opt-out via env var.
	t.Setenv(EnvNoUpdateCheck, "1")
	if msg := maybeCheckBackgroundWithDeps(context.Background(), "1.0.0", d); msg != "" {
		t.Fatalf("expected empty notice when opted out, got %q", msg)
	}
	if calls != 0 {
		t.Fatalf("expected 0 check calls when opted out, got %d", calls)
	}

	// First live check populates cache.
	t.Setenv(EnvNoUpdateCheck, "")
	msg1 := maybeCheckBackgroundWithDeps(context.Background(), "1.0.0", d)
	if !strings.Contains(msg1, "1.3.0") || strings.Contains(msg1, "\n") {
		t.Fatalf("unexpected notice: %q", msg1)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	// Second call within 24h hits cache without calling checkFn.
	now = now.Add(12 * time.Hour)
	msg2 := maybeCheckBackgroundWithDeps(context.Background(), "1.0.0", d)
	if msg2 != msg1 {
		t.Fatalf("cached notice = %q, want %q", msg2, msg1)
	}
	if calls != 1 {
		t.Fatalf("expected cached call, got %d calls", calls)
	}

	// After already upgraded to 1.3.0, notice suppresses cleanly.
	if msgUp := maybeCheckBackgroundWithDeps(context.Background(), "1.3.0", d); msgUp != "" {
		t.Fatalf("expected empty notice when up to date, got %q", msgUp)
	}

	// After 24h TTL expires, checkFn runs again; error returns empty cleanly.
	now = now.Add(13 * time.Hour)
	d.checkFn = func(_ context.Context, _ string) (*CheckResult, error) {
		calls++
		return nil, errors.New("offline")
	}
	if msgErr := maybeCheckBackgroundWithDeps(context.Background(), "1.0.0", d); msgErr != "" {
		t.Fatalf("expected empty notice on error, got %q", msgErr)
	}
	if calls != 2 {
		t.Fatalf("expected re-check after TTL, got %d calls", calls)
	}
}

func TestCheckCachedStructuredAndFallback(t *testing.T) {
	cacheFile := filepath.Join(t.TempDir(), "update-check.json")
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	calls := 0

	d := deps{
		execPath:  func() (string, error) { return "/opt/homebrew/Cellar/birdnet-go-mcp/1.2.0/bin/birdnet-mcp", nil },
		inDocker:  func() bool { return false },
		cachePath: func() (string, error) { return cacheFile, nil },
		now:       func() time.Time { return now },
		checkFn: func(_ context.Context, cur string) (*CheckResult, error) {
			calls++
			return &CheckResult{
				CurrentVersion:  cur,
				LatestVersion:   "1.3.0",
				UpdateAvailable: true,
				ReleaseURL:      "https://github.com/zax0rz/birdnet-go-mcp/releases/tag/v1.3.0",
				InstallMethod:   InstallHomebrew,
				UpgradeCommand:  InstallHomebrew.UpgradeCommand(),
			}, nil
		},
	}

	// Opt-out returns local metadata without network call.
	t.Setenv(EnvNoUpdateCheck, "1")
	res := checkCachedWithDeps(context.Background(), "v1.2.0", d)
	if res == nil || res.CurrentVersion != "1.2.0" || res.UpdateAvailable || res.InstallMethod != InstallHomebrew {
		t.Fatalf("unexpected opt-out result: %+v", res)
	}
	if calls != 0 {
		t.Fatalf("calls = %d, want 0", calls)
	}

	// Live check populates cache.
	t.Setenv(EnvNoUpdateCheck, "")
	res = checkCachedWithDeps(context.Background(), "1.2.0", d)
	if !res.UpdateAvailable || res.LatestVersion != "1.3.0" || res.UpgradeCommand != "brew upgrade birdnet-go-mcp" {
		t.Fatalf("unexpected live check result: %+v", res)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	// Cache hit within 24h returns structured fields without calling checkFn.
	now = now.Add(6 * time.Hour)
	res = checkCachedWithDeps(context.Background(), "1.2.0", d)
	if !res.UpdateAvailable || res.LatestVersion != "1.3.0" || res.ReleaseURL == "" || res.UpgradeCommand != "brew upgrade birdnet-go-mcp" {
		t.Fatalf("unexpected cached result: %+v", res)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (cached)", calls)
	}

	// Offline fallback after TTL still returns local version cleanly.
	now = now.Add(24 * time.Hour)
	d.checkFn = func(_ context.Context, _ string) (*CheckResult, error) {
		calls++
		return nil, errors.New("network unreachable")
	}
	res = checkCachedWithDeps(context.Background(), "1.2.0", d)
	if res.UpdateAvailable || res.CurrentVersion != "1.2.0" || res.InstallMethod != InstallHomebrew {
		t.Fatalf("unexpected offline fallback result: %+v", res)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}
