package viewer

import (
	"path"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const (
	fileTab = "File"
	tabGap  = " | "
	diffTab = "Diff"
)

func (m model) View() tea.View {
	left, right := m.header()
	lines := make([]string, m.bodyHeight()+2)
	lines[0] = ui.Between(left, right, m.width)
	if m.help {
		copy(lines[1:], m.keys())
	} else {
		copy(lines[1:], m.page().render(m.width, m.bodyHeight(), m.search))
	}
	lines[len(lines)-1] = m.bottom()
	return ui.View(ui.Screen(lines, m.width, m.height))
}

func (m *model) header() (left, right string) {
	switch {
	case m.hasTabs() && m.showsDiff():
		right = ui.Gray.Render(fileTab+tabGap) + ui.Bold.Render(diffTab)
	case m.hasTabs():
		right = ui.Bold.Render(fileTab) + ui.Gray.Render(tabGap+diffTab)
	case m.request.Commit == "":
		right = ui.Bold.Render(diffTab)
	}
	if position := m.page().position(m.bodyHeight()); position != "" {
		if right != "" {
			right += "  "
		}
		right += position
	}
	right += " "

	title := m.title()
	return " " + ui.Bold.Render(keepEnd(title, m.width-ui.Width(right)-2)), right
}

func (m *model) title() string {
	r := m.request
	if r.Commit != "" {
		commit := r.Commit
		if len(commit) >= 40 {
			commit = commit[:8]
		}
		return "Commit " + ui.Clean(commit)
	}
	title := ui.Clean(r.Path)
	if r.OldPath != "" {
		title = ui.Clean(r.OldPath) + " → " + title
	}
	if r.Tip != "" {
		title = ui.Clean(git.ShortRef(r.Tip)) + ": " + title
	}
	return ui.Label(m.options.Icons.For(path.Base(r.Path)), title)
}

func (m *model) bottom() string {
	switch {
	case m.notice != "":
		return " " + ui.Yellow.Render(m.notice)
	case m.help:
		return ui.Gray.Render(" esc back")
	case m.search.open:
		return m.search.render(m.width)
	}
	hint := " ctrl+f find  ctrl+/ keys  esc close"
	switch {
	case !m.hasTabs():
	case m.showsDiff():
		hint = " tab file " + hint
	default:
		hint = " tab diff " + hint
	}
	return ui.Gray.Render(hint)
}

func (m *model) onHelpHint(x int) bool {
	if m.help {
		return true
	}
	const hint = "ctrl+/ keys"
	at := strings.Index(ansi.Strip(m.bottom()), hint)
	return at >= 0 && x >= at && x < at+len(hint)
}

func (m *model) keys() []string {
	return append([]string{""}, ui.Help([][2]string{
		{"↑ ↓", "one line"},
		{"pgup pgdown", "one page"},
		{"home end", "top and bottom"},
		{"← →", "sideways"},
		{"tab", "file or diff"},
		{"ctrl+f", "find text"},
		{"enter ↓", "next match"},
		{"↑", "match before"},
		{"ctrl+e", "open in the editor"},
		{"ctrl+/", "these keys"},
		{"esc", "close"},
	})...)
}

func keepEnd(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if over := ui.Width(text) - width; over > 0 {
		return ansi.TruncateLeft(text, over+1, "…")
	}
	return text
}
