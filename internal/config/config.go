package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/viper"
)

type Download struct {
	Directory   string `mapstructure:"directory"`
	Format      string `mapstructure:"format"`
	MP3Bitrate  int    `mapstructure:"mp3_bitrate"`
	M4ACodec    string `mapstructure:"m4a_codec"`
	M4AQuality  string `mapstructure:"m4a_quality"`
	M4ABitrate  int    `mapstructure:"m4a_bitrate"`
	Overwrite   bool   `mapstructure:"overwrite"`
	Concurrency int    `mapstructure:"concurrency"`
}
type Config struct {
	Home     string   `mapstructure:"-"`
	Download Download `mapstructure:"download"`
	UI       struct {
		Theme        string `mapstructure:"theme"`
		Animations   bool   `mapstructure:"animations"`
		ShowProgress bool   `mapstructure:"show_progress"`
	} `mapstructure:"ui"`
	Spotify struct {
		Market      string `mapstructure:"market"`
		PlaylistAPI string `mapstructure:"playlist_api"`
	} `mapstructure:"spotify"`
	Sources struct {
		Manifest string `mapstructure:"manifest"`
		Jamendo  bool   `mapstructure:"jamendo"`
	} `mapstructure:"sources"`
}

func DefaultHome() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "spoticli")
}
func Expand(s string) string {
	if s == "~" || strings.HasPrefix(s, "~/") {
		h, _ := os.UserHomeDir()
		if s == "~" {
			return h
		}
		return filepath.Join(h, strings.TrimPrefix(s, "~/"))
	}
	return s
}

func Load(home string) (Config, error) {
	if home == "" {
		home = DefaultHome()
	}
	home = Expand(home)
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath(home)
	defaults := map[string]any{"download.directory": "~/Music/SpotiCLI", "download.format": "mp3", "download.mp3_bitrate": 320, "download.m4a_codec": "aac", "download.m4a_quality": "high", "download.m4a_bitrate": 256, "download.overwrite": false, "download.concurrency": 3, "ui.theme": "dark", "ui.animations": true, "ui.show_progress": true, "spotify.market": "ID", "spotify.playlist_api": "items", "sources.manifest": "", "sources.jamendo": true}
	for k, d := range defaults {
		v.SetDefault(k, d)
	}
	v.SetEnvPrefix("SPOTICLI")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	if err := v.ReadInConfig(); err != nil {
		var missing viper.ConfigFileNotFoundError
		if !errors.As(err, &missing) {
			return Config{}, err
		}
	}
	var c Config
	if err := v.Unmarshal(&c); err != nil {
		return c, err
	}
	c.Home = home
	c.Download.Directory = Expand(c.Download.Directory)
	c.Sources.Manifest = Expand(c.Sources.Manifest)
	if err := c.Validate(); err != nil {
		return c, err
	}
	for _, d := range []string{home, filepath.Join(home, "cache"), filepath.Join(home, "logs")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			return c, err
		}
	}
	return c, nil
}

func (c Config) Validate() error {
	d := c.Download
	if d.Concurrency < 1 || d.Concurrency > 8 {
		return fmt.Errorf("download.concurrency must be between 1 and 8")
	}
	if d.Format != "mp3" && d.Format != "m4a" {
		return fmt.Errorf("download.format must be mp3 or m4a")
	}
	if d.MP3Bitrate != 128 && d.MP3Bitrate != 192 && d.MP3Bitrate != 256 && d.MP3Bitrate != 320 {
		return fmt.Errorf("mp3_bitrate must be 128, 192, 256 or 320")
	}
	if d.M4ACodec != "aac" && d.M4ACodec != "alac" {
		return fmt.Errorf("m4a_codec must be aac or alac")
	}
	if d.M4AQuality != "source" && d.M4AQuality != "high" && d.M4AQuality != "custom" {
		return fmt.Errorf("m4a_quality must be source, high or custom")
	}
	if d.M4ABitrate < 64 || d.M4ABitrate > 320 {
		return fmt.Errorf("m4a_bitrate must be between 64 and 320")
	}
	if d.Directory == "" {
		return fmt.Errorf("output directory is empty")
	}
	if c.UI.Theme != "dark" {
		return fmt.Errorf("supported ui.theme: dark")
	}
	if !regexp.MustCompile(`^[A-Z]{2}$`).MatchString(c.Spotify.Market) {
		return fmt.Errorf("spotify.market must be a two-letter uppercase country code")
	}
	if c.Spotify.PlaylistAPI != "items" && c.Spotify.PlaylistAPI != "tracks" {
		return fmt.Errorf("spotify.playlist_api must be items or tracks")
	}
	return nil
}

const Example = `download:
  directory: ~/Music/SpotiCLI
  format: mp3
  mp3_bitrate: 320
  m4a_codec: aac
  m4a_quality: high
  m4a_bitrate: 256
  overwrite: false
  concurrency: 3
ui:
  theme: dark
  animations: true
  show_progress: true
spotify:
  market: ID
  playlist_api: items
sources:
  jamendo: true
  manifest: ""
`
