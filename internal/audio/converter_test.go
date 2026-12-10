package audio

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestValidateOutputRejectsCorruptFrames(t *testing.T) {
	requireFFmpeg(t)
	path := filepath.Join(t.TempDir(), "damaged.mp3")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=2", "-c:a", "libmp3lame", "-b:a", "128k", path).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(b) / 2; i < len(b)/2+4096; i++ {
		b[i] = 0
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(context.Background(), path); err != nil {
		t.Fatalf("fixture must pass header probe: %v", err)
	}
	if err := ValidateOutput(context.Background(), path, ConversionOptions{Format: FormatMP3, Codec: "mp3", Bitrate: 128}); err == nil {
		t.Fatal("corrupt audio frames accepted as successful output")
	}
}

func requireFFmpeg(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
}

func TestFFmpegFailureAndCancellationRemovePartialOutput(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "tone.wav")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.2", in).CombinedOutput(); err != nil {
		t.Fatalf("fixture %s: %v", b, err)
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(probe, filepath.Join(bin, "ffprobe")); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "started")
	for _, mode := range []string{"failure", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			_ = os.Remove(marker)
			script := "#!/bin/sh\nfor arg do out=\"$arg\"; done\nprintf partial > \"$out\"\nprintf started > \"$START_MARKER\"\n"
			if mode == "cancel" {
				script += "exec /bin/sleep 30\n"
			} else {
				script += "printf encoding-failed >&2\nexit 1\n"
			}
			if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			t.Setenv("START_MARKER", marker)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			out := filepath.Join(dir, mode+".mp3")
			result := make(chan error, 1)
			go func() {
				result <- (FFmpeg{}).Convert(ctx, in, out, ConversionOptions{Format: FormatMP3, Codec: "mp3", Bitrate: 192})
			}()
			if mode == "cancel" {
				deadline := time.Now().Add(3 * time.Second)
				for {
					if _, err := os.Stat(marker); err == nil {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("ffmpeg did not start")
					}
					time.Sleep(5 * time.Millisecond)
				}
				cancel()
			}
			select {
			case err := <-result:
				if mode == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation error: %v", err)
				}
				if mode == "failure" && (err == nil || !strings.Contains(err.Error(), "encoding-failed")) {
					t.Fatalf("failure error: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("ffmpeg was not terminated")
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("partial output left behind: %v", err)
			}
		})
	}
}

func TestProbeCancellationAndMissingDependencies(t *testing.T) {
	requireFFmpeg(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Probe(ctx, "unused"); !errors.Is(err, context.Canceled) {
		t.Fatalf("probe cancellation = %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := Probe(context.Background(), "unused"); err == nil || !strings.Contains(err.Error(), "install ffmpeg") {
		t.Fatalf("missing dependency: %v", err)
	}
}
