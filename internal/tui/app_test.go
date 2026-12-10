package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rizi/spoticli/internal/config"
	"github.com/rizi/spoticli/internal/downloader"
	"github.com/rizi/spoticli/internal/models"
	"github.com/rizi/spoticli/internal/storage"
)

func TestEnqueueAndQueueControls(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	c.Download.Directory = t.TempDir()
	s, err := storage.Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q, err := downloader.NewQueue(s, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	q.Pause()
	m := New(c, nil, q, s)
	m.Update(resourceMsg{resource: models.Resource{Ref: models.ResourceRef{Kind: "album", ID: "album"}, Name: "Fixtures", Tracks: []models.Track{{ID: "track", Name: "Tone"}}}})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no enqueue command")
	}
	m.Update(cmd())
	if m.screen != queueScreen || q.Paused() || len(q.Snapshot()) != 1 {
		t.Fatal("enqueue did not activate queue")
	}
	m.Update(key("P"))
	if !q.Paused() {
		t.Fatal("pause failed")
	}
	m.Update(key("R"))
	if q.Paused() {
		t.Fatal("resume failed")
	}
	m.Update(key("X"))
	if q.Snapshot()[0].Status != downloader.Cancelled {
		t.Fatal("cancel selected failed")
	}
	m.Update(key("T"))
	if q.Snapshot()[0].Status != downloader.Pending {
		t.Fatal("retry failed")
	}
	m.Update(key("C"))
	if q.Snapshot()[0].Status != downloader.Cancelled {
		t.Fatal("cancel all failed")
	}
	m.Update(key("D"))
	if len(q.Snapshot()) != 0 {
		t.Fatal("remove failed")
	}
	rows, err := s.Load(context.Background())
	if err != nil || len(rows) != 0 {
		t.Fatal("queue removal not persisted")
	}
}

func key(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
func TestNavigationAndFormatSelection(t *testing.T) {
	c, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(c, nil, nil, nil)
	m.input.SetValue("bad")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.err == nil || m.screen != home {
		t.Fatal("invalid URL did not stay home")
	}
	m.Update(resourceMsg{resource: models.Resource{Ref: models.ResourceRef{Kind: "album", ID: "a"}, Name: "Album", Tracks: []models.Track{{ID: "a", Name: "One"}, {ID: "b", Name: "Two"}}}})
	if m.screen != preview {
		t.Fatal("preview not shown")
	}
	m.Update(key("n"))
	m.Update(key(" "))
	if !m.selected["a"] || m.selected["b"] {
		t.Fatal("selection routing failed")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != formatScreen {
		t.Fatal("format not shown")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.options.Format != "m4a" {
		t.Fatal("format did not change")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != preview {
		t.Fatal("back failed")
	}
	m.Update(key("/"))
	m.Update(key("Two"))
	if !m.searching || len(m.visibleTracks()) != 1 {
		t.Fatal("search failed")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(key("?"))
	if !m.help {
		t.Fatal("help failed")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.help {
		t.Fatal("help did not close")
	}
}
func TestResponsiveAndEmptyStates(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	m := New(c, nil, nil, nil)
	for _, w := range []int{24, 40, 80, 120} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		v := m.View()
		if !strings.Contains(v, "SpotiCLI") {
			t.Fatal("missing identity")
		}
		for _, line := range strings.Split(v, "\n") {
			if displayWidth(line) > w {
				t.Fatalf("width %d overflow %d: %q", w, displayWidth(line), line)
			}
		}
	}
}

func TestErrorRemainsVisibleAndFooterFits(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	m := New(c, nil, nil, nil)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.input.SetValue("invalid")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	v := m.View()
	if !strings.Contains(v, "open.spotify.com") || !strings.Contains(v, "Ctrl+C Quit") {
		t.Fatalf("error or footer clipped:\n%s", v)
	}
}

func TestArtistReleaseSelectionAfterDedup(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	m := New(c, nil, nil, nil)
	m.Update(resourceMsg{resource: models.Resource{Ref: models.ResourceRef{Kind: "artist"}, Releases: []models.Release{{ID: "standard"}, {ID: "deluxe"}}, Tracks: models.Deduplicate([]models.Track{{ID: "a", AlbumID: "standard", ISRC: "same"}, {ID: "b", AlbumID: "deluxe", ISRC: "same"}})}})
	m.selectedReleases["standard"] = false
	if len(m.chosen()) != 1 {
		t.Fatal("selecting deluxe lost shared recording")
	}
}

func TestLargeTerminalKeepsInputVisibleAndFooterClosed(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	m := New(c, nil, nil, nil)
	m.Update(tea.WindowSizeMsg{Width: 180, Height: 30})
	m.input.SetValue(strings.Repeat("x", 160))
	view := m.View()
	lines := strings.Split(view, "\n")
	if !strings.Contains(lines[len(lines)-1], "┘") {
		t.Fatalf("bottom border clipped:\n%s", view)
	}
	if m.input.Width > 100 {
		t.Fatalf("input width %d exceeds content", m.input.Width)
	}
}

func TestFormatFocusedDirectoryVisibleInShortTerminal(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	m := New(c, nil, nil, nil)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
	m.screen = formatScreen
	for range 5 {
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
	}
	if !strings.Contains(m.View(), "Output directory:") {
		t.Fatalf("focused directory is clipped:\n%s", m.View())
	}
}

func TestEnqueueCannotSubmitBatchTwice(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	c.Download.Directory = t.TempDir()
	s, err := storage.Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q, err := downloader.NewQueue(s, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	m := New(c, nil, q, s)
	m.Update(resourceMsg{resource: models.Resource{Ref: models.ResourceRef{Kind: "album", ID: "album"}, Name: "Fixtures", Tracks: []models.Track{{ID: "a", Name: "Tone"}}}})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, first := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, second := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if first == nil {
		t.Fatal("first enqueue was not submitted")
	}
	if second != nil {
		t.Fatal("second Enter started a duplicate enqueue")
	}
	m.Update(first())
	if len(q.Snapshot()) != 1 {
		t.Fatal("wrong number of queued items")
	}
}

func TestQueueSelectedErrorVisibleInShortTerminal(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	s, err := storage.Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Save(context.Background(), "a", downloader.Item{ID: "a", Track: models.Track{Name: "Tone"}, Status: downloader.Failed, Error: "source connection failed", Stage: "Failed"})
	q, err := downloader.NewQueue(s, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	m := New(c, nil, q, s)
	m.screen = queueScreen
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
	if !strings.Contains(m.View(), "source connection failed") {
		t.Fatalf("queue failure hidden:\n%s", m.View())
	}
}

func TestHelpScrollReachesLastLine(t *testing.T) {
	c, _ := config.Load(t.TempDir())
	m := New(c, nil, nil, nil)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
	m.Update(key("?"))
	for range 30 {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	if !strings.Contains(m.View(), "Pause lets active files finish") {
		t.Fatalf("help cannot be scrolled:\n%s", m.View())
	}
}
