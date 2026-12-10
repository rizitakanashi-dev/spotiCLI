package audio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHTTPDownloadResumesWithETag(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=4-" || r.Header.Get("If-Range") != `"version1"` {
			t.Errorf("invalid resume request %v", r.Header)
		}
		w.Header().Set("ETag", `"version1"`)
		w.Header().Set("Content-Range", "bytes 4-7/8")
		w.WriteHeader(206)
		fmt.Fprint(w, "efgh")
	}))
	defer s.Close()
	client, sourceURL := tlsAudioClient(s)
	out := filepath.Join(t.TempDir(), "download.part")
	os.WriteFile(out, []byte("abcd"), 0600)
	os.WriteFile(out+".etag", []byte(`"version1"`), 0600)
	var received, total int64
	ctx := WithProgress(context.Background(), func(n, t int64) { received, total = n, t })
	if err := downloadHTTP(ctx, client, sourceURL, out); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if string(got) != "abcdefgh" || received != 8 || total != 8 {
		t.Fatalf("%q %d/%d", got, received, total)
	}
}

func TestHTTPResumeRestartsWhenRangeIgnored(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "replacement") }))
	defer s.Close()
	client, sourceURL := tlsAudioClient(s)
	out := filepath.Join(t.TempDir(), "download.part")
	os.WriteFile(out, []byte("old"), 0600)
	os.WriteFile(out+".etag", []byte(`"old"`), 0600)
	if err := downloadHTTP(context.Background(), client, sourceURL, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if string(b) != "replacement" {
		t.Fatalf("corrupt restart %q", b)
	}
}

func TestHTTPRejectsChangedResumeETag(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"changed"`)
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.WriteHeader(206)
		fmt.Fprint(w, "new")
	}))
	defer s.Close()
	client, sourceURL := tlsAudioClient(s)
	out := filepath.Join(t.TempDir(), "download.part")
	os.WriteFile(out, []byte("old"), 0600)
	os.WriteFile(out+".etag", []byte(`"old"`), 0600)
	if err := downloadHTTP(context.Background(), client, sourceURL, out); err == nil {
		t.Fatal("accepted mismatched entity")
	}
	b, _ := os.ReadFile(out)
	if string(b) != "old" {
		t.Fatal("partial source was corrupted")
	}
}

func TestHTTPRejectsIncompleteResumeRange(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"version1"`)
		w.Header().Set("Content-Range", "bytes 4-5/8")
		w.WriteHeader(206)
		fmt.Fprint(w, "ef")
	}))
	defer s.Close()
	client, sourceURL := tlsAudioClient(s)
	out := filepath.Join(t.TempDir(), "download.part")
	os.WriteFile(out, []byte("abcd"), 0600)
	os.WriteFile(out+".etag", []byte(`"version1"`), 0600)
	if err := downloadHTTP(context.Background(), client, sourceURL, out); err == nil {
		t.Fatal("incomplete range reported as a successful full download")
	}
}

func TestHTTPResumeUsesRangeTotalWithChunkedBody(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"version1"`)
		w.Header().Set("Content-Range", "bytes 4-7/8")
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		fmt.Fprint(w, "efgh")
	}))
	defer s.Close()
	client, sourceURL := tlsAudioClient(s)
	out := filepath.Join(t.TempDir(), "download.part")
	os.WriteFile(out, []byte("abcd"), 0600)
	os.WriteFile(out+".etag", []byte(`"version1"`), 0600)
	var received, total int64
	ctx := WithProgress(context.Background(), func(n, t int64) { received, total = n, t })
	if err := downloadHTTP(ctx, client, sourceURL, out); err != nil {
		t.Fatal(err)
	}
	if received != 8 || total != 8 {
		t.Fatalf("incorrect progress for chunked resume: %d/%d", received, total)
	}
}

func TestHTTPResumeRestartsAfterUnsatisfiableRange(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			w.Header().Set("Content-Range", "bytes */4")
			w.WriteHeader(416)
			return
		}
		fmt.Fprint(w, "new!")
	}))
	defer s.Close()
	client, sourceURL := tlsAudioClient(s)
	out := filepath.Join(t.TempDir(), "download.part")
	os.WriteFile(out, []byte("old-data"), 0600)
	os.WriteFile(out+".etag", []byte(`"old"`), 0600)
	if err := downloadHTTP(context.Background(), client, sourceURL, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if string(b) != "new!" {
		t.Fatalf("restart did not replace obsolete partial data: %q", b)
	}
}
