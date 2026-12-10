package audio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rizi/spoticli/internal/models"
)

func response(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r}
}

func TestAudioRejectsInternalDestinations(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "127.1.2.3", "localhost", "localhost.", "service.localhost", "10.0.0.1", "172.16.1.2", "192.168.0.1", "169.254.169.254", "100.100.100.200", "0.0.0.0", "[::1]", "[::ffff:127.0.0.1]", "[fc00::1]", "[fe80::1]", "[ff02::1]"} {
		t.Run(host, func(t *testing.T) {
			calls := 0
			h := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { calls++; return response(r, 200, "secret"), nil })}
			err := downloadHTTP(context.Background(), h, "https://"+host+"/audio", filepath.Join(t.TempDir(), "part"))
			if err == nil || calls != 0 {
				t.Fatalf("internal destination reached: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestAudioRedirectPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		allow        bool
	}{
		{"public HTTPS", "https://1.1.1.1/audio", true},
		{"HTTP downgrade", "http://8.8.8.8/audio", false},
		{"loopback", "https://127.0.0.1/audio", false},
		{"private", "https://192.168.1.1/audio", false},
		{"credentials", "https://user:pass@1.1.1.1/audio", false},
		{"link local", "https://169.254.169.254/audio", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var targets []string
			h := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				targets = append(targets, r.URL.String())
				if len(targets) == 1 {
					resp := response(r, 302, "")
					resp.Header.Set("Location", tc.target)
					return resp, nil
				}
				return response(r, 200, "audio"), nil
			})}
			out := filepath.Join(t.TempDir(), "part")
			err := downloadHTTP(context.Background(), h, "https://8.8.8.8/start", out)
			if tc.allow {
				b, _ := os.ReadFile(out)
				if err != nil || string(b) != "audio" {
					t.Fatalf("%q %v", b, err)
				}
			} else if err == nil || len(targets) != 1 {
				t.Fatalf("redirect reached destination: %v %v", targets, err)
			}
		})
	}
}

func TestAudioRedirectLimitAndCustomPolicy(t *testing.T) {
	calls := 0
	h := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		resp := response(r, 302, "")
		resp.Header.Set("Location", fmt.Sprintf("https://8.8.8.8/%d", calls))
		return resp, nil
	})}
	if err := downloadHTTP(context.Background(), h, "https://8.8.8.8/start", filepath.Join(t.TempDir(), "part")); err == nil || calls != 10 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	calls = 0
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return fmt.Errorf("custom policy") }
	err := downloadHTTP(context.Background(), h, "https://8.8.8.8/start", filepath.Join(t.TempDir(), "part"))
	if err == nil || !strings.Contains(err.Error(), "custom policy") || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

// Use public URL identities with an explicitly trusted transport to reach local TLS fixtures.
func tlsAudioClient(s *httptest.Server) (*http.Client, string) {
	h := s.Client()
	tr := h.Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = tr.TLSClientConfig.Clone()
	tr.TLSClientConfig.ServerName = "127.0.0.1"
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	h.Transport = tr
	return h, "https://8.8.8.8"
}

func TestDialPublicPinsResolvedIPAndRejectsDNSChanges(t *testing.T) {
	resolutions := 0
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		resolutions++
		if resolutions == 1 {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	dials := 0
	dial := func(_ context.Context, _ string, addr string) (net.Conn, error) {
		dials++
		if addr != "8.8.8.8:443" {
			t.Fatalf("unvalidated dial target %s", addr)
		}
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}
	conn, err := dialPublic(context.Background(), "tcp", "audio.example:443", lookup, dial)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if _, err := dialPublic(context.Background(), "tcp", "audio.example:443", lookup, dial); err == nil {
		t.Fatal("DNS change to loopback accepted")
	}
	if dials != 1 || resolutions != 2 {
		t.Fatalf("lookups=%d dials=%d", resolutions, dials)
	}
	mixed := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("10.0.0.1")}, nil
	}
	if _, err := dialPublic(context.Background(), "tcp", "mixed.example:443", mixed, dial); err == nil || dials != 1 {
		t.Fatal("mixed private DNS answer reached dial")
	}
}

func TestPublicIPAllowsOrdinaryPublicCDNAddresses(t *testing.T) {
	for _, value := range []string{"8.8.8.8", "1.1.1.1", "104.16.1.1", "2606:4700::1111", "2001:4860:4860::8888", "192.0.0.9", "192.0.0.10"} {
		if !publicIP(netip.MustParseAddr(value)) {
			t.Errorf("public IP blocked: %s", value)
		}
	}
}

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

func TestHTTPResponseBodiesCloseOnSuccessAndFailure(t *testing.T) {
	for _, status := range []int{200, 403, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			body := &trackedBody{Reader: strings.NewReader("audio")}
			h := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				resp := response(r, status, "audio")
				resp.Body = body
				return resp, nil
			})}
			err := downloadHTTP(context.Background(), h, "https://8.8.8.8/audio", filepath.Join(t.TempDir(), "part"))
			if !body.closed || (err == nil) != (status == 200) {
				t.Fatalf("closed=%v err=%v", body.closed, err)
			}
		})
	}
}

func TestJamendoTLSClientDownloadsAndReportsHTTPError(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			fmt.Fprint(w, `{"headers":{"status":"success","code":0},"results":[{"id":"one","name":"Song","artist_name":"Artist","audiodownload_allowed":true,"audiodownload":"https://8.8.8.8/audio","license_ccurl":"https://creativecommons.org/licenses/by/4.0/"}]}`)
		case "/audio":
			fmt.Fprint(w, "fixture audio")
		default:
			http.Error(w, "failed", 500)
		}
	}))
	defer s.Close()
	h, base := tlsAudioClient(s)
	j := NewJamendo("test", h)
	j.BaseURL = base + "/search"
	cs, err := j.Search(context.Background(), models.Track{Name: "Song", Artists: []string{"Artist"}})
	if err != nil || len(cs) != 1 {
		t.Fatalf("%v %v", cs, err)
	}
	out := filepath.Join(t.TempDir(), "part")
	if err := j.Download(context.Background(), cs[0], out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if string(b) != "fixture audio" {
		t.Fatalf("%q", b)
	}
	cs[0].URL = base + "/error"
	if err := j.Download(context.Background(), cs[0], out); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal(err)
	}
}

func TestHTTPInterruptedDownloadResumes(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"fixed"`)
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Length", "8")
			fmt.Fprint(w, "abcd")
			return
		}
		if r.Header.Get("Range") != "bytes=4-" {
			t.Errorf("Range = %s", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes 4-7/8")
		w.WriteHeader(206)
		fmt.Fprint(w, "efgh")
	}))
	defer s.Close()
	h, base := tlsAudioClient(s)
	out := filepath.Join(t.TempDir(), "part")
	if err := downloadHTTP(context.Background(), h, base, out); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("interruption = %v", err)
	}
	if err := downloadHTTP(context.Background(), h, base, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if string(b) != "abcdefgh" {
		t.Fatalf("%q", b)
	}
}

func TestHTTPCancellationClosesResponse(t *testing.T) {
	cancelled := make(chan struct{})
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "a")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(cancelled)
	}))
	defer s.Close()
	h, base := tlsAudioClient(s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = WithProgress(ctx, func(n, total int64) {
		if n > 0 {
			cancel()
		}
	})
	err := downloadHTTP(ctx, h, base, filepath.Join(t.TempDir(), "part"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("server request context was not cancelled")
	}
}
