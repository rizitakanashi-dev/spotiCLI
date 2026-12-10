package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Download.Format != "mp3" || c.Download.MP3Bitrate != 320 || c.Download.Concurrency != 3 {
		t.Fatalf("bad defaults: %+v", c)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("download:\n  concurrency: 99\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("accepted unbounded concurrency")
	}
}

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if got := Expand("~"); got != home {
		t.Fatalf("got %q want %q", got, home)
	}
}

func TestDefaultHomeUsesXDGConfigDirectory(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	want := filepath.Join(base, "spoticli")
	if got := DefaultHome(); got != want {
		t.Fatalf("config home = %s, want %s", got, want)
	}
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(c.Home)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("config directory permissions: %v %v", info, err)
	}
}
