package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rizi/spoticli/internal/audio"
)

type Manager struct {
	Source    audio.AudioSource
	Converter audio.AudioConverter
}

func (m *Manager) Process(ctx context.Context, item Item, emit func(Event)) (string, error) {
	if err := item.Options.Validate(""); err != nil {
		return "", err
	}
	if m.Source == nil {
		return "", audio.ErrUnavailable
	}
	emit(Event{Stage: "Finding authorized audio"})
	candidates, err := m.Source.Search(ctx, item.Track)
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		return "", audio.ErrUnavailable
	}
	candidate := candidates[0]
	if !candidate.DownloadAllowed || candidate.License == "" {
		return "", audio.ErrUnavailable
	}
	dir := OutputFolder(item)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(item.ID))
	work := filepath.Join(dir, ".spoticli-work", hex.EncodeToString(hash[:12]))
	if err := os.MkdirAll(work, 0700); err != nil {
		return "", err
	}
	input := filepath.Join(work, "source.part")
	converted := filepath.Join(work, "encoded."+string(item.Options.Format))
	_ = os.Remove(converted)
	emit(Event{Stage: "Downloading · " + candidate.Provider})
	ctx = audio.WithProgress(ctx, func(n, total int64) {
		emit(Event{Stage: "Downloading · " + candidate.Provider, Received: n, Total: total})
	})
	if err := m.Source.Download(ctx, candidate, input); err != nil {
		return "", err
	}
	emit(Event{Stage: "Probing source"})
	if _, err := audio.Probe(ctx, input); err != nil {
		return "", err
	}
	o := item.Options
	o.Metadata = map[string]string{"title": item.Track.Name, "artist": strings.Join(item.Track.Artists, ", "), "album": item.Track.Album, "date": item.Track.ReleaseDate, "track": strconv.Itoa(item.Track.Number), "disc": strconv.Itoa(item.Track.Disc), "ISRC": item.Track.ISRC, "copyright": candidate.License, "comment": "Audio source: " + candidate.Provider + "; " + candidate.Attribution}
	emit(Event{Stage: "Converting / preserving tags and embedded artwork"})
	if err := m.Converter.Convert(ctx, input, converted, o); err != nil {
		return "", err
	}
	if err := audio.ValidateOutput(ctx, converted, o); err != nil {
		return "", err
	}
	f, err := os.OpenFile(converted, os.O_RDWR, 0600)
	if err != nil {
		return "", err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	name := Sanitize(item.Track.Name)
	if item.Resource.Kind == "track" {
		name = Sanitize(strings.Join(item.Track.Artists, ", ") + " - " + item.Track.Name)
	} else {
		name = fmt.Sprintf("%02d - %s", item.Position, name)
	}
	dest := filepath.Join(dir, name+"."+string(o.Format))
	path, err := publish(converted, dest, item.Overwrite)
	if err != nil {
		return "", err
	}
	provenance := struct {
		Track   any                     `json:"track"`
		Source  audio.AudioCandidate    `json:"source"`
		Options audio.ConversionOptions `json:"options"`
		Output  string                  `json:"output"`
	}{item.Track, candidate, o, path}
	if err := writeJSON(path+".json", provenance); err != nil {
		return "", fmt.Errorf("audio saved to %s but metadata write failed: %w", path, err)
	}
	_ = os.RemoveAll(work)
	emit(Event{Stage: "Completed"})
	return path, nil
}
func SaveResource(r any, folder string) error {
	if err := os.MkdirAll(folder, 0755); err != nil {
		return err
	}
	return writeJSON(filepath.Join(folder, "metadata.json"), r)
}
