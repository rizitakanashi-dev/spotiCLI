package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/config"
	"github.com/rizi/spoticli/internal/downloader"
	"github.com/rizi/spoticli/internal/models"
	"github.com/rizi/spoticli/internal/parser"
	"github.com/rizi/spoticli/internal/storage"
	"github.com/rizi/spoticli/internal/tui/components"
	"github.com/rizi/spoticli/internal/tui/styles"
)

type screen int

const (
	home screen = iota
	loading
	preview
	formatScreen
	queueScreen
	releaseScreen
)

type Resolver interface {
	Resolve(context.Context, models.ResourceRef, string) (models.Resource, error)
}
type resourceMsg struct {
	resource   models.Resource
	err        error
	generation int
}
type queuedMsg struct{ err error }
type tickMsg time.Time
type Model struct {
	cfg                          config.Config
	resolver                     Resolver
	queue                        *downloader.Queue
	store                        *storage.Store
	ctx                          context.Context
	screen                       screen
	input                        textinput.Model
	search                       textinput.Model
	directory                    textinput.Model
	spinner                      spinner.Model
	resource                     models.Resource
	selected                     map[string]bool
	selectedReleases             map[string]bool
	options                      audio.ConversionOptions
	width, height, cursor, field int
	searching, help              bool
	enqueuing                    bool
	helpOffset                   int
	err                          error
	recent                       []storage.Activity
	filter                       int
	loadCancel                   context.CancelFunc
	generation                   int
	notice                       string
}

