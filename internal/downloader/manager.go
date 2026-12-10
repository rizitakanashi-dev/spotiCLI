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
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if path, err := recoverPublication(ctx, item); err != nil || path != "" {
		return path, err
	}
	if m.Source == nil {
		return "", audio.ErrUnavailable
	}
	emit(Event{Stage: "Finding authorized audio"})
	candidates, err := m.Source.Search(ctx, item.Track)
	if err != nil {
		return "", err
	}
	var valid []audio.AudioCandidate
	for _, candidate := range candidates {
		if candidate.Valid() {
			valid = append(valid, candidate)
		}
	}
	if len(valid) == 0 {
		return "", audio.ErrUnavailable
	}
	if len(valid) > 1 {
		return "", audio.ErrAmbiguous
	}
	candidate := valid[0]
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
	defer func() {
		_ = os.Remove(converted)
		if _, err := os.Stat(input + ".etag"); os.IsNotExist(err) {
			_ = os.RemoveAll(work)
		}
	}()
	sourceKey := filepath.Join(work, "source.json")
	previous, _ := os.ReadFile(sourceKey)
	if string(previous) != candidate.URL {
		if err := os.Remove(input); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if err := os.Remove(input + ".etag"); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if err := os.WriteFile(sourceKey, []byte(candidate.URL), 0600); err != nil {
			return "", err
		}
	}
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
	digest, err := fileDigest(ctx, converted)
	if err != nil {
		return "", err
	}
	record := provenance{Track: item.Track, Source: candidate, Options: o}
	path, err := publishTracked(converted, dest, item.Overwrite, func(path string) error {
		record.Output = path
		return writeJSONAtomic(receiptPath(item), publication{Job: jobKey(item), Digest: digest, Provenance: record})
	})
	if err != nil {
		return "", err
	}
	if err := syncDirectory(dir); err != nil {
		return "", err
	}
	if err := writeJSONAtomic(path+".json", record); err != nil {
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
