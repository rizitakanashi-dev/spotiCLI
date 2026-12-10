package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/downloader"
	"github.com/rizi/spoticli/internal/tui/components"
	"github.com/rizi/spoticli/internal/tui/styles"
)

func (m *Model) View() string {
	if m.width < 24 || m.height < 12 {
		return components.Clip("SpotiCLI\nResize terminal to at least 24×12", max(1, m.width))
	}
	w := min(m.width-2, 108)
	inner := w - 6
	var body, hints string
	title := styles.Accent.Render("SpotiCLI") + styles.Muted.Render("  v0.1.0")
	if m.help {
		body = m.helpView()
		hints = "↑↓ Scroll help   Esc Close help"
	} else {
		switch m.screen {
		case home:
			body = m.homeView()
			hints = "Enter Continue   Ctrl+Q Queue   ? Help"
		case loading:
			indicator := "…"
			if m.cfg.UI.Animations {
				indicator = m.spinner.View()
			}
			body = "\n" + indicator + " Fetching Spotify metadata\n\nPagination and artist catalogs may take a while.\n\nEsc Cancel request"
			hints = "Esc Back"
		case preview:
			body = m.previewView(inner)
			hints = "↑↓ Move  Space Toggle  A All  N None\nEnter Format  / Search  V Releases  Q Queue"
		case formatScreen:
			body = m.formatView()
			hints = "↑↓ Field  ←→ Change  Enter Add to queue"
			if m.enqueuing {
				hints = "Saving batch to queue…"
			}
		case queueScreen:
			body = m.queueView(inner)
			hints = "P Pause  R Resume  T Retry  X Cancel item\nC Cancel all  D Remove  Esc Home"
		case releaseScreen:
			body = m.releaseView()
			hints = "Space Toggle  A All  N None  F Filter\nEnter Apply selection  Esc Back"
		}
	}
	lines := strings.Split(body, "\n")
	footer := strings.Split(hints+"\n? Help   Ctrl+C Quit", "\n")
	for i, line := range footer {
		footer[i] = components.Clip(line, inner)
	}
	available := max(1, m.height-8-len(footer))
	if m.err != nil {
		available = max(1, available-1)
	}
	if len(lines) > available {
		start := 0
		if m.help {
			start = min(m.helpOffset, len(lines)-available)
		} else {
			for i, line := range lines {
				if strings.HasPrefix(components.Clean(ansi.Strip(line)), "> ") {
					start = max(0, i-available+1)
					break
				}
			}
		}
		lines = lines[start : start+available]
	}
	if m.err != nil {
		lines = append([]string{styles.Error.Render("Error: " + clean(m.err.Error()))}, lines...)
		available++
	}
	for i, line := range lines {
		lines[i] = components.Clip(line, inner)
	}
	body = strings.Join(lines, "\n")
	body = lipgloss.NewStyle().Height(available).Render(body)
	content := title + "\n" + styles.Muted.Render(strings.Repeat("─", inner)) + "\n" + body + "\n" + styles.Muted.Render(strings.Repeat("─", inner)) + "\n" + styles.Muted.Render(strings.Join(footer, "\n"))
	out := styles.Border.Width(w - 2).Render(styles.Text.Render(content))
	outLines := strings.Split(out, "\n")
	for i, line := range outLines {
		outLines[i] = components.Clip(line, m.width)
	}
	if len(outLines) > m.height {
		outLines = outLines[:m.height]
	}
	return strings.Join(outLines, "\n")
}
func (m *Model) homeView() string {
	s := "Music Library Manager\n\nSpotify URL\n\n" + m.input.View() + "\n\nSupported Resources\nTrack · Playlist · Album · Artist\n\nRecent Activity\n"
	if len(m.recent) == 0 {
		s += styles.Muted.Render("No recent activity")
	} else {
		for _, a := range m.recent {
			s += clean(a.Title) + "  " + styles.Muted.Render(clean(a.Detail)) + "\n"
		}
	}
	return s
}
func (m *Model) previewView(w int) string {
	r := m.resource
	heading := strings.ToUpper(r.Ref.Kind) + " / " + clean(r.Name) + "\n"
	meta := strings.Join(r.Artists, ", ")
	if r.Owner != "" {
		meta = "Owner: " + r.Owner
	}
	if r.ReleaseDate != "" {
		meta += " · " + r.ReleaseDate
	}
	heading += clean(meta) + "\n"
	heading += fmt.Sprintf("%d available / %d reported · %d selected\n", len(r.Tracks), r.Total, len(m.chosen()))
	if r.Artwork != "" {
		heading += "Artwork: " + clean(r.Artwork) + "\n"
	}
	if r.Warning != "" {
		heading += styles.Muted.Render(clean(r.Warning)) + "\n"
	}
	if m.searching {
		heading += m.search.View() + "\n"
	} else if m.search.Value() != "" {
		heading += "Filter: " + clean(m.search.Value()) + "\n"
	}
	heading += "\nTRACKS\n"
	tracks := m.visibleTracks()
	if len(tracks) == 0 {
		return heading + "No matching tracks"
	}
	rows := max(1, m.height-22)
	start := max(0, m.cursor-rows+1)
	end := min(len(tracks), start+rows)
	for n := start; n < end; n++ {
		t := tracks[n]
		mark := "[ ]"
		if m.selected[t.ID] {
			mark = "[x]"
		}
		prefix := "  "
		if n == m.cursor {
			prefix = "> "
		}
		name := clean(t.Name)
		artist := clean(strings.Join(t.Artists, ", "))
		line := prefix + mark + " " + name
		if w >= 60 {
			nw := max(10, w/2-10)
			aw := max(8, w-nw-20)
			line = fmt.Sprintf("%s%s %02d  %-*s %-*s %s", prefix, mark, n+1, nw, components.Clip(name, nw), aw, components.Clip(artist, aw), components.Duration(t.DurationMS))
		} else {
			line += " · " + artist
		}
		if n == m.cursor {
			line = styles.Accent.Render(line)
		}
		heading += line + "\n"
	}
	heading += styles.Muted.Render(fmt.Sprintf("Rows %d–%d of %d", start+1, end, len(tracks)))
	return heading
}
func (m *Model) formatView() string {
	labels := []string{"Format", "MP3 bitrate", "M4A codec", "M4A quality", "AAC bitrate", "Output directory"}
	values := []string{strings.ToUpper(string(m.options.Format)), fmt.Sprintf("%d kbps", m.options.Bitrate), m.options.Codec, m.options.Quality, fmt.Sprintf("%d kbps", m.options.Bitrate), clean(m.directory.Value())}
	if m.options.Format == audio.FormatMP3 {
		values[2] = "n/a"
		values[3] = "n/a"
		values[4] = "n/a"
	} else {
		values[1] = "n/a"
		if m.options.Quality == "source" || m.options.Codec == "alac" {
			values[4] = "source-dependent"
		}
	}
	out := fmt.Sprintf("OUTPUT CONFIGURATION\n\n%d tracks in this batch\n\n", len(m.chosen()))
	for i, label := range labels {
		prefix := "  "
		value := values[i]
		if i == m.field {
			prefix = "> "
			if i == 5 {
				value = m.directory.View()
			}
		}
		line := prefix + label + ": " + value
		if i == m.field {
			line = styles.Accent.Render(line)
		}
		out += line + "\n"
	}
	out += "\n" + m.options.Label() + "\n" + styles.Muted.Render("Conversion does not improve source quality.\nSource-quality M4A requires AAC/ALAC input.")
	return out
}
func (m *Model) queueView(w int) string {
	if m.queue == nil {
		return "QUEUE\n\nQueue unavailable"
	}
	items := m.queue.Snapshot()
	if len(items) == 0 {
		return "QUEUE\n\nNo queued tracks.\nPaste a Spotify URL to add a batch."
	}
	cursor := min(m.cursor, len(items)-1)
	if m.height < 26 {
		return m.compactQueueView(items, cursor)
	}
	counts := map[downloader.Status]int{}
	done := 0
	for _, i := range items {
		counts[i.Status]++
		if i.Status != downloader.Pending && i.Status != downloader.Processing {
			done++
		}
	}
	status := "Processing"
	if m.queue.Paused() {
		status = "Paused (active files drain)"
	} else if m.queue.Idle() {
		status = "Finished"
	}
	out := "QUEUE / " + status + "\n\n"
	if m.cfg.UI.ShowProgress {
		p := progress.New(progress.WithSolidFill("#8bd5a0"), progress.WithWidth(max(8, w-8)), progress.WithoutPercentage())
		out += p.ViewAs(float64(done)/float64(len(items))) + fmt.Sprintf(" %d%%\n", done*100/len(items))
	}
	out += fmt.Sprintf("Processed %d / %d · Remaining %d\n", done, len(items), len(items)-done) + fmt.Sprintf("Completed %d · Failed %d · Unavailable %d\n", counts[downloader.Completed], counts[downloader.Failed], counts[downloader.Unavailable])
	if m.notice != "" {
		out += styles.Muted.Render(clean(m.notice)) + "\n"
	}
	if err := m.queue.Error(); err != nil {
		out += styles.Error.Render(clean(err.Error())) + "\n"
	}
	rows := max(1, m.height-23)
	start := max(0, cursor-rows+1)
	end := min(len(items), start+rows)
	for n := start; n < end; n++ {
		i := items[n]
		prefix := "  "
		if n == cursor {
			prefix = "> "
		}
		line := prefix + string(i.Status) + " · " + clean(i.Track.Name)
		if n == cursor {
			line = styles.Accent.Render(line)
		}
		out += line + "\n"
	}
	i := items[cursor]
	out += "\n" + clean(i.Track.Name+" - "+strings.Join(i.Track.Artists, ", ")) + "\n" + i.Options.Label() + "\n" + clean(i.Stage)
	if i.TotalBytes > 0 {
		out += fmt.Sprintf(" · %.1f / %.1f MiB", float64(i.Received)/(1<<20), float64(i.TotalBytes)/(1<<20))
	} else if i.Received > 0 {
		out += fmt.Sprintf(" · %.1f MiB received", float64(i.Received)/(1<<20))
	}
	if i.Error != "" {
		out += "\n" + styles.Error.Render(clean(i.Error))
	}
	if i.Output != "" {
		out += "\n" + clean(i.Output)
	}
	return out
}

