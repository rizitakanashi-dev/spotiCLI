package spotify

import (
	"context"
	"os"
	"path/filepath"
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
