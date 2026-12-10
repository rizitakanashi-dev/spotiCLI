package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

type MediaInfo struct {
	Codec     string
	Container string
	Bitrate   int
	Duration  float64
	Artwork   bool
	Tags      map[string]string
}

func Probe(ctx context.Context, path string) (MediaInfo, error) {
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return MediaInfo{}, fmt.Errorf("ffprobe is required to validate audio; install ffmpeg")
	}
	b, err := exec.CommandContext(ctx, bin, "-v", "error", "-show_streams", "-show_format", "-of", "json", path).Output()
	if err != nil {
		return MediaInfo{}, fmt.Errorf("probe audio: %w", err)
	}
	var p struct {
		Streams []struct {
			Type        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Bitrate     string `json:"bit_rate"`
			Disposition struct {
				Attached int `json:"attached_pic"`
			} `json:"disposition"`
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
		Format struct {
			Name     string            `json:"format_name"`
			Duration string            `json:"duration"`
			Bitrate  string            `json:"bit_rate"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return MediaInfo{}, err
	}
	info := MediaInfo{Container: p.Format.Name, Tags: p.Format.Tags}
	info.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	for _, s := range p.Streams {
		if s.Type == "audio" && info.Codec == "" {
			info.Codec = s.Codec
			info.Bitrate, _ = strconv.Atoi(s.Bitrate)
			if info.Tags == nil {
				info.Tags = s.Tags
			}
		}
		if s.Disposition.Attached == 1 {
			info.Artwork = true
		}
	}
	if info.Codec == "" || info.Duration <= 0 {
		return info, fmt.Errorf("file contains no playable audio")
	}
	return info, nil
}
func ValidateOutput(ctx context.Context, path string, o ConversionOptions) error {
	if err := o.Validate(path); err != nil {
		return err
	}
	p, err := Probe(ctx, path)
	if err != nil {
		return err
	}
	expected := o.Codec
	if o.Format == FormatM4A && o.Quality == "source" {
		if p.Codec != "aac" && p.Codec != "alac" {
			return fmt.Errorf("M4A source must be AAC or ALAC")
		}
	} else if p.Codec != expected {
		return fmt.Errorf("output codec %s does not match %s", p.Codec, expected)
	}
	if o.Format == FormatMP3 && p.Container != "mp3" || o.Format == FormatM4A && !strings.Contains(p.Container, "m4a") {
		return fmt.Errorf("incorrect output container %s", p.Container)
	}
	return nil
}
