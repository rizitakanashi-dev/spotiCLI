package audio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFFmpegMP3AndM4A(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	ctx := context.Background()
	dir := t.TempDir()
	in := filepath.Join(dir, "tone.wav")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.3", "-y", in).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	cv := FFmpeg{}
	for _, o := range []ConversionOptions{{Format: FormatMP3, Bitrate: 192, Codec: "mp3"}, {Format: FormatM4A, Bitrate: 192, Codec: "aac", Quality: "high"}, {Format: FormatM4A, Codec: "alac", Quality: "high"}} {
		out := filepath.Join(dir, o.Codec+"."+string(o.Format))
		o.Metadata = map[string]string{"title": "Generated test tone"}
		if err := cv.Convert(ctx, in, out, o); err != nil {
			t.Fatal(err)
		}
		p, err := Probe(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		if p.Codec != o.Codec || p.Tags["title"] != "Generated test tone" {
			t.Fatalf("wrong output: %+v", p)
		}
	}
	if err := cv.Convert(ctx, in, filepath.Join(dir, "bad.m4a"), ConversionOptions{Format: FormatM4A, Codec: "aac", Quality: "source"}); err == nil {
		t.Fatal("source quality accepted incompatible PCM codec")
	}
}

func TestAACHighQualityDoesNotCopyLowerBitrateInput(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "source.m4a")
	out := filepath.Join(dir, "high.m4a")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-c:a", "aac", "-b:a", "96k", in).CombinedOutput(); err != nil {
		t.Fatalf("create AAC fixture: %v: %s", err, b)
	}
	options := ConversionOptions{Format: FormatM4A, Codec: "aac", Quality: "high", Bitrate: 192}
	if err := (FFmpeg{}).Convert(context.Background(), in, out, options); err != nil {
		t.Fatal(err)
	}
	info, err := Probe(context.Background(), out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Bitrate < 140_000 {
		t.Fatalf("high-quality AAC was not encoded at the requested target: got %d bps", info.Bitrate)
	}
}

func TestConverterNeverDeletesExistingOutput(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "tone.wav")
	out := filepath.Join(dir, "existing.mp3")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.2", in).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	os.WriteFile(out, []byte("original"), 0600)
	err := (FFmpeg{}).Convert(context.Background(), in, out, ConversionOptions{Format: FormatMP3, Codec: "mp3", Bitrate: 320})
	if err == nil {
		t.Fatal("accepted existing output")
	}
	b, e := os.ReadFile(out)
	if e != nil || string(b) != "original" {
		t.Fatalf("existing file lost: %q %v", b, e)
	}
}
