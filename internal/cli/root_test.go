package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCLIRejectsInvalidFlagsBeforeNetwork(t *testing.T) {
	for _, args := range [][]string{
		{"download", "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC", "--format", "wav"},
		{"download", "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC", "--bitrate", "123"},
		{"download", "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC", "--format", "m4a", "--codec", "mp3"},
		{"download", "bad-url"},
	} {
		root := NewRoot()
		buf := new(bytes.Buffer)
		root.SetOut(buf)
		root.SetErr(buf)
		root.SetArgs(append([]string{"--config-dir", t.TempDir()}, args...))
		err := root.ExecuteContext(context.Background())
		if err == nil {
			t.Fatalf("accepted %v", args)
		}
		if strings.Contains(err.Error(), "authenticated") || strings.Contains(err.Error(), "CLIENT_ID") {
			t.Fatalf("network/auth before validation: %v", err)
		}
	}
}
func TestConfigAndDoctor(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"config", "--init"}, {"config"}, {"doctor"}} {
		root := NewRoot()
		buf := new(bytes.Buffer)
		root.SetOut(buf)
		root.SetErr(buf)
		root.SetArgs(append([]string{"--config-dir", dir}, args...))
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		if buf.Len() == 0 {
			t.Fatal("empty output")
		}
	}
}
