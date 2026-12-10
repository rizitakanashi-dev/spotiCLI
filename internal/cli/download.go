package cli

import (
	"fmt"
	"strings"

	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/config"
	"github.com/rizi/spoticli/internal/downloader"
	"github.com/rizi/spoticli/internal/models"
	"github.com/rizi/spoticli/internal/parser"
	"github.com/spf13/cobra"
)

func downloadCommand(load func() (config.Config, error)) *cobra.Command {
	var format, codec, quality, directory, filter, ids string
	var bitrate, concurrency int
	cmd := &cobra.Command{Use: "download <spotify-url>", Args: cobra.ExactArgs(1), Short: "Queue and download audio from authorized sources"}
	cmd.Flags().StringVar(&format, "format", "", "mp3 or m4a")
	cmd.Flags().IntVar(&bitrate, "bitrate", 0, "MP3: 128/192/256/320; AAC: 64..320 kbps")
	cmd.Flags().StringVar(&codec, "codec", "", "mp3, aac or alac")
	cmd.Flags().StringVar(&quality, "quality", "", "M4A: source, high or custom")
	cmd.Flags().StringVar(&directory, "output", "", "Output directory")
	cmd.Flags().IntVar(&concurrency, "concurrency", 0, "Workers, 1..8")
	cmd.Flags().StringVar(&filter, "filter", "all", "Artist releases: all, albums, singles, compilations")
	cmd.Flags().StringVar(&ids, "select", "", "Comma-separated Spotify track IDs to include")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ref, err := parser.Parse(args[0])
		if err != nil {
			return err
		}
		if err = validateFilter(filter); err != nil {
			return err
		}
		c, err := load()
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("concurrency") {
			c.Download.Concurrency = concurrency
		}
		if cmd.Flags().Changed("output") {
			c.Download.Directory = config.Expand(strings.TrimSpace(directory))
		}
		if err = c.Validate(); err != nil {
			return err
		}
		o := audio.ConversionOptions{Format: audio.AudioFormat(c.Download.Format), Bitrate: c.Download.MP3Bitrate, Codec: "mp3"}
		if cmd.Flags().Changed("format") {
			o.Format = audio.AudioFormat(format)
		}
		if o.Format == audio.FormatM4A {
			o.Codec = c.Download.M4ACodec
			o.Quality = c.Download.M4AQuality
			o.Bitrate = c.Download.M4ABitrate
			if o.Quality == "source" || o.Codec == "alac" {
				o.Bitrate = 0
			}
		}
		if cmd.Flags().Changed("codec") {
			o.Codec = codec
		}
		if cmd.Flags().Changed("quality") {
			o.Quality = quality
			if quality == "source" {
				o.Bitrate = 0
			}
		}
		if cmd.Flags().Changed("codec") && codec == "alac" {
			o.Bitrate = 0
		}
		if cmd.Flags().Changed("bitrate") {
			o.Bitrate = bitrate
		}
		if o.Format == audio.FormatMP3 && cmd.Flags().Changed("quality") {
			return fmt.Errorf("--quality is only available for M4A")
		}
		if err = o.Validate(""); err != nil {
			return err
		}
		a, err := openApp(c)
		if err != nil {
			return err
		}
		defer a.close()
		r, err := a.spotify.Resolve(cmd.Context(), ref, filter)
		if err != nil {
			return err
		}
		tracks := r.Tracks
		if cmd.Flags().Changed("select") {
			wanted := map[string]bool{}
			for _, id := range strings.Split(ids, ",") {
				id = strings.TrimSpace(id)
				if _, err := parser.Parse("spotify:track:" + id); err != nil {
					return fmt.Errorf("invalid --select ID: %s", id)
				}
				wanted[id] = true
			}
			tracks = []models.Track{}
			for _, t := range r.Tracks {
				if wanted[t.ID] {
					tracks = append(tracks, t)
					delete(wanted, t.ID)
				}
			}
			if len(wanted) > 0 {
				return fmt.Errorf("some selected IDs are absent from this resource")
			}
		}
		if len(tracks) == 0 {
			return fmt.Errorf("resource has no available tracks")
		}
		items := downloader.NewBatch(r, tracks, c.Download.Directory, o, c.Download.Overwrite)
		if err = downloader.SaveResource(r, downloader.OutputFolder(items[0])); err != nil {
			return err
		}
		if err = a.queue.Add(items); err != nil {
			return err
		}
		if err = a.store.Record(cmd.Context(), r.Name, fmt.Sprintf("Queued %d tracks, %s", len(items), o.Label())); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), o.Label())
		a.queue.Start(cmd.Context())
		return waitQueue(cmd.Context(), a.queue, cmd.OutOrStdout())
	}
	return cmd
}
