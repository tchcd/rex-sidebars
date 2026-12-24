package filesidebar

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const recent = 5 * time.Minute

const (
	treeTop = 1
	findTop = 2
)

func (m *model) treeHeight() int { return max(0, m.height-treeTop-1) }
func (m *model) findHeight() int { return max(0, m.height-findTop-1) }

func (m *model) View() tea.View {
	var body []string
	switch {
	case m.help:
		body = ui.Help([][2]string{
			{"↑ ↓", "move"},
			{"→ ←", "open, close a folder"},
			{"enter", "view the file"},
			{"ctrl+d", "view its diff"},
			{"ctrl+e", "edit it"},
			{"ctrl+f", "find a file"},
			{"ctrl+a", "type its path"},
			{"ctrl+g", "show its repository"},
			{"ctrl+r", "refresh"},
			{"ctrl+/", "these keys"},
			{"ctrl+c", "close"},
		})
	case m.find != nil:
		body = m.viewFind()
	default:
		body = m.viewTree()
	}

	lines := make([]string, m.treeHeight()+treeTop, m.treeHeight()+treeTop+1)
	lines[0] = m.viewHeader()
	copy(lines[treeTop:], body)
	return ui.View(ui.Screen(append(lines, m.viewBottom()), m.width, m.height))
}

func (m *model) viewHeader() string {
	root := m.workspace.Root
	if root == "" {
		root = m.dir
	}
	header := ui.Bold.Render(ui.Clean(filepath.Base(root)))
	if repo := m.repos[root]; repo != nil {
		header += m.viewBranch(repo)
	}
	return header
}

func (m *model) viewBranch(repo *repository) string {
	if repo.branch == "" {
		return ""
	}
	return "  " + ui.Gray.Render(ui.Label(m.env.Icons.Branch, ui.Clean(repo.branch)))
}

func (m *model) viewBottom() string {
	switch {
	case m.notice.Text != "" && m.notice.Error:
		return ui.Red.Render(ui.Clean(m.notice.Text))
	case m.notice.Text != "":
		return ui.Clean(m.notice.Text)
	case m.help:
		return ui.Gray.Render("esc back")
	case m.find != nil && m.find.root != "":
		more := ""
		if m.find.partial {
			more = "+"
		}
		return ui.Gray.Render(fmt.Sprintf("%d of %d%s files", len(m.find.matches), len(m.find.files), more))
	default:
		return ui.Gray.Render("ctrl+/ keys")
	}
}

func (m *model) viewTree() []string {
	if len(m.rows) == 0 {
		list, known := m.folders[m.workspace.Root]
		switch {
		case !known:
			return nil
		case list.err != nil:
			return []string{ui.Red.Render("Cannot read this folder")}
		default:
			return []string{ui.Gray.Render("This folder is empty")}
		}
	}
	now := time.Now()
	end := min(len(m.rows), m.list.Offset+m.treeHeight())
	lines := make([]string, 0, m.treeHeight())
	for i := m.list.Offset; i < end; i++ {
		lines = append(lines, ui.Row(m.viewRow(m.rows[i], now), m.width, i == m.list.Cursor, m.focused))
	}
	return lines
}

func (m *model) viewRow(r row, now time.Time) string {
	icons := m.env.Icons
	arrow, icon := " ", icons.For(r.name)
	if r.dir {
		arrow, icon = icons.Closed, icons.Folder
		if m.open[r.path] {
			arrow, icon = icons.Open, icons.FolderOpen
		}
	}
	left := ui.Gray.Render(strings.Repeat("│ ", r.depth)+arrow) + " " +
		ui.KindStyle(r.kind).Render(ui.Label(icon, ui.Clean(r.name)))
	if r.repo != nil && r.repo.root == r.path {
		left += m.viewBranch(r.repo)
	}

	letter := r.kind.Letter()
	if r.dir && !r.whole {
		letter = ""
	}
	dot := " "
	if !r.dir && r.kind != git.Ignored && now.Sub(r.modified).Abs() < recent {
		dot = ui.Cyan.Render("●")
	}
	if letter == "" && dot == " " {
		return left
	}
	right := ui.KindStyle(r.kind).Render(ui.Fit(letter, 1)) + " " + dot
	return ui.Between(left, right, m.width)
}

func (m *model) viewFind() []string {
	f := m.find
	label := "Find: "
	if f.root != "" {
		label = "Find in " + ui.Clean(filepath.Base(f.root)) + ": "
	}
	query := f.query
	for query != "" && ui.Width(label)+ui.Width(query)+1 > m.width {
		_, size := utf8.DecodeRuneInString(query)
		query = query[size:]
	}
	lines := []string{ui.Cyan.Render(label) + query + ui.Reverse.Render(" ")}

	switch {
	case f.root == "":
		return append(lines, ui.Gray.Render("Reading the files..."))
	case len(f.matches) == 0:
		return append(lines, ui.Gray.Render("No file matches"))
	}
	end := min(len(f.matches), f.list.Offset+m.findHeight())
	for i := f.list.Offset; i < end; i++ {
		file := strings.TrimSuffix(f.matches[i], "/")
		line := ui.Label(m.env.Icons.For(file), ui.Clean(path.Base(file)))
		if dir := path.Dir(file); dir != "." {
			line += "  " + ui.Gray.Render(ui.Clean(dir))
		}
		lines = append(lines, ui.Row(line, m.width, i == f.list.Cursor, m.focused))
	}
	return lines
}
