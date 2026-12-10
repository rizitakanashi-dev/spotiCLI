package spotify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rizi/spoticli/internal/models"
)

type TokenProvider interface {
	AccessToken(context.Context) (string, error)
}
type StaticToken string

func (t StaticToken) AccessToken(context.Context) (string, error) { return string(t), nil }

type Cache interface {
	GetCache(context.Context, string) ([]byte, bool)
	PutCache(context.Context, string, []byte, time.Duration) error
}
type Client struct {
	HTTP        *http.Client
	Tokens      TokenProvider
	Cache       Cache
	BaseURL     string
	Market      string
	PlaylistAPI string
}

func NewClient(h *http.Client, t TokenProvider, c Cache, market string) *Client {
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{HTTP: h, Tokens: t, Cache: c, BaseURL: "https://api.spotify.com/v1", Market: market, PlaylistAPI: "items"}
}

type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	switch e.Status {
	case 401:
		return "Spotify authentication expired or invalid; run spoticli auth login"
	case 403:
		return "Spotify access denied: check app tier, allowed users, scopes and playlist ownership (" + e.Message + ")"
	case 404:
		return "Spotify resource or endpoint unavailable for this application/market (" + e.Message + ")"
	case 429:
		return "Spotify rate limit or account quota exceeded; retry later (" + e.Message + ")"
	}
	return fmt.Sprintf("Spotify HTTP %d: %s", e.Status, e.Message)
}
func (c *Client) get(ctx context.Context, path string, out any) error {
	u, err := url.Parse(path)
	if err != nil {
		return err
	}
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return err
	}
	if !u.IsAbs() {
		u, err = url.Parse(strings.TrimRight(c.BaseURL, "/") + "/" + strings.TrimLeft(path, "/"))
		if err != nil {
			return err
		}
	}
	if u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil {
		return fmt.Errorf("rejected foreign Spotify pagination URL")
	}
	client := *c.HTTP
	previous := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || req.URL.Scheme != base.Scheme || req.URL.Host != base.Host || req.URL.User != nil {
			return fmt.Errorf("rejected foreign Spotify redirect or redirect limit")
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	token, err := c.Tokens.AccessToken(ctx)
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(hash[:8]) + ":" + u.String()
	if c.Cache != nil {
		if b, ok := c.Cache.GetCache(ctx, key); ok {
			return json.Unmarshal(b, out)
		}
	}
	for attempt := 0; attempt < 4; attempt++ {
		reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
		if err != nil {
			cancel()
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			return fmt.Errorf("Spotify request failed: %w", err)
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		cancel()
		if readErr != nil {
			return readErr
		}
		if resp.StatusCode == 200 {
			if err := json.Unmarshal(b, out); err != nil {
				return fmt.Errorf("decode Spotify response: %w", err)
			}
			if c.Cache != nil {
				if err := c.Cache.PutCache(ctx, key, b, 15*time.Minute); err != nil {
					return fmt.Errorf("cache Spotify response: %w", err)
				}
			}
			return nil
		}
		var body struct {
			Error struct {
				Message string `json:"message"`
				Reason  string `json:"reason"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &body)
		apiErr := &APIError{Status: resp.StatusCode, Message: body.Error.Message}
		if body.Error.Reason == "QUOTA_EXCEEDED" {
			apiErr.Message = "QUOTA_EXCEEDED"
			return apiErr
		}
		if attempt == 3 || (resp.StatusCode != 429 && resp.StatusCode < 500) {
			return apiErr
		}
		delay := time.Duration(1<<attempt) * 250 * time.Millisecond
		if value := resp.Header.Get("Retry-After"); value != "" {
			if secs, e := strconv.Atoi(value); e == nil && secs >= 0 {
				if secs > 120 {
					return apiErr
				}
				delay = time.Duration(secs) * time.Second
			} else if date, e := http.ParseTime(value); e == nil {
				delay = time.Until(date)
			}
		}
		if delay > 2*time.Minute {
			return apiErr
		}
		if delay < 0 {
			delay = 0
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return fmt.Errorf("Spotify retry exhausted")
}
func (c *Client) endpoint(path string) string {
	limit := "50"
	switch {
	case strings.HasPrefix(path, "playlists/") && (strings.HasSuffix(path, "/items") || strings.HasSuffix(path, "/tracks")):
		limit = "100"
	case strings.HasPrefix(path, "artists/") && strings.HasSuffix(path, "/albums"):
		limit = "10"
	}
	q := url.Values{"market": {c.Market}, "limit": {limit}}
	return path + "?" + q.Encode()
}
func (c *Client) pages(ctx context.Context, path string) ([]json.RawMessage, error) {
	var items []json.RawMessage
	seen := map[string]bool{}
	for path != "" {
		if seen[path] || len(seen) >= 10000 {
			return nil, fmt.Errorf("Spotify pagination loop or page limit exceeded")
		}
		seen[path] = true
		var page struct {
			Items []json.RawMessage `json:"items"`
			Next  string            `json:"next"`
		}
		if err := c.get(ctx, path, &page); err != nil {
			return nil, err
		}
		items = append(items, page.Items...)
		path = page.Next
	}
	return items, nil
}

type named struct {
	Name string `json:"name"`
}
type image struct {
	URL string `json:"url"`
}
type apiAlbum struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Artists []named `json:"artists"`
	Images  []image `json:"images"`
	Date    string  `json:"release_date"`
	Type    string  `json:"album_type"`
	Total   int     `json:"total_tracks"`
}
type apiTrack struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Local       bool     `json:"is_local"`
	Artists     []named  `json:"artists"`
	Album       apiAlbum `json:"album"`
	Duration    int      `json:"duration_ms"`
	Number      int      `json:"track_number"`
	Disc        int      `json:"disc_number"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
}

func names(ns []named) []string {
	out := []string{}
	for _, n := range ns {
		out = append(out, n.Name)
	}
	return out
}
func art(images []image) string {
	if len(images) > 0 {
		return images[0].URL
	}
	return ""
}
func (t apiTrack) model() models.Track {
	return models.Track{ID: t.ID, Name: t.Name, Artists: names(t.Artists), Album: t.Album.Name, AlbumID: t.Album.ID, ReleaseDate: t.Album.Date, DurationMS: t.Duration, Number: t.Number, Disc: t.Disc, ISRC: t.ExternalIDs.ISRC, Artwork: art(t.Album.Images)}
}

func (c *Client) Resolve(ctx context.Context, ref models.ResourceRef, filter string) (models.Resource, error) {
	r := models.Resource{Ref: ref}
	var err error
	switch ref.Kind {
	case "track":
		err = c.track(ctx, &r)
	case "playlist":
		err = c.playlist(ctx, &r)
	case "album":
		err = c.album(ctx, &r)
	case "artist":
		err = c.artist(ctx, &r, filter)
	default:
		err = fmt.Errorf("unsupported resource %q", ref.Kind)
	}
	return r, err
}
