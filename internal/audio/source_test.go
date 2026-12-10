package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/rizi/spoticli/internal/models"
)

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
