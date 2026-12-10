package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/rizi/spoticli/internal/models"
)

type ManifestEntry struct {
	SpotifyID       string `json:"spotify_id"`
	ISRC            string `json:"isrc,omitempty"`
	Path            string `json:"path,omitempty"`
	URL             string `json:"url,omitempty"`
	License         string `json:"license"`
	Attribution     string `json:"attribution"`
	DownloadAllowed bool   `json:"download_allowed"`
}
type Manifest struct {
	Entries []ManifestEntry
	HTTP    *http.Client
}

func NewManifest(path string, h *http.Client) (*Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []ManifestEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, fmt.Errorf("audio manifest: %w", err)
	}
	for i := range entries {
		e := &entries[i]
		if e.SpotifyID == "" && e.ISRC == "" {
			return nil, fmt.Errorf("manifest entry %d needs spotify_id or isrc", i+1)
		}
		if e.Path != "" && e.URL != "" {
			return nil, fmt.Errorf("manifest entry %d must specify path OR url", i+1)
		}
		if e.Path != "" && !filepath.IsAbs(e.Path) {
			e.Path = filepath.Join(filepath.Dir(path), e.Path)
		}
	}
	return &Manifest{Entries: entries, HTTP: h}, nil
}
func (m *Manifest) Search(ctx context.Context, t models.Track) ([]AudioCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []AudioCandidate
	for i, e := range m.Entries {
		if !e.DownloadAllowed || e.License == "" {
			continue
		}
		if e.SpotifyID != t.ID && (e.ISRC == "" || t.ISRC == "" || e.ISRC != t.ISRC) {
			continue
		}
		src := e.URL
		if e.Path != "" {
			src = e.Path
		}
		if src == "" {
			continue
		}
		candidate := AudioCandidate{ID: fmt.Sprint(i), Provider: "manifest", URL: src, License: e.License, Attribution: e.Attribution, DownloadAllowed: true}
		if candidate.Valid() {
			out = append(out, candidate)
		}
	}
	if len(out) > 1 {
		return nil, ErrAmbiguous
	}
	return out, nil
}
func (m *Manifest) Download(ctx context.Context, c AudioCandidate, out string) error {
	if c.Provider != "manifest" || !c.Valid() {
		return ErrUnavailable
	}
	if filepath.IsAbs(c.URL) {
		f, err := os.Open(c.URL)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("manifest path is not a regular file")
		}
		dst, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, &countReader{ctx: ctx, r: contextReader{ctx: ctx, r: f}, total: st.Size()})
		if err == nil {
			err = dst.Sync()
		}
		ce := dst.Close()
		if err == nil {
			err = ce
		}
		return err
	}
	return downloadHTTP(ctx, m.HTTP, c.URL, out)
}
