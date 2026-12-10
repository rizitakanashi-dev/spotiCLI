package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/downloader"
	"github.com/rizi/spoticli/internal/models"
	"github.com/rizi/spoticli/internal/spotify"
	"github.com/rizi/spoticli/internal/storage"
)

func TestSpotifyMetadataToPersistedAudio(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	tone := filepath.Join(dir, "owned.wav")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=660:duration=0.2", tone).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/albums/album":
			fmt.Fprint(w, `{"id":"album","name":"Generated fixtures","total_tracks":2,"artists":[{"name":"SpotiCLI Tests"}]}`)
		case "/albums/album/tracks":
			fmt.Fprint(w, `{"items":[{"id":"owned","name":"Generated tone","duration_ms":200,"artists":[{"name":"SpotiCLI Tests"}]},{"id":"absent","name":"Unavailable fixture","duration_ms":200,"artists":[{"name":"SpotiCLI Tests"}]}],"next":null}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	store, err := storage.Open(filepath.Join(dir, "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	client := spotify.NewClient(server.Client(), spotify.StaticToken("fixture-token"), store, "ID")
	client.BaseURL = server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resource, err := client.Resolve(ctx, models.ResourceRef{Kind: "album", ID: "album"}, "all")
	if err != nil {
		t.Fatal(err)
	}
	source := &audio.Manifest{Entries: []audio.ManifestEntry{{SpotifyID: "owned", Path: tone, License: "CC0-1.0", Attribution: "Generated sine wave", DownloadAllowed: true}}}
	q, err := downloader.NewQueue(store, &downloader.Manager{Source: source, Converter: audio.FFmpeg{}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	options := audio.ConversionOptions{Format: audio.FormatM4A, Codec: "aac", Quality: "high", Bitrate: 192}
	if err = q.Add(downloader.NewBatch(resource, resource.Tracks, filepath.Join(dir, "output"), options, false)); err != nil {
		t.Fatal(err)
	}
	q.Start(ctx)
	for !q.Idle() {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	items := q.Snapshot()
	if items[0].Status != downloader.Completed || items[1].Status != downloader.Unavailable {
		t.Fatalf("wrong states: %+v", items)
	}
	if err = audio.ValidateOutput(ctx, items[0].Output, options); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(items[0].Output + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var provenance struct {
		Source audio.AudioCandidate `json:"source"`
	}
	if err = json.Unmarshal(b, &provenance); err != nil {
		t.Fatal(err)
	}
	if provenance.Source.Provider != "manifest" || provenance.Source.License != "CC0-1.0" {
		t.Fatal("missing source attribution")
	}
	q.Close()
	recovered, err := downloader.NewQueue(store, &downloader.Manager{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot()[0].Output != items[0].Output {
		t.Fatal("output path not persisted")
	}
}
