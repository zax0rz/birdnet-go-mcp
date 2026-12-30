package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// DetectionAudioURL uses the station API without exposing URL credentials.
func (c *BirdNETClient) DetectionAudioURL(id int) (string, error) {
	if id <= 0 {
		return "", fmt.Errorf("detection_id must be positive")
	}
	u, err := url.Parse(c.baseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid station URL")
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.JoinPath("api/v2/audio", strconv.Itoa(id)).String(), nil
}

// DownloadDetectionAudio reuses the station timeout, authentication and redirect policy.
func (c *BirdNETClient) DownloadDetectionAudio(ctx context.Context, id int) ([]byte, error) {
	const maxBytes = 4 << 20
	endpoint, err := c.DetectionAudioURL(id)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	c.applyAuth(req)
	req.Header.Set("Accept", "audio/wav, audio/x-wav, application/octet-stream")
	req.Header.Set("User-Agent", "birdnet-go-mcp/1.0")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("audio endpoint returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("station audio exceeds 4 MiB")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxBytes {
		return nil, fmt.Errorf("station audio exceeds 4 MiB")
	}
	if len(b) < 44 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, fmt.Errorf("expected a WAV recording")
	}
	return b, nil
}
