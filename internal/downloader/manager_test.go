package downloader

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/models"
)

func TestSanitize(t *testing.T) {
	for _, s := range []string{"../../escape", "\x1b[31mHi/There", ".", "", "  song  "} {
		got := Sanitize(s)
		if got == "" || got == "." || got == ".." || filepath.Base(got) != got {
			t.Fatalf("unsafe %q => %q", s, got)
		}
	}
}

func TestSanitizeMultibyteFilename(t *testing.T) {
	if got := Sanitize(strings.Repeat("音", 100)); len(got) > 180 {
		t.Fatalf("filename component too long: %d bytes", len(got))
	}
}
func TestPublishDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")
	out := filepath.Join(dir, "song.mp3")
	os.WriteFile(tmp, []byte("new"), 0600)
	os.WriteFile(out, []byte("original"), 0600)
	if _, err := publish(tmp, out, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if string(b) != "original" {
		t.Fatal("overwrote existing output")
	}
	b, _ = os.ReadFile(filepath.Join(dir, "song (2).mp3"))
	if string(b) != "new" {
		t.Fatal("collision output missing")
	}
}
func TestManagerRealAudio(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "owned.wav")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.2", in).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	source := &audio.Manifest{Entries: []audio.ManifestEntry{{SpotifyID: "a", Path: in, License: "CC0-1.0", DownloadAllowed: true}}}
	m := Manager{Source: source, Converter: audio.FFmpeg{}}
	item := Item{ID: "one", Track: models.Track{ID: "a", Name: "Tone", Artists: []string{"Fixture"}}, Resource: models.ResourceRef{Kind: "track", ID: "a"}, ResourceName: "Tone", Directory: filepath.Join(dir, "library"), Options: audio.ConversionOptions{Format: audio.FormatMP3, Codec: "mp3", Bitrate: 128}}
	path, err := m.Process(context.Background(), item, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := audio.ValidateOutput(context.Background(), path, item.Options); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".json"); err != nil {
		t.Fatal("provenance missing", err)
	}
	item.Track.ID = "missing"
	if _, err := m.Process(context.Background(), item, func(Event) {}); err != audio.ErrUnavailable {
		t.Fatalf("expected unavailable, got %v", err)
	}
}
