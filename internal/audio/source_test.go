package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rizi/spoticli/internal/models"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestManifestPermissionAndLocalDownload(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "original.wav")
	if err := os.WriteFile(src, []byte("owned test bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	entries := []ManifestEntry{{SpotifyID: "a", Path: src, License: "CC0-1.0", DownloadAllowed: true}, {SpotifyID: "b", Path: src, License: "CC0-1.0", DownloadAllowed: false}}
	b, _ := json.Marshal(entries)
	path := filepath.Join(dir, "sources.json")
	os.WriteFile(path, b, 0600)
	m, err := NewManifest(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := m.Search(context.Background(), models.Track{ID: "a"})
	if err != nil || len(cs) != 1 {
		t.Fatalf("%v %v", cs, err)
	}
	out := filepath.Join(dir, "out")
	if err := m.Download(context.Background(), cs[0], out); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if string(got) != "owned test bytes" {
		t.Fatal("incorrect bytes")
	}
	cs, err = m.Search(context.Background(), models.Track{ID: "b"})
	if err != nil || len(cs) != 0 {
		t.Fatal("unlicensed candidate exposed")
	}
}
func TestJamendoRejectsDisallowedAndDifferentRecording(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"headers":{"status":"success","code":0},"results":[{"id":"1","name":"Song","artist_name":"Artist","duration":120,"audiodownload_allowed":false,"audiodownload":"https://example.com/audio","license_ccurl":"https://creativecommons.org/licenses/by/4.0/"},{"id":"2","name":"Song Live","artist_name":"Artist","duration":120,"audiodownload_allowed":true,"audiodownload":"https://example.com/audio","license_ccurl":"https://creativecommons.org/licenses/by/4.0/"},{"id":"3","name":"Song","artist_name":"Artist","duration":120,"audiodownload_allowed":true,"audiodownload":"https://example.com/audio","license_ccurl":"https://creativecommons.org/licenses/by/4.0/"}]}`)
	}))
	defer s.Close()
	j := NewJamendo("test", s.Client())
	j.BaseURL = s.URL
	cs, err := j.Search(context.Background(), models.Track{Name: "Song", Artists: []string{"Artist"}, DurationMS: 120000})
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].ID != "3" {
		t.Fatalf("wrong matching: %+v", cs)
	}
}

func TestJamendoUsesProvidedHTTPClientForSearchAndDownload(t *testing.T) {
	var paths []string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		var body string
		status := http.StatusOK
		switch r.URL.Path {
		case "/search":
			body = `{"headers":{"status":"success","code":0},"results":[{"id":"track-1","name":"Song","artist_name":"Artist","duration":120,"audiodownload_allowed":true,"audiodownload":"https://8.8.8.8/audio","license_ccurl":"https://creativecommons.org/licenses/by/4.0/"}]}`
		case "/audio":
			body = "audio bytes"
		default:
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
	})
	h := &http.Client{Transport: transport}
	j := NewJamendo("client", h)
	j.BaseURL = "https://8.8.8.8/search"
	candidates, err := j.Search(context.Background(), models.Track{Name: "Song", Artists: []string{"Artist"}, DurationMS: 120000})
	if err != nil || len(candidates) != 1 {
		t.Fatalf("Search() = %v, %v", candidates, err)
	}
	out := filepath.Join(t.TempDir(), "audio.part")
	if err := j.Download(context.Background(), candidates[0], out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil || string(b) != "audio bytes" {
		t.Fatalf("download body %q, %v", b, err)
	}
	if len(paths) != 2 || paths[0] != "/search" || paths[1] != "/audio" {
		t.Fatalf("custom transport not shared across operations: %v", paths)
	}
}

func TestJamendoSearchReturnsContextCancellation(t *testing.T) {
	h := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() })}
	j := NewJamendo("client", h)
	j.BaseURL = "https://8.8.8.8/search"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := j.Search(ctx, models.Track{Name: "Song", Artists: []string{"Artist"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Search error = %v, want context.Canceled", err)
	}
}

func TestManifestAmbiguityDoesNotDownloadOrFallback(t *testing.T) {
	m := &Manifest{Entries: []ManifestEntry{
		{SpotifyID: "track", Path: "/one.wav", License: "CC0", DownloadAllowed: true},
		{SpotifyID: "track", Path: "/two.wav", License: "CC0", DownloadAllowed: true},
	}}
	_, err := (SourceSet{Sources: []AudioSource{m, staticSource{candidates: []AudioCandidate{{ID: "fallback"}}}}}).Search(context.Background(), models.Track{ID: "track"})
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("error = %v", err)
	}
}

type staticSource struct{ candidates []AudioCandidate }

func (s staticSource) Search(context.Context, models.Track) ([]AudioCandidate, error) {
	return s.candidates, nil
}
func (s staticSource) Download(context.Context, AudioCandidate, string) error { return nil }

func TestSourceSetPreservesExplicitManifestPriority(t *testing.T) {
	first := AudioCandidate{ID: "manifest", Provider: "manifest", URL: "/owned.flac", License: "CC0", DownloadAllowed: true}
	second := AudioCandidate{ID: "jamendo", Provider: "jamendo", URL: "https://8.8.8.8/audio", License: "CC-BY", DownloadAllowed: true}
	cs, err := (SourceSet{Sources: []AudioSource{
		staticSource{candidates: []AudioCandidate{first}},
		staticSource{candidates: []AudioCandidate{second}},
	}}).Search(context.Background(), models.Track{ID: "track"})
	if err != nil || len(cs) != 1 || cs[0].ID != "manifest" {
		t.Fatalf("Search() = %v, %v; expected explicit manifest mapping", cs, err)
	}
}
