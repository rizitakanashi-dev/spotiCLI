package audio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rizi/spoticli/internal/models"
)

var ErrUnavailable = errors.New("no authorized audio source available")
var ErrAmbiguous = errors.New("ambiguous authorized audio sources; provide one explicit licensed manifest mapping")

type AudioCandidate struct {
	ID              string `json:"id"`
	Provider        string `json:"provider"`
	URL             string `json:"url"`
	License         string `json:"license"`
	Attribution     string `json:"attribution"`
	DownloadAllowed bool   `json:"download_allowed"`
}
type AudioSource interface {
	Search(context.Context, models.Track) ([]AudioCandidate, error)
	Download(context.Context, AudioCandidate, string) error
}

func (c AudioCandidate) Valid() bool {
	if !c.DownloadAllowed || strings.TrimSpace(c.License) == "" || c.Provider == "" || c.URL == "" {
		return false
	}
	if c.Provider == "manifest" && filepath.IsAbs(c.URL) {
		return true
	}
	u, err := url.Parse(c.URL)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

type progressKey struct{}
type ProgressFunc func(received, total int64)

func WithProgress(ctx context.Context, f ProgressFunc) context.Context {
	return context.WithValue(ctx, progressKey{}, f)
}
func progress(ctx context.Context, n, total int64) {
	if f, ok := ctx.Value(progressKey{}).(ProgressFunc); ok {
		f(n, total)
	}
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

type countReader struct {
	ctx      context.Context
	r        io.Reader
	n, total int64
}

func (r *countReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.n += int64(n)
	progress(r.ctx, r.n, r.total)
	return n, err
}

type SourceSet struct{ Sources []AudioSource }

func (s SourceSet) Search(ctx context.Context, t models.Track) ([]AudioCandidate, error) {
	var errs []error
	for _, src := range s.Sources {
		cs, err := src.Search(ctx, t)
		if err != nil {
			if errors.Is(err, ErrAmbiguous) || ctx.Err() != nil {
				return nil, err
			}
			errs = append(errs, err)
			continue
		}
		if len(cs) > 0 {
			return cs, nil
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return nil, nil
}
func (s SourceSet) Download(ctx context.Context, c AudioCandidate, out string) error {
	for _, src := range s.Sources {
		switch v := src.(type) {
		case *Manifest:
			if c.Provider == "manifest" {
				return v.Download(ctx, c, out)
			}
		case *Jamendo:
			if c.Provider == "jamendo" {
				return v.Download(ctx, c, out)
			}
		}
	}
	return ErrUnavailable
}

func downloadHTTP(ctx context.Context, h *http.Client, raw, out string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("audio source must use an HTTPS URL")
	}
	if h == nil {
		h = defaultAudioClient
	}
	if err := validateAudioURL(u); err != nil {
		return err
	}
	client := *h
	if client.Timeout == 0 {
		client.Timeout = defaultAudioClient.Timeout
	}
	transport := client.Transport
	if transport == nil {
		transport = defaultAudioTransport
	}
	client.Transport = audioTransport{base: transport}
	previous := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		if err := validateAudioURL(req.URL); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	var offset int64
	etagPath := out + ".etag"
	etag, _ := os.ReadFile(etagPath)
	if info, e := os.Stat(out); e == nil && len(etag) > 0 {
		offset = info.Size()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		req.Header.Set("If-Range", string(etag))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 {
		resp.Body.Close()
		if err := os.Remove(etagPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return downloadHTTP(ctx, h, raw, out)
	}
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		return fmt.Errorf("audio source HTTP %d", resp.StatusCode)
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	total := resp.ContentLength
	expected := resp.ContentLength
	if resp.StatusCode == 206 {
		start, end, size, valid := parseRange(resp.Header.Get("Content-Range"))
		if offset == 0 || !valid || start != offset || end != size-1 {
			return fmt.Errorf("invalid HTTP resume range")
		}
		expected = end - start + 1
		if resp.ContentLength >= 0 && resp.ContentLength != expected {
			return fmt.Errorf("HTTP resume length does not match byte range")
		}
		if resp.Header.Get("ETag") != string(etag) {
			return fmt.Errorf("source changed during resume")
		}
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		total = size
	} else {
		offset = 0
		if total < 0 {
			total = 0
		}
	}
	if value := resp.Header.Get("ETag"); value != "" && !strings.HasPrefix(value, "W/") {
		if err := os.WriteFile(etagPath, []byte(value), 0600); err != nil {
			return err
		}
	} else {
		_ = os.Remove(etagPath)
	}
	f, err := os.OpenFile(out, flags, 0600)
	if err != nil {
		return err
	}
	reader := &countReader{ctx: ctx, r: contextReader{ctx: ctx, r: resp.Body}, n: offset, total: total}
	n, err := io.Copy(f, reader)
	if err == nil && expected >= 0 && n != expected {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		_ = os.Remove(etagPath)
	}
	return err
}

func parseRange(value string) (start, end, total int64, valid bool) {
	if !strings.HasPrefix(value, "bytes ") {
		return
	}
	rangePart, totalPart, ok := strings.Cut(strings.TrimPrefix(value, "bytes "), "/")
	if !ok {
		return
	}
	startPart, endPart, ok := strings.Cut(rangePart, "-")
	if !ok {
		return
	}
	var err error
	if start, err = strconv.ParseInt(startPart, 10, 64); err != nil {
		return
	}
	if end, err = strconv.ParseInt(endPart, 10, 64); err != nil {
		return
	}
	if total, err = strconv.ParseInt(totalPart, 10, 64); err != nil {
		return
	}
	valid = start >= 0 && end >= start && total > end
	return
}