func (m *Model) compactQueueView(items []downloader.Item, cursor int) string {
	i := items[cursor]
	counts := map[downloader.Status]int{}
	done := 0
	for _, item := range items {
		counts[item.Status]++
		if item.Status != downloader.Pending && item.Status != downloader.Processing {
			done++
		}
	}
	state := "Processing"
	if m.queue.Paused() {
		state = "Paused"
	} else if m.queue.Idle() {
		state = "Finished"
	}
	out := fmt.Sprintf("QUEUE / %s · %d/%d processed\n", state, done, len(items))
	out += fmt.Sprintf("Completed %d · Failed %d · Unavailable %d\n", counts[downloader.Completed], counts[downloader.Failed], counts[downloader.Unavailable])
	out += fmt.Sprintf("%d/%d · %s · %s\n", cursor+1, len(items), i.Status, clean(i.Track.Name))
	if i.Error != "" {
		out += styles.Error.Render(clean(i.Error)) + "\n"
	}
	if err := m.queue.Error(); err != nil {
		out += styles.Error.Render(clean(err.Error())) + "\n"
	}
	out += i.Options.Label() + "\n" + clean(i.Stage)
	if i.TotalBytes > 0 {
		out += fmt.Sprintf(" · %.1f / %.1f MiB", float64(i.Received)/(1<<20), float64(i.TotalBytes)/(1<<20))
	}
	if i.Output != "" {
		out += "\n" + clean(i.Output)
	}
	return out
}
func (m *Model) releaseView() string {
	filters := []string{"All Releases", "Albums", "Singles", "Compilations"}
	out := "ARTIST RELEASES / " + clean(m.resource.Name) + "\n\nFilter: " + filters[m.filter] + "\n\n"
	releases := m.visibleReleases()
	if len(releases) == 0 {
		return out + "No releases in this category"
	}
	rows := max(1, m.height-17)
	start := max(0, m.cursor-rows+1)
	for n := start; n < min(len(releases), start+rows); n++ {
		r := releases[n]
		mark := "[ ]"
		if m.selectedReleases[r.ID] {
			mark = "[x]"
		}
		prefix := "  "
		if n == m.cursor {
			prefix = "> "
		}
		line := prefix + mark + " " + clean(r.Name) + " · " + clean(r.Type) + " · " + r.Date
		if n == m.cursor {
			line = styles.Accent.Render(line)
		}
		out += line + "\n"
	}
	return out
}
func (m *Model) helpView() string {
	return `KEYBOARD

URL input       Enter fetch · Ctrl+Q queue
Navigate        ↑ / ↓ or Tab / Shift+Tab
Select tracks   Space toggle · A all · N none
Find tracks     / search · Enter apply · Esc clear
Artist releases V releases · F category filter
Output          ← / → change · Enter enqueue
Queue           P pause dispatch · R resume
                T retry failed/unavailable/cancelled
                X cancel selected · C cancel all
                D remove selected
Back            Esc
Quit            Ctrl+C (pending work is saved)

Spotify supplies metadata only.
Audio comes from authorized sources.
Pause lets active files finish.`
}
