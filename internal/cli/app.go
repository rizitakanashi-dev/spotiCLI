package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/config"
	"github.com/rizi/spoticli/internal/downloader"
	"github.com/rizi/spoticli/internal/spotify"
	"github.com/rizi/spoticli/internal/storage"
)

type application struct {
	cfg       config.Config
	store     *storage.Store
	spotify   *spotify.Client
	queue     *downloader.Queue
	log       *os.File
	lock      *os.File
	oldLogger *slog.Logger
}

func openApp(c config.Config) (*application, error) {
	a := &application{cfg: c, oldLogger: slog.Default()}
	var err error
	a.lock, err = os.OpenFile(filepath.Join(c.Home, "instance.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(a.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		a.lock.Close()
		return nil, fmt.Errorf("another SpotiCLI instance is using %s", c.Home)
	}
	defer func() {
		if err != nil {
			a.close()
		}
	}()
	a.log, err = os.OpenFile(filepath.Join(c.Home, "logs", "spoticli.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(a.log, nil)))
	a.store, err = storage.Open(filepath.Join(c.Home, "spoticli.db"))
	if err != nil {
		return nil, err
	}
	a.spotify = spotify.NewClient(&http.Client{Timeout: 30 * time.Second}, spotify.NewAuth(c.Home), a.store, c.Spotify.Market)
	a.spotify.PlaylistAPI = c.Spotify.PlaylistAPI
	sources := audio.SourceSet{}
	if c.Sources.Manifest != "" {
		var m *audio.Manifest
		m, err = audio.NewManifest(c.Sources.Manifest, nil)
		if err != nil {
			return nil, err
		}
		sources.Sources = append(sources.Sources, m)
	}
	if c.Sources.Jamendo {
		sources.Sources = append(sources.Sources, audio.NewJamendo(os.Getenv("SPOTICLI_JAMENDO_CLIENT_ID"), nil))
	}
	a.queue, err = downloader.NewQueue(a.store, &downloader.Manager{Source: sources, Converter: audio.FFmpeg{}}, c.Download.Concurrency)
	if err != nil {
		return nil, err
	}
	return a, nil
}
func (a *application) close() {
	if a.queue != nil {
		a.queue.Close()
	}
	if a.store != nil {
		_ = a.store.Close()
	}
	if a.oldLogger != nil {
		slog.SetDefault(a.oldLogger)
	}
	if a.log != nil {
		_ = a.log.Close()
	}
	if a.lock != nil {
		_ = syscall.Flock(int(a.lock.Fd()), syscall.LOCK_UN)
		_ = a.lock.Close()
	}
}
func waitQueue(ctx context.Context, q *downloader.Queue, out io.Writer) error {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	last := map[string]string{}
	for {
		items := q.Snapshot()
		for _, i := range items {
			state := string(i.Status) + i.Stage
			if last[i.ID] != state {
				fmt.Fprintf(out, "%s\t%s\t%s\n", i.Status, i.Track.Name, i.Stage)
				last[i.ID] = state
			}
		}
		if q.Idle() {
			failures := 0
			for _, i := range items {
				if i.Status == downloader.Failed || i.Status == downloader.Unavailable || i.Status == downloader.Cancelled {
					failures++
					fmt.Fprintf(out, "%s\t%s\t%s\n", i.Status, i.Track.Name, i.Error)
				}
			}
			if failures > 0 {
				return fmt.Errorf("%d queue items did not complete; use spoticli queue --retry", failures)
			}
			return nil
		}
		if err := q.Error(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
