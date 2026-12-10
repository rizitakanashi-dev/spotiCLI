package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rizi/spoticli/internal/config"
	"github.com/rizi/spoticli/internal/parser"
	"github.com/rizi/spoticli/internal/spotify"
	"github.com/rizi/spoticli/internal/tui"
	"github.com/spf13/cobra"
)

func NewRoot() *cobra.Command {
	var home string
	root := &cobra.Command{Use: "spoticli", Short: "Spotify metadata manager and authorized audio downloader", Version: "0.1.0", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().StringVar(&home, "config-dir", "", "Configuration directory (default: ~/.config/spoticli)")
	load := func() (config.Config, error) { return config.Load(home) }
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return fmt.Errorf("unexpected arguments; paste URLs inside the TUI or use info/download")
		}
		c, err := load()
		if err != nil {
			return err
		}
		a, err := openApp(c)
		if err != nil {
			return err
		}
		defer a.close()
		a.queue.Pause()
		a.queue.Start(cmd.Context())
		m := tui.New(c, a.spotify, a.queue, a.store)
		m.SetContext(cmd.Context())
		_, err = tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(cmd.Context())).Run()
		return err
	}
	for _, name := range []string{"info", "tracks"} {
		name := name
		var filter string
		sub := &cobra.Command{Use: name + " <spotify-url>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := parser.Parse(args[0])
			if err != nil {
				return err
			}
			if err := validateFilter(filter); err != nil {
				return err
			}
			c, err := load()
			if err != nil {
				return err
			}
			a, err := openApp(c)
			if err != nil {
				return err
			}
			defer a.close()
			r, err := a.spotify.Resolve(cmd.Context(), ref, filter)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if name == "tracks" {
				return enc.Encode(r.Tracks)
			}
			return enc.Encode(r)
		}}
		sub.Flags().StringVar(&filter, "filter", "all", "Artist releases: all, albums, singles, compilations")
		root.AddCommand(sub)
	}
	root.AddCommand(downloadCommand(load), queueCommand(load))
	var initConfig bool
	conf := &cobra.Command{Use: "config", Short: "Show configuration or create config.yaml", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		c, err := load()
		if err != nil {
			return err
		}
		path := filepath.Join(c.Home, "config.yaml")
		if initConfig {
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, err = f.WriteString(config.Example)
			ce := f.Close()
			if err != nil {
				return err
			}
			if ce != nil {
				return ce
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Created", path)
			return nil
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Configuration:", path)
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(c)
	}}
	conf.Flags().BoolVar(&initConfig, "init", false, "Create a default config without overwriting existing settings")
	root.AddCommand(conf)
	doctor := &cobra.Command{Use: "doctor", Short: "Inspect local dependencies and credentials", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		c, err := load()
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Config:", c.Home)
		for _, bin := range []string{"ffmpeg", "ffprobe"} {
			path, e := exec.LookPath(bin)
			if e != nil {
				path = "MISSING (install ffmpeg)"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", bin, path)
		}
		for _, key := range []string{"SPOTICLI_SPOTIFY_CLIENT_ID", "SPOTICLI_SPOTIFY_CLIENT_SECRET", "SPOTICLI_JAMENDO_CLIENT_ID"} {
			state := "not set"
			if os.Getenv(key) != "" {
				state = "set"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", key, state)
		}
		state := "not found; run auth login"
		if _, e := os.Stat(filepath.Join(c.Home, "tokens.json")); e == nil {
			state = "present (not validated online)"
		}
		fmt.Fprintln(cmd.OutOrStdout(), "OAuth token:", state)
		fmt.Fprintln(cmd.OutOrStdout(), "Output:", c.Download.Directory)
		fmt.Fprintln(cmd.OutOrStdout(), "Spotify API and audio provider connectivity: not checked")
		return nil
	}}
	root.AddCommand(doctor)
	auth := &cobra.Command{Use: "auth", Short: "Manage Spotify OAuth PKCE login"}
	auth.AddCommand(&cobra.Command{Use: "login", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		c, err := load()
		if err != nil {
			return err
		}
		return spotify.NewAuth(c.Home).Login(cmd.Context(), cmd.OutOrStdout())
	}})
	auth.AddCommand(&cobra.Command{Use: "logout", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		c, err := load()
		if err != nil {
			return err
		}
		return spotify.NewAuth(c.Home).Logout()
	}})
	root.AddCommand(auth)
	return root
}
func validateFilter(s string) error {
	switch s {
	case "all", "albums", "singles", "compilations":
		return nil
	}
	return fmt.Errorf("filter must be all, albums, singles or compilations")
}
