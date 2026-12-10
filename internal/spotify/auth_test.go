package spotify

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestAuthPersistsPrivateTokenAndLogsOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	auth := &Auth{ClientID: "client", TokenFile: path}
	if err := auth.save(&oauth2.Token{AccessToken: "offline-token", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("token permissions", err)
	}
	restored := &Auth{ClientID: "client", TokenFile: path}
	token, err := restored.AccessToken(context.Background())
	if err != nil || token != "offline-token" {
		t.Fatal("token not restored", err)
	}
	if err := restored.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("token not deleted")
	}
}

type authTransport func(*http.Request) (*http.Response, error)

func (f authTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAuthRefreshPersistsAndReusesToken(t *testing.T) {
	var calls atomic.Int32
	a := &Auth{ClientID: "client", TokenFile: filepath.Join(t.TempDir(), "tokens.json")}
	a.HTTP = &http.Client{Transport: authTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "saved-refresh" {
			t.Errorf("refresh form = %v", r.Form)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"new-access","token_type":"Bearer","expires_in":3600}`))}, nil
	})}
	if err := a.save(&oauth2.Token{AccessToken: "expired", RefreshToken: "saved-refresh", Expiry: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		token, err := a.AccessToken(context.Background())
		if err != nil || token != "new-access" {
			t.Fatalf("token = %s %v", token, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("refresh requests = %d", calls.Load())
	}
	restored := &Auth{ClientID: "client", TokenFile: a.TokenFile}
	if token, err := restored.AccessToken(context.Background()); err != nil || token != "new-access" {
		t.Fatalf("persisted token = %s %v", token, err)
	}
	b, err := os.ReadFile(a.TokenFile)
	if err != nil || !strings.Contains(string(b), "saved-refresh") {
		t.Fatalf("refresh token lost: %s %v", b, err)
	}
}

type loginWriter struct{ urls chan string }

func (w loginWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(string(p), "\n") {
		if strings.HasPrefix(line, "https://accounts.spotify.com/authorize?") {
			w.urls <- line
		}
	}
	return len(p), nil
}

func TestLoginPKCEStateAndLoopbackCallback(t *testing.T) {
	a := &Auth{ClientID: "client", TokenFile: filepath.Join(t.TempDir(), "tokens.json")}
	challenge := make(chan string, 1)
	a.HTTP = &http.Client{Transport: authTransport(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		want := <-challenge
		if r.Form.Get("code") != "authorized-code" || oauth2.S256ChallengeFromVerifier(r.Form.Get("code_verifier")) != want {
			return nil, fmt.Errorf("PKCE exchange did not match challenge")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"authorized","token_type":"Bearer","expires_in":3600}`))}, nil
	})}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	urls := make(chan string, 1)
	result := make(chan error, 1)
	go func() { result <- a.Login(ctx, loginWriter{urls}) }()
	var authURL string
	select {
	case authURL = <-urls:
	case err := <-result:
		t.Fatalf("login startup: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || len(q.Get("state")) < 32 || q.Get("redirect_uri") != "http://127.0.0.1:8898/callback" {
		t.Fatalf("authorization params %v", q)
	}
	challenge <- q.Get("code_challenge")
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	for _, state := range []string{"wrong-state", q.Get("state")} {
		resp, err := client.Get(q.Get("redirect_uri") + "?code=authorized-code&state=" + url.QueryEscape(state))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if state == "wrong-state" && resp.StatusCode != 400 {
			t.Fatalf("wrong state returned %d", resp.StatusCode)
		}
		if state != "wrong-state" && resp.StatusCode != 200 {
			t.Fatalf("valid state returned %d", resp.StatusCode)
		}
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if token, err := a.AccessToken(ctx); err != nil || token != "authorized" {
		t.Fatalf("login token %s %v", token, err)
	}
}
