package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tchcd/rex-sidebars/internal/git"
)

type Style string

const (
	Plain   Style = ""
	Bold    Style = "1"
	Reverse Style = "7"
	Red     Style = "31"
	Green   Style = "32"
	Yellow  Style = "33"
	Blue    Style = "34"
	Magenta Style = "35"
	Cyan    Style = "36"
	Gray    Style = "90"
)

func (s Style) With(other Style) Style {
	if s == Plain {
		return other
	}
	if other == Plain {
		return s
	}
	return s + ";" + other
}

// The text must not contain styles of its own.
func (s Style) Render(text string) string {
	if s == Plain || text == "" {
		return text
	}
	return "\x1b[" + string(s) + "m" + text + "\x1b[m"
}

func KindStyle(k git.Kind) Style {
	switch k {
	case git.Ignored:
		return Gray
	case git.Untracked, git.Added:
		return Green
	case git.Modified, git.Renamed:
		return Yellow
	case git.Deleted, git.Conflicted:
		return Red
	default:
		return Plain
	}
}

// Control characters in a file name or a commit subject could move the cursor
// or restyle the screen.
func Clean(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return '\uFFFD'
		}
		return r
	}, text)
}

func Width(text string) int { return ansi.StringWidth(text) }

func Fit(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if w := Width(text); w <= width {
		return text + strings.Repeat(" ", width-w)
	}
	cut := ansi.Truncate(text, width, "…")
	return cut + strings.Repeat(" ", max(0, width-Width(cut)))
}

func Between(left, right string, width int) string {
	room := width - Width(right)
	if right == "" || room < 1 {
		return Fit(left, width)
	}
	return Fit(left, room-1) + " " + right
}

func Row(text string, width int, selected, focused bool) string {
	line := Fit(text, width)
	switch {
	case selected && focused:
		return keep(Reverse, line)
	case selected:
		return keep(Bold, line)
	default:
		return line
	}
}

// Gray is dropped, as it can hardly be read on another background.
func keep(s Style, line string) string {
	start := "\x1b[" + string(s) + "m"
	line = strings.ReplaceAll(line, "\x1b["+string(Gray)+"m", "")
	return start + strings.ReplaceAll(line, "\x1b[m", "\x1b[m"+start) + "\x1b[m"
}

func Screen(lines []string, width, height int) string {
	out := make([]string, 0, height)
	for i := range height {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out = append(out, Fit(line, width))
	}
	return strings.Join(out, "\n")
}

func Lines(c *git.LineCount) string {
	if c == nil {
		return ""
	}
	var parts []string
	if c.Added > 0 {
		parts = append(parts, Green.Render(fmt.Sprintf("+%d", c.Added)))
	}
	if c.Deleted > 0 {
		parts = append(parts, Red.Render(fmt.Sprintf("−%d", c.Deleted)))
	}
	return strings.Join(parts, " ")
}

func Ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func View(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeCellMotion
	v.KeyboardEnhancements.ReportAlternateKeys = true // names the key on any layout
	return v
}
