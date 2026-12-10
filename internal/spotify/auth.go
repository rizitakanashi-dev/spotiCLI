package spotify

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

type Auth struct {
	ClientID     string
	ClientSecret string
	TokenFile    string
	HTTP         *http.Client
	mu           sync.Mutex
	token        *oauth2.Token
}

func NewAuth(home string) *Auth {
	return &Auth{ClientID: os.Getenv("SPOTICLI_SPOTIFY_CLIENT_ID"), ClientSecret: os.Getenv("SPOTICLI_SPOTIFY_CLIENT_SECRET"), TokenFile: filepath.Join(home, "tokens.json"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}
func (a *Auth) oauth() oauth2.Config {
	return oauth2.Config{ClientID: a.ClientID, RedirectURL: "http://127.0.0.1:8898/callback", Scopes: []string{"playlist-read-private", "playlist-read-collaborative"}, Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.spotify.com/authorize", TokenURL: "https://accounts.spotify.com/api/token", AuthStyle: oauth2.AuthStyleInParams}}
}
func (a *Auth) AccessToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ClientID == "" {
		return "", fmt.Errorf("set SPOTICLI_SPOTIFY_CLIENT_ID, then run spoticli auth login")
	}
	if a.token == nil {
		b, err := os.ReadFile(a.TokenFile)
		if err == nil {
			var t oauth2.Token
			if err = json.Unmarshal(b, &t); err != nil {
				return "", fmt.Errorf("invalid token file: %w", err)
			}
			a.token = &t
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	if a.token != nil && a.token.Valid() {
		return a.token.AccessToken, nil
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, a.HTTP)
	if a.token != nil && a.token.RefreshToken != "" {
		cfg := a.oauth()
		t, err := cfg.TokenSource(ctx, a.token).Token()
		if err != nil {
			return "", fmt.Errorf("refresh Spotify token; try auth login: %w", err)
		}
		if t.RefreshToken == "" {
			t.RefreshToken = a.token.RefreshToken
		}
		if err := a.save(t); err != nil {
			return "", err
		}
		return t.AccessToken, nil
	}
	if a.ClientSecret != "" {
		cfg := clientcredentials.Config{ClientID: a.ClientID, ClientSecret: a.ClientSecret, TokenURL: "https://accounts.spotify.com/api/token"}
		t, err := cfg.Token(ctx)
		if err != nil {
			return "", err
		}
		a.token = t
		return t.AccessToken, nil
	}
	return "", fmt.Errorf("not authenticated; run spoticli auth login (PKCE, no client secret needed)")
}
func (a *Auth) save(t *oauth2.Token) error {
	if err := os.MkdirAll(filepath.Dir(a.TokenFile), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(a.TokenFile), ".token-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), a.TokenFile); err != nil {
		return err
	}
	a.token = t
	return nil
}
func (a *Auth) Logout() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token = nil
	err := os.Remove(a.TokenFile)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
func (a *Auth) Login(ctx context.Context, out io.Writer) error {
	if a.ClientID == "" {
		return fmt.Errorf("set SPOTICLI_SPOTIFY_CLIENT_ID first")
	}
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		return err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	verifier := oauth2.GenerateVerifier()
	cfg := a.oauth()
	listener, err := net.Listen("tcp", "127.0.0.1:8898")
	if err != nil {
		return fmt.Errorf("OAuth callback: %w", err)
	}
	type result struct {
		code string
		err  error
	}
	results := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("state") != state {
			http.Error(w, "Invalid OAuth state", 400)
			return
		}
		res := result{code: q.Get("code")}
		if q.Get("error") != "" {
			res.err = fmt.Errorf("Spotify authorization: %s", q.Get("error"))
		}
		if res.code == "" && res.err == nil {
			res.err = fmt.Errorf("missing authorization code")
		}
		select {
		case results <- res:
		default:
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "SpotiCLI authorization received. Return to your terminal.")
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	defer server.Close()
	go func() { _ = server.Serve(listener) }()
	authURL := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
	fmt.Fprintf(out, "Register redirect URI %s in Spotify Dashboard.\nOpen this URL in your browser:\n%s\nWaiting for authorization (5 minutes)...\n", cfg.RedirectURL, authURL)
	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return fmt.Errorf("authorization timed out")
	case res := <-results:
		if res.err != nil {
			return res.err
		}
		ctx = context.WithValue(ctx, oauth2.HTTPClient, a.HTTP)
		t, err := cfg.Exchange(ctx, res.code, oauth2.VerifierOption(verifier))
		if err != nil {
			return err
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.save(t)
	}
}
