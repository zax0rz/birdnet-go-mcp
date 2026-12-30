package client

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type detectionTransport func(*http.Request) (*http.Response, error)

func (f detectionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDetectionAudio(t *testing.T) {
	c := NewClient("https://station.example/prefix/", "https://clips.example", time.Second)
	c.SetToken("test-token")
	if _, err := c.DetectionAudioURL(0); err == nil {
		t.Fatal("zero ID accepted")
	}
	c.baseURL = "https://user:pass@station.example/prefix?key=private#fragment"
	const want = "https://station.example/prefix/api/v2/audio/42"
	if got, err := c.DetectionAudioURL(42); err != nil || got != want {
		t.Fatalf("URL %q, err %v", got, err)
	}
	wav := []byte("RIFF\x24\x9f\x24\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\xbb\x00\x00\x00\x77\x01\x00\x02\x00\x10\x00data\x00\x9f\x24\x00")
	wav = append(wav, make([]byte, 2400000)...)
	for _, tc := range []struct {
		name   string
		status int
		body   []byte
		ok     bool
	}{
		{"25 seconds", 200, wav, true},
		{"login page", 200, []byte(strings.Repeat("<html>", 20)), false},
		{"missing", 404, wav, false}, {"partial", 206, wav, false},
		{"short", 200, wav[:12], false},
		{"oversize", 200, append(bytes.Clone(wav), make([]byte, 2<<20)...), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.httpClient.Transport = detectionTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.String() != want || r.Header.Get("Authorization") != "Bearer test-token" {
					t.Fatal("incorrect station request")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(bytes.NewReader(tc.body)), ContentLength: -1}, nil
			})
			got, err := c.DownloadDetectionAudio(context.Background(), 42)
			if (err == nil) != tc.ok || (tc.ok && !bytes.Equal(got, tc.body)) {
				t.Fatalf("bytes=%d err=%v", len(got), err)
			}
		})
	}
}
