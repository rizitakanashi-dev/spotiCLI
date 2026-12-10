package styles

import "github.com/charmbracelet/lipgloss"

var (
	Accent = lipgloss.NewStyle().Foreground(lipgloss.Color("#8bd5a0")).Bold(true)
	Muted  = lipgloss.NewStyle().Foreground(lipgloss.Color("#b4b8c2"))
	Error  = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffb4ab"))
	Text   = lipgloss.NewStyle().Foreground(lipgloss.Color("#e5e7eb"))
	Border = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("#727b89")).Padding(1, 2)
)
