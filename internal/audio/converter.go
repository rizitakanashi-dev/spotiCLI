package audio

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

type AudioConverter interface {
	Convert(context.Context, string, string, ConversionOptions) error
}
type FFmpeg struct{}

func (FFmpeg) Convert(ctx context.Context, input, output string, o ConversionOptions) error {
	if err := o.Validate(output); err != nil {
		return err
	}
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("output already exists: %s", output)
	} else if !os.IsNotExist(err) {
		return err
	}
	p, err := Probe(ctx, input)
	if err != nil {
		return err
	}
	copyAudio := p.Codec == o.Codec && p.Bitrate > 0 && abs(p.Bitrate-o.Bitrate*1000) < 5000
	if o.Format == FormatM4A && o.Codec == "alac" {
		copyAudio = p.Codec == "alac"
	}
	if o.Format == FormatM4A && o.Quality == "source" {
		if p.Codec != "aac" && p.Codec != "alac" {
			return fmt.Errorf("source-quality M4A requires AAC/ALAC input; choose high/custom to encode %s", p.Codec)
		}
		copyAudio = true
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		sameContainer := o.Format == FormatMP3 && p.Container == "mp3" || o.Format == FormatM4A && strings.Contains(p.Container, "m4a")
		if copyAudio && sameContainer {
			return copyFile(ctx, input, output)
		}
		return fmt.Errorf("ffmpeg is required for encoding/remuxing; install ffmpeg")
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file,pipe", "-i", input, "-map", "0:a:0", "-map_metadata", "0"}
	if p.Artwork {
		args = append(args, "-map", "0:v?", "-c:v", "copy", "-disposition:v:0", "attached_pic")
	}
	if copyAudio {
		args = append(args, "-c:a", "copy")
	} else {
		codec := o.Codec
		if codec == "mp3" {
			codec = "libmp3lame"
		}
		args = append(args, "-c:a", codec)
		if o.Codec != "alac" {
			args = append(args, "-b:a", strconv.Itoa(o.Bitrate)+"k")
		}
	}
	keys := make([]string, 0, len(o.Metadata))
	for k := range o.Metadata {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-metadata", k+"="+o.Metadata[k])
	}
	if o.Format == FormatMP3 {
		args = append(args, "-id3v2_version", "3")
	} else {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, output)
	b, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		os.Remove(output)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(b)))
	}
	if err := ValidateOutput(ctx, output, o); err != nil {
		os.Remove(output)
		return err
	}
	return nil
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func copyFile(ctx context.Context, input, output string) error {
	src, err := os.Open(input)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, contextReader{ctx: ctx, r: src})
	if err == nil {
		err = dst.Sync()
	}
	closeErr := dst.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(output)
	}
	return err
}
