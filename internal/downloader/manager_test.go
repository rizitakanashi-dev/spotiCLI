package downloader

import (
	"context"
	"errors"
	"fmt"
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

type candidateSource struct {
	candidates []audio.AudioCandidate
	downloaded []audio.AudioCandidate
}

func (s *candidateSource) Search(context.Context, models.Track) ([]audio.AudioCandidate, error) {
	return s.candidates, nil
}
func (s *candidateSource) Download(_ context.Context, c audio.AudioCandidate, _ string) error {
	s.downloaded = append(s.downloaded, c)
	return fmt.Errorf("download reached")
}
func TestManagerCandidateSelection(t *testing.T) {
	valid := audio.AudioCandidate{Provider: "manifest", URL: "https://example.com/audio", License: "CC0", DownloadAllowed: true}
	invalid := valid
	invalid.DownloadAllowed = false
	for _, tc := range []struct {
		name       string
		candidates []audio.AudioCandidate
		downloads  int
		message    string
	}{
		{"none", nil, 0, "no authorized"}, {"one", []audio.AudioCandidate{valid}, 1, "download reached"},
		{"two", []audio.AudioCandidate{valid, valid}, 0, "ambiguous"}, {"invalid", []audio.AudioCandidate{invalid}, 0, "no authorized"},
		{"mixed", []audio.AudioCandidate{invalid, valid, invalid}, 1, "download reached"},
		{"blank location", []audio.AudioCandidate{{Provider: "manifest", License: "CC0", DownloadAllowed: true}}, 0, "no authorized"},
		{"insecure", []audio.AudioCandidate{{Provider: "manifest", URL: "http://example.com/a", License: "CC0", DownloadAllowed: true}}, 0, "no authorized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := &candidateSource{candidates: tc.candidates}
			m := Manager{Source: source}
			_, err := m.Process(context.Background(), Item{ID: "job", Directory: t.TempDir(), Options: audio.ConversionOptions{Format: audio.FormatMP3, Codec: "mp3", Bitrate: 128}}, func(Event) {})
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("error = %v, want %q", err, tc.message)
			}
			if len(source.downloaded) != tc.downloads {
				t.Fatalf("download count %d, want %d", len(source.downloaded), tc.downloads)
			}
			if tc.downloads == 0 && tc.message == "no authorized" && !errors.Is(err, audio.ErrUnavailable) {
				t.Fatal(err)
			}
		})
	}
}

func TestManagerRetryReusesPublishedOutput(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "tone.wav")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.2", src).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	source := &audio.Manifest{Entries: []audio.ManifestEntry{{SpotifyID: "a", Path: src, License: "CC0", DownloadAllowed: true}}}
	m := Manager{Source: source, Converter: audio.FFmpeg{}}
	item := Item{ID: "stable-job", Directory: dir, Track: models.Track{ID: "a", Name: "Tone", Artists: []string{"Fixture"}}, Resource: models.ResourceRef{Kind: "track"}, Options: audio.ConversionOptions{Format: audio.FormatMP3, Codec: "mp3", Bitrate: 128}}
	path, err := m.Process(context.Background(), item, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a restart before Completed was persisted: source is no longer available.
	m.Source = nil
	again, err := m.Process(context.Background(), item, func(Event) {})
	if err != nil || again != path {
		t.Fatalf("retry = %q %v; want %q", again, err, path)
	}
	files, _ := filepath.Glob(filepath.Join(OutputFolder(item), "*.mp3"))
	if len(files) != 1 {
		t.Fatalf("duplicate outputs: %v", files)
	}
	// Metadata failure after audio publication must also be recoverable.
	if err := os.Remove(path + ".json"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".json", 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Process(context.Background(), item, func(Event) {}); err == nil {
		t.Fatal("metadata failure hidden")
	}
	if err := os.Remove(path + ".json"); err != nil {
		t.Fatal(err)
	}
	if got, err := m.Process(context.Background(), item, func(Event) {}); err != nil || got != path {
		t.Fatalf("metadata retry %s %v", got, err)
	}
	if _, err := os.Stat(path + ".json"); err != nil {
		t.Fatal(err)
	}
}

type failingConverter struct{}

func (failingConverter) Convert(_ context.Context, _ string, out string, _ audio.ConversionOptions) error {
	if err := os.WriteFile(out, []byte("partial"), 0600); err != nil {
		return err
	}
	return fmt.Errorf("encoding failed")
}
func TestManagerCleansFailedConversion(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "tone.wav")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.2", src).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	m := Manager{Source: &audio.Manifest{Entries: []audio.ManifestEntry{{SpotifyID: "a", Path: src, License: "CC0", DownloadAllowed: true}}}, Converter: failingConverter{}}
	item := Item{ID: "failed-job", Directory: dir, Track: models.Track{ID: "a"}, Options: audio.ConversionOptions{Format: audio.FormatMP3, Codec: "mp3", Bitrate: 128}}
	if _, err := m.Process(context.Background(), item, func(Event) {}); err == nil {
		t.Fatal("conversion failure hidden")
	}
	files, _ := filepath.Glob(filepath.Join(OutputFolder(item), ".spoticli-work", "*", "*"))
	if len(files) != 0 {
		t.Fatalf("failed conversion left temporary files: %v", files)
	}
}
