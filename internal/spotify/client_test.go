package spotify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rizi/spoticli/internal/models"
	"github.com/rizi/spoticli/internal/storage"
)

func TestPlaylistPaginationAndCache(t *testing.T) {
	var calls atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing auth")
		}
		calls.Add(1)
		switch r.URL.Path {
		case "/v1/playlists/abc":
			fmt.Fprint(w, `{"name":"Test","owner":{"display_name":"Owner"},"items":{"total":3}}`)
		case "/v1/playlists/abc/items":
			if r.URL.Query().Get("offset") == "2" {
				fmt.Fprint(w, `{"items":[{"item":{"id":"b","type":"track","name":"Two","duration_ms":123000,"artists":[{"name":"Artist"}]}}],"next":null}`)
			} else {
				fmt.Fprintf(w, `{"items":[{"item":{"id":"a","type":"track","name":"One","artists":[{"name":"Artist"}]}},{"item":{"id":"a","type":"track","name":"One","artists":[{"name":"Artist"}]}}],"next":%q}`, server.URL+"/v1/playlists/abc/items?offset=2")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := NewClient(server.Client(), StaticToken("test"), nil, "ID")
	c.BaseURL = server.URL + "/v1"
	got, err := c.Resolve(context.Background(), models.ResourceRef{Kind: "playlist", ID: "abc"}, "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tracks) != 2 || got.Total != 3 || got.Tracks[1].Name != "Two" {
		t.Fatalf("bad pagination: %+v", got)
	}
	if calls.Load() != 3 {
		t.Fatalf("requests=%d", calls.Load())
	}
}

func TestCollectionEndpointsUseSpotifyEndpointLimits(t *testing.T) {
	c := NewClient(nil, StaticToken("token"), nil, "ID")
	tests := []struct {
		path string
		want string
	}{
		{"playlists/playlist/items", "100"},
		{"albums/album/tracks", "50"},
		{"artists/artist/albums", "10"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			u, err := url.Parse(c.endpoint(tt.path))
			if err != nil {
				t.Fatal(err)
			}
			if got := u.Query().Get("limit"); got != tt.want {
				t.Fatalf("limit = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestClientUsesCacheAndDoesNotRetryQuotaExhaustion(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/tracks/quota" {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"message":"Too many requests","reason":"QUOTA_EXCEEDED"}}`)
			return
		}
		fmt.Fprint(w, `{"id":"track","name":"Cached track","artists":[]}`)
	}))
	defer server.Close()
	store, err := storage.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	client := NewClient(server.Client(), StaticToken("token"), store, "ID")
	client.BaseURL = server.URL
	for n := 0; n < 2; n++ {
		if _, err = client.Resolve(context.Background(), models.ResourceRef{Kind: "track", ID: "track"}, "all"); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("cache was not used")
	}
	_, err = client.Resolve(context.Background(), models.ResourceRef{Kind: "track", ID: "quota"}, "all")
	if err == nil || !strings.Contains(err.Error(), "QUOTA_EXCEEDED") {
		t.Fatal("quota exhaustion not surfaced", err)
	}
	if calls.Load() != 2 {
		t.Fatal("retried exhausted account quota")
	}
}

func TestClientCancellationInterruptsRateLimitWait(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "60"); w.WriteHeader(429) }))
	defer server.Close()
	client := NewClient(server.Client(), StaticToken("token"), nil, "ID")
	client.BaseURL = server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := client.Resolve(ctx, models.ResourceRef{Kind: "track", ID: "track"}, "all")
	if err == nil || time.Since(started) > time.Second {
		t.Fatalf("cancellation failed %v", err)
	}
}

func TestRateLimitAndAccessErrors(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"message":"rate limit"}}`)
			return
		}
		fmt.Fprint(w, `{"id":"x","name":"Track","artists":[]}`)
	}))
	defer s.Close()
	c := NewClient(s.Client(), StaticToken("t"), nil, "ID")
	c.BaseURL = s.URL
	if _, err := c.Resolve(context.Background(), models.ResourceRef{Kind: "track", ID: "x"}, "all"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatal("did not retry")
	}
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"message":"Forbidden"}}`)
	})
	_, err := c.Resolve(context.Background(), models.ResourceRef{Kind: "album", ID: "x"}, "all")
	if err == nil || !strings.Contains(err.Error(), "access") {
		t.Fatalf("missing actionable error: %v", err)
	}
}

func TestArtistAggregation(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/artists/a":
			fmt.Fprint(w, `{"name":"Artist"}`)
		case "/artists/a/albums":
			fmt.Fprint(w, `{"items":[{"id":"one","name":"Album","album_type":"album"},{"id":"two","name":"Deluxe","album_type":"album"}],"next":null}`)
		case "/albums/one", "/albums/two":
			id := strings.TrimPrefix(r.URL.Path, "/albums/")
			json.NewEncoder(w).Encode(map[string]any{"id": id, "name": id, "artists": []any{map[string]string{"name": "Artist"}}})
		case "/albums/one/tracks", "/albums/two/tracks":
			id := strings.Split(r.URL.Path, "/")[2]
			fmt.Fprintf(w, `{"items":[{"id":%q,"name":"Same Recording","duration_ms":120000,"artists":[{"name":"Artist"}]}],"next":null}`, id)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	c := NewClient(s.Client(), StaticToken("t"), nil, "ID")
	c.BaseURL = s.URL
	r, err := c.Resolve(context.Background(), models.ResourceRef{Kind: "artist", ID: "a"}, "albums")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Releases) != 2 || len(r.Tracks) != 1 {
		t.Fatalf("bad aggregation: %+v", r)
	}
}

func TestRejectForeignPagination(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"items":[],"next":"https://evil.invalid/steal"}`)
	}))
	defer s.Close()
	c := NewClient(s.Client(), StaticToken("secret"), nil, "ID")
	c.BaseURL = s.URL
	if _, err := c.pages(context.Background(), s.URL+"/tracks"); err == nil {
		t.Fatal("accepted foreign next URL")
	}
}

func TestClientRejectsForeignRedirect(t *testing.T) {
	var leaked atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Add(1); fmt.Fprint(w, `{"id":"x"}`) }))
	defer target.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer s.Close()
	c := NewClient(s.Client(), StaticToken("private-token"), nil, "ID")
	c.BaseURL = s.URL
	_, err := c.Resolve(context.Background(), models.ResourceRef{Kind: "track", ID: "x"}, "all")
	if err == nil || leaked.Load() != 0 {
		t.Fatalf("redirect contacted foreign origin %d times, err=%v", leaked.Load(), err)
	}
}
func TestRetryAfterOverflowDoesNotCauseImmediateRetries(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "9223372036854775807")
		w.WriteHeader(429)
	}))
	defer s.Close()
	c := NewClient(s.Client(), StaticToken("token"), nil, "ID")
	c.BaseURL = s.URL
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := c.Resolve(ctx, models.ResourceRef{Kind: "track", ID: "x"}, "all")
	if err == nil || calls.Load() != 1 {
		t.Fatalf("requests=%d err=%v", calls.Load(), err)
	}
}
