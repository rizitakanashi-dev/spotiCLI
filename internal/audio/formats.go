package audio

import (
	"fmt"
	"path/filepath"
	"strings"
)

type AudioFormat string

const (
	FormatMP3 AudioFormat = "mp3"
	FormatM4A AudioFormat = "m4a"
)

type ConversionOptions struct {
	Format   AudioFormat       `json:"format"`
	Bitrate  int               `json:"bitrate"`
	Codec    string            `json:"codec"`
	Quality  string            `json:"quality,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

func (o ConversionOptions) Validate(output string) error {
	if output != "" && strings.ToLower(filepath.Ext(output)) != "."+string(o.Format) {
		return fmt.Errorf("output extension must be .%s", o.Format)
	}
	switch o.Format {
	case FormatMP3:
		if o.Codec != "mp3" {
			return fmt.Errorf("MP3 requires codec mp3")
		}
		if o.Bitrate != 128 && o.Bitrate != 192 && o.Bitrate != 256 && o.Bitrate != 320 {
			return fmt.Errorf("MP3 bitrate must be 128, 192, 256 or 320 kbps")
		}
	case FormatM4A:
		if o.Codec != "aac" && o.Codec != "alac" {
			return fmt.Errorf("M4A codec must be aac or alac")
		}
		if o.Quality != "source" && o.Quality != "high" && o.Quality != "custom" {
			return fmt.Errorf("M4A quality must be source, high or custom")
		}
		if o.Quality == "source" && o.Bitrate != 0 {
			return fmt.Errorf("source quality cannot specify a bitrate")
		}
		if o.Codec == "alac" && o.Bitrate != 0 {
			return fmt.Errorf("ALAC is lossless and does not accept a target bitrate")
		}
		if o.Quality != "source" && o.Codec == "aac" && (o.Bitrate < 64 || o.Bitrate > 320) {
			return fmt.Errorf("AAC bitrate must be between 64 and 320 kbps")
		}
	default:
		return fmt.Errorf("supported formats: mp3, m4a")
	}
	return nil
}
func (o ConversionOptions) Label() string {
	if o.Format == FormatMP3 {
		return fmt.Sprintf("MP3 · %d kbps", o.Bitrate)
	}
	if o.Codec == "alac" {
		return "M4A · ALAC (no quality gain from lossy input)"
	}
	if o.Quality == "source" {
		return "M4A · source codec (remux only)"
	}
	return fmt.Sprintf("M4A · AAC · %d kbps", o.Bitrate)
}