func New(c config.Config, resolver Resolver, q *downloader.Queue, s *storage.Store) *Model {
	in := textinput.New()
	in.Placeholder = "Paste your Spotify link here..."
	in.CharLimit = 2048
	in.Focus()
	in.Prompt = "> "
	in.PlaceholderStyle = styles.Muted
	in.TextStyle = styles.Text
	search := textinput.New()
	search.Placeholder = "Filter title, artist or album"
	search.Prompt = "/ "
	search.CharLimit = 200
	search.PlaceholderStyle = styles.Muted
	dir := textinput.New()
	dir.SetValue(c.Download.Directory)
	dir.Prompt = ""
	dir.CharLimit = 4096
	dir.TextStyle = styles.Text
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = styles.Accent
	o := audio.ConversionOptions{Format: audio.AudioFormat(c.Download.Format), Codec: "mp3", Bitrate: c.Download.MP3Bitrate}
	if o.Format == audio.FormatM4A {
		o.Codec = c.Download.M4ACodec
		o.Quality = c.Download.M4AQuality
		o.Bitrate = c.Download.M4ABitrate
		if o.Quality == "source" || o.Codec == "alac" {
			o.Bitrate = 0
		}
	}
	m := &Model{cfg: c, resolver: resolver, queue: q, store: s, ctx: context.Background(), input: in, search: search, directory: dir, spinner: sp, options: o, width: 90, height: 30, selected: map[string]bool{}, selectedReleases: map[string]bool{}}
	if s != nil {
		m.recent, _ = s.Recent(m.ctx)
	}
	return m
}
func (m *Model) SetContext(ctx context.Context) { m.ctx = ctx }
func tick() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}
func (m *Model) Init() tea.Cmd {
	if m.cfg.UI.Animations {
		return tea.Batch(textinput.Blink, m.spinner.Tick, tick())
	}
	return tea.Batch(textinput.Blink, tick())
}
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		content := min(msg.Width-2, 108) - 6
		m.input.Width = max(4, content-3)
		m.search.Width = max(4, content-3)
		m.directory.Width = max(4, content-21)
		return m, nil
	case tickMsg:
		return m, tick()
	case resourceMsg:
		if msg.generation != 0 && msg.generation != m.generation {
			return m, nil
		}
		m.err = msg.err
		if msg.err != nil {
			m.screen = home
			m.input.Focus()
			return m, nil
		}
		m.resource = msg.resource
		m.search.SetValue("")
		m.searching = false
		m.filter = 0
		m.screen = preview
		m.cursor = 0
		m.selected = map[string]bool{}
		m.selectedReleases = map[string]bool{}
		for _, t := range m.resource.Tracks {
			m.selected[t.ID] = true
		}
		for _, r := range m.resource.Releases {
			m.selectedReleases[r.ID] = true
		}
		return m, nil
	case queuedMsg:
		m.enqueuing = false
		m.err = msg.err
		if msg.err == nil {
			if m.queue != nil {
				m.queue.Resume()
			}
			m.screen = queueScreen
			m.cursor = 0
		}
		return m, nil
	case tea.KeyMsg:
		k := msg.String()
		if k == "ctrl+c" {
			if m.loadCancel != nil {
				m.loadCancel()
			}
			return m, tea.Quit
		}
		if m.help {
			switch k {
			case "?", "esc":
				m.help = false
			case "up", "k":
				m.helpOffset = max(0, m.helpOffset-1)
			case "down", "j":
				m.helpOffset++
			case "pgdown":
				m.helpOffset += max(1, m.height-10)
			case "pgup":
				m.helpOffset = max(0, m.helpOffset-max(1, m.height-10))
			}
			return m, nil
		}
		if m.enqueuing {
			return m, nil
		}
		if m.screen == home {
			if k == "enter" {
				return m, m.load()
			}
			if k == "?" && m.input.Value() == "" {
				m.help = true
				m.helpOffset = 0
				return m, nil
			}
			if k == "ctrl+q" {
				m.screen = queueScreen
				m.cursor = 0
				return m, nil
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}
		if m.screen == loading {
			if k == "esc" {
				if m.loadCancel != nil {
					m.loadCancel()
				}
				m.generation++
				m.screen = home
				m.input.Focus()
			}
			return m, nil
		}
		if m.searching {
			if k == "esc" || k == "enter" {
				m.searching = false
				m.search.Blur()
				m.cursor = 0
				if k == "esc" {
					m.search.SetValue("")
				}
				return m, nil
			}
			var cmd tea.Cmd
			m.search, cmd = m.search.Update(msg)
			m.cursor = 0
			return m, cmd
		}
		if m.screen == formatScreen && m.field == 5 {
			if k == "tab" || k == "down" {
				m.directory.Blur()
				m.field = 0
				return m, nil
			}
			if k == "up" || k == "shift+tab" {
				m.directory.Blur()
				m.field = 4
				return m, nil
			}
			if k != "esc" && k != "enter" {
				var cmd tea.Cmd
				m.directory, cmd = m.directory.Update(msg)
				return m, cmd
			}
		}
		if k == "?" {
			m.help = true
			m.helpOffset = 0
			return m, nil
		}
		if k == "esc" {
			m.err = nil
			switch m.screen {
			case formatScreen:
				m.screen = preview
			case releaseScreen:
				m.screen = preview
				m.cursor = 0
			case queueScreen, preview:
				m.screen = home
				m.input.Focus()
				if m.store != nil {
					m.recent, _ = m.store.Recent(m.ctx)
				}
			}
			return m, nil
		}
		switch m.screen {
		case preview:
			return m, m.previewKey(k)
		case releaseScreen:
			return m, m.releaseKey(k)
		case formatScreen:
			return m, m.formatKey(k)
		case queueScreen:
			return m, m.queueKey(k)
		}
		return m, nil
	}
	var commands []tea.Cmd
	var cmd tea.Cmd
	if m.screen == home {
		m.input, cmd = m.input.Update(msg)
		commands = append(commands, cmd)
	}
	if m.searching {
		m.search, cmd = m.search.Update(msg)
		commands = append(commands, cmd)
	}
	if m.screen == formatScreen && m.field == 5 {
		m.directory, cmd = m.directory.Update(msg)
		commands = append(commands, cmd)
	}
	if m.cfg.UI.Animations {
		m.spinner, cmd = m.spinner.Update(msg)
		commands = append(commands, cmd)
	}
	return m, tea.Batch(commands...)
}
func (m *Model) load() tea.Cmd {
	ref, err := parser.Parse(m.input.Value())
	if err != nil {
		m.err = err
		return nil
	}
	if m.resolver == nil {
		m.err = fmt.Errorf("Spotify client unavailable")
		return nil
	}
	if m.loadCancel != nil {
		m.loadCancel()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.loadCancel = cancel
	m.generation++
	generation := m.generation
	m.screen = loading
	m.err = nil
	m.input.Blur()
	return func() tea.Msg {
		r, err := m.resolver.Resolve(ctx, ref, "all")
		if err == nil && m.store != nil {
			err = m.store.Record(ctx, r.Name, ref.Kind+" · "+fmt.Sprint(len(r.Tracks))+" tracks")
		}
		return resourceMsg{resource: r, err: err, generation: generation}
	}
}
func (m *Model) visibleTracks() []models.Track {
	query := strings.ToLower(m.search.Value())
	var out []models.Track
	for _, t := range m.resource.Tracks {
		if len(m.resource.Releases) > 0 && !t.InReleases(m.selectedReleases) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(t.Name+" "+strings.Join(t.Artists, " ")+" "+t.Album), query) {
			continue
		}
		out = append(out, t)
	}
	return out
}
func (m *Model) previewKey(k string) tea.Cmd {
	tracks := m.visibleTracks()
	switch k {
	case "up", "k", "shift+tab":
		m.cursor = max(0, m.cursor-1)
	case "down", "j", "tab":
		m.cursor = min(max(0, len(tracks)-1), m.cursor+1)
	case " ":
		if len(tracks) > 0 {
			t := tracks[min(m.cursor, len(tracks)-1)]
			m.selected[t.ID] = !m.selected[t.ID]
		}
	case "a", "A":
		for _, t := range tracks {
			m.selected[t.ID] = true
		}
	case "n", "N":
		for _, t := range tracks {
			m.selected[t.ID] = false
		}
	case "/":
		m.searching = true
		m.search.Focus()
		return textinput.Blink
	case "v", "V":
		if len(m.resource.Releases) > 0 {
			m.screen = releaseScreen
			m.cursor = 0
		}
	case "enter":
		if len(m.chosen()) == 0 {
			m.err = fmt.Errorf("select at least one track")
			return nil
		}
		m.screen = formatScreen
		m.field = 0
		m.err = nil
	case "q", "Q":
		m.screen = queueScreen
		m.cursor = 0
	}
	return nil
}
func (m *Model) chosen() []models.Track {
	var out []models.Track
	for _, t := range m.resource.Tracks {
		if len(m.resource.Releases) > 0 && !t.InReleases(m.selectedReleases) {
			continue
		}
		if m.selected[t.ID] {
			out = append(out, t)
		}
	}
	return out
}
func (m *Model) visibleReleases() []models.Release {
	types := []string{"", "album", "single", "compilation"}
	var out []models.Release
	for _, r := range m.resource.Releases {
		if types[m.filter] == "" || r.Type == types[m.filter] {
			out = append(out, r)
		}
	}
	return out
}
func (m *Model) releaseKey(k string) tea.Cmd {
	releases := m.visibleReleases()
	switch k {
	case "up", "k", "shift+tab":
		m.cursor = max(0, m.cursor-1)
	case "down", "j", "tab":
		m.cursor = min(max(0, len(releases)-1), m.cursor+1)
	case " ":
		if len(releases) > 0 {
			id := releases[min(m.cursor, len(releases)-1)].ID
			m.selectedReleases[id] = !m.selectedReleases[id]
		}
	case "a", "A":
		for _, r := range releases {
			m.selectedReleases[r.ID] = true
		}
	case "n", "N":
		for _, r := range releases {
			m.selectedReleases[r.ID] = false
		}
	case "f", "F":
		m.filter = (m.filter + 1) % 4
		m.cursor = 0
	case "enter":
		m.screen = preview
		m.cursor = 0
	}
	return nil
}
func (m *Model) formatKey(k string) tea.Cmd {
	switch k {
	case "up", "shift+tab":
		m.field = (m.field + 5) % 6
	case "down", "tab":
		m.field = (m.field + 1) % 6
	case "left", "right", " ":
		delta := 1
		if k == "left" {
			delta = -1
		}
		switch m.field {
		case 0:
			if m.options.Format == audio.FormatMP3 {
				m.options = audio.ConversionOptions{Format: audio.FormatM4A, Codec: m.cfg.Download.M4ACodec, Quality: m.cfg.Download.M4AQuality, Bitrate: m.cfg.Download.M4ABitrate}
				if m.options.Codec == "alac" || m.options.Quality == "source" {
					m.options.Bitrate = 0
				}
			} else {
				m.options = audio.ConversionOptions{Format: audio.FormatMP3, Codec: "mp3", Bitrate: m.cfg.Download.MP3Bitrate}
			}
		case 1:
			if m.options.Format == audio.FormatMP3 {
				values := []int{128, 192, 256, 320}
				idx := 0
				for i, v := range values {
					if v == m.options.Bitrate {
						idx = i
					}
				}
				m.options.Bitrate = values[(idx+delta+4)%4]
			}
		case 2:
			if m.options.Format == audio.FormatM4A {
				if m.options.Codec == "aac" {
					m.options.Codec = "alac"
					m.options.Bitrate = 0
				} else {
					m.options.Codec = "aac"
					m.options.Bitrate = 256
					if m.options.Quality == "source" {
						m.options.Bitrate = 0
					}
				}
			}
		case 3:
			if m.options.Format == audio.FormatM4A {
				values := []string{"source", "high", "custom"}
				idx := 0
				for i, v := range values {
					if v == m.options.Quality {
						idx = i
					}
				}
				m.options.Quality = values[(idx+delta+3)%3]
				m.options.Bitrate = 256
				if m.options.Quality == "source" || m.options.Codec == "alac" {
					m.options.Bitrate = 0
				}
			}
		case 4:
			if m.options.Format == audio.FormatM4A && m.options.Codec == "aac" && m.options.Quality != "source" {
				m.options.Bitrate += delta * 32
				if m.options.Bitrate < 64 {
					m.options.Bitrate = 320
				}
				if m.options.Bitrate > 320 {
					m.options.Bitrate = 64
				}
				m.options.Quality = "custom"
			}
		}
	case "enter":
		return m.enqueue()
	}
	if m.field == 5 {
		m.directory.Focus()
		return textinput.Blink
	}
	m.directory.Blur()
	return nil
}
func (m *Model) enqueue() tea.Cmd {
	if err := m.options.Validate(""); err != nil {
		m.err = err
		return nil
	}
	directory := config.Expand(strings.TrimSpace(m.directory.Value()))
	if directory == "" {
		m.err = fmt.Errorf("output directory is empty")
		return nil
	}
	if m.queue == nil {
		m.err = fmt.Errorf("queue unavailable")
		return nil
	}
	items := downloader.NewBatch(m.resource, m.chosen(), directory, m.options, m.cfg.Download.Overwrite)
	r := m.resource
	m.enqueuing = true
	return func() tea.Msg {
		if len(items) == 0 {
			return queuedMsg{err: fmt.Errorf("select at least one track")}
		}
		if err := downloader.SaveResource(r, downloader.OutputFolder(items[0])); err != nil {
			return queuedMsg{err: err}
		}
		return queuedMsg{err: m.queue.Add(items)}
	}
}
func (m *Model) queueKey(k string) tea.Cmd {
	if m.queue == nil {
		return nil
	}
	items := m.queue.Snapshot()
	switch k {
	case "up", "k", "shift+tab":
		m.cursor = max(0, m.cursor-1)
	case "down", "j", "tab":
		m.cursor = min(max(0, len(items)-1), m.cursor+1)
	case "p", "P":
		m.queue.Pause()
		m.notice = "Paused: active files finish; pending tracks wait"
	case "r", "R":
		m.queue.Resume()
		m.notice = "Queue resumed"
	case "t", "T":
		m.err = m.queue.Retry()
		if m.err == nil {
			m.queue.Resume()
		}
	case "x", "X":
		if len(items) > 0 {
			m.err = m.queue.Cancel(items[min(m.cursor, len(items)-1)].ID)
		}
	case "c", "C":
		m.err = m.queue.Cancel("")
	case "d", "D", "delete":
		if len(items) > 0 {
			m.err = m.queue.Remove(items[min(m.cursor, len(items)-1)].ID)
			m.cursor = max(0, min(m.cursor, len(items)-2))
		}
	}
	return nil
}
func displayWidth(s string) int { return ansi.StringWidth(s) }
func clean(s string) string     { return components.Clean(s) }
