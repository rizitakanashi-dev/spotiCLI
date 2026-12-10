package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rizi/spoticli/internal/models"
)

type Jamendo struct {
	ClientID string
	HTTP     *http.Client
	BaseURL  string
}

func NewJamendo(id string, h *http.Client) *Jamendo {
	if h == nil {
		h = defaultAudioClient
	}
	return &Jamendo{ClientID: id, HTTP: h, BaseURL: "https://api.jamendo.com/v3.0/tracks/"}
}
func (j *Jamendo) Search(ctx context.Context, t models.Track) ([]AudioCandidate, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	h := j.HTTP
	if h == nil {
		h = defaultAudioClient
	}
	if j.ClientID == "" {
		return nil, nil
	}
	if len(t.Artists) == 0 {
		return nil, nil
	}
	q := url.Values{"client_id": {j.ClientID}, "format": {"json"}, "limit": {"200"}, "type": {"single albumtrack"}, "name": {t.Name}, "artist_name": {t.Artists[0]}, "audioformat": {"flac"}, "audiodlformat": {"flac"}, "include": {"licenses"}}
	req, err := http.NewRequestWithContext(ctx, "GET", j.BaseURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Jamendo request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Jamendo HTTP %d", resp.StatusCode)
	}
	var body struct {
		Headers struct {
			Status string `json:"status"`
			Code   int    `json:"code"`
			Error  string `json:"error_message"`
		} `json:"headers"`
		Results []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Artist   string `json:"artist_name"`
			Duration int    `json:"duration"`
			Allowed  bool   `json:"audiodownload_allowed"`
			URL      string `json:"audiodownload"`
			License  string `json:"license_ccurl"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&body); err != nil {
		return nil, err
	}
	if body.Headers.Status != "success" || body.Headers.Code != 0 {
		return nil, fmt.Errorf("Jamendo API error %d: %s", body.Headers.Code, body.Headers.Error)
	}
	var out []AudioCandidate
	for _, r := range body.Results {
		if !r.Allowed || r.URL == "" || r.License == "" || models.Normalize(r.Name) != models.Normalize(t.Name) || models.Normalize(r.Artist) != models.Normalize(t.Artists[0]) {
			continue
		}
		if t.DurationMS > 0 && abs(r.Duration*1000-t.DurationMS) > 3000 {
			continue
		}
		u, err := url.Parse(r.URL)
		if err != nil || u.Scheme != "https" {
			continue
		}
		license, err := url.Parse(r.License)
		if err != nil || license.Host != "creativecommons.org" || !strings.HasPrefix(license.Path, "/licenses/") {
			continue
		}
		out = append(out, AudioCandidate{ID: r.ID, Provider: "jamendo", URL: r.URL, License: r.License, Attribution: r.Artist + " - " + r.Name + " (Jamendo)", DownloadAllowed: true})
	}
	if len(out) > 1 {
		return nil, fmt.Errorf("ambiguous Jamendo recordings: %w", ErrAmbiguous)
	}
	return out, nil
}
func (j *Jamendo) Download(ctx context.Context, c AudioCandidate, out string) error {
	if c.Provider != "jamendo" || !c.Valid() {
		return ErrUnavailable
	}
	h := j.HTTP
	if h == nil {
		h = defaultAudioClient
	}
	return downloadHTTP(ctx, h, c.URL, out)
}
