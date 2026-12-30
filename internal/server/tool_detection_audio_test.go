package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zax0rz/birdnet-go-mcp/internal/client"
)

func TestDetectionAudioTools(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	wav := []byte("RIFF&\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\xbb\x00\x00\x00\x77\x01\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00")
	station := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v2/audio/42" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wav)
	}))
	defer station.Close()
	api := client.NewClient(station.URL, "https://clips.invalid", time.Second)
	impl := &mcp.Implementation{Name: "audio-test", Version: "1"}
	srv := mcp.NewServer(impl, nil)
	RegisterTools(srv, api)
	a, b := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	session, err := mcp.NewClient(impl, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	args := map[string]any{"detection_id": 42}
	link := call("get_audio_clip", args)
	if link.IsError || len(link.Content) != 1 {
		t.Fatalf("link: %v", link)
	}
	text, ok := link.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, station.URL+"/api/v2/audio/42") {
		t.Fatalf("unexpected link: %v", link.Content)
	}
	res := call("get_audio_clip_base64", args)
	if res.IsError || len(res.Content) != 1 {
		t.Fatalf("audio: %v", res)
	}
	audio, ok := res.Content[0].(*mcp.AudioContent)
	if !ok || audio.MIMEType != "audio/wav" || !bytes.Equal(audio.Data, wav) {
		t.Fatal("expected original WAV as MCP audio")
	}
	for _, name := range []string{"get_audio_clip", "get_audio_clip_base64"} {
		for _, bad := range []map[string]any{{}, {"detection_id": 0}, {"detection_id": 42, "clip_name": "a.wav"}, {"detection_id": 42, "detection_date": "2026-01-01"}} {
			if !call(name, bad).IsError {
				t.Errorf("%s accepted %v", name, bad)
			}
		}
	}
}
