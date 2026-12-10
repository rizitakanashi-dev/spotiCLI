package audio

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestValidateOutputRejectsWrongBitrate(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "low.mp3")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=2", "-c:a", "libmp3lame", "-b:a", "64k", path).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s", b)
	}
	if err := ValidateOutput(context.Background(), path, ConversionOptions{Format: FormatMP3, Codec: "mp3", Bitrate: 192}); err == nil {
		t.Fatal("accepted an output below the configured MP3 bitrate")
	}
}
