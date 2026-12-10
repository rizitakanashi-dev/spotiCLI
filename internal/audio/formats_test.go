package audio

import "testing"

func TestConversionValidation(t *testing.T) {
	for _, c := range []struct {
		o   ConversionOptions
		out string
		ok  bool
	}{
		{ConversionOptions{Format: FormatMP3, Bitrate: 320, Codec: "mp3"}, "song.mp3", true},
		{ConversionOptions{Format: FormatMP3, Bitrate: 111, Codec: "mp3"}, "song.mp3", false},
		{ConversionOptions{Format: FormatMP3, Bitrate: 320, Codec: "aac"}, "song.mp3", false},
		{ConversionOptions{Format: FormatM4A, Codec: "aac", Quality: "source"}, "song.m4a", true},
		{ConversionOptions{Format: FormatM4A, Codec: "alac", Quality: "high"}, "song.m4a", true},
		{ConversionOptions{Format: FormatM4A, Codec: "mp3", Quality: "high"}, "song.m4a", false},
		{ConversionOptions{Format: FormatM4A, Codec: "aac", Quality: "source"}, "song.mp3", false},
	} {
		err := c.o.Validate(c.out)
		if (err == nil) != c.ok {
			t.Errorf("%+v %s: %v", c.o, c.out, err)
		}
	}
}
