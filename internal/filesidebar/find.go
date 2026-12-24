package filesidebar

import (
	"cmp"
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

// A folder that is in no repository may be as big as a home folder.
const maxWalk = 20_000

type finder struct {
	root    string
	files   []string
	partial bool
	query   string
	matches []string
	list    ui.List
	clicked string
}

type filesMsg struct {
	finder  *finder
	root    string
	files   []string
	partial bool
	err     error
}

func (m *model) openFind() tea.Cmd {
	if m.workspace.Root == "" {
		return nil
	}
	f := &finder{}
	m.find = f
	workspace, root := m.workspace, ""
	if selected, ok := m.selected(); ok && selected.repo != nil {
		root = selected.repo.root
	}
	return func() tea.Msg {
		if root == "" {
			root = workspace.Current()
		}
		if root == "" {
			files, partial := walk(workspace.Root, maxWalk)
			return filesMsg{finder: f, root: workspace.Root, files: files, partial: partial}
		}
		files, err := git.ListFiles(context.Background(), root)
		slices.Sort(files)
		return filesMsg{finder: f, root: root, files: files, err: err}
	}
}

func (m *model) gotFiles(msg filesMsg) tea.Cmd {
	if m.find != msg.finder {
		return nil
	}
	if msg.err != nil {
		m.find = nil
		return m.say(sidebar.NoticeMsg{Text: ui.Clean(msg.err.Error()), Error: true})
	}
	m.find.root, m.find.files, m.find.partial = msg.root, msg.files, msg.partial
	m.typeQuery(m.find.query)
	return nil
}

func (m *model) pressFind(key, text string) tea.Cmd {
	f := m.find
	f.clicked = ""
	if f.list.Move(key, len(f.matches), m.findHeight()) {
		return nil
	}
	switch key {
	case "esc":
		m.find = nil
	case "enter":
		return m.revealMatch()
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(f.query)
		m.typeQuery(f.query[:len(f.query)-size])
	case "":
		if text != "" {
			m.typeQuery(f.query + text)
		}
	}
	return nil
}

func (m *model) clickFind(line int) tea.Cmd {
	f := m.find
	index := f.list.Offset + line
	if line < 0 || line >= m.findHeight() || index >= len(f.matches) {
		return nil
	}
	f.list.Cursor = index
	if f.clicked == f.matches[index] {
		return m.revealMatch()
	}
	f.clicked = f.matches[index]
	return nil
}

func (m *model) typeQuery(query string) {
	m.find.query = query
	m.find.matches = search(m.find.files, query)
	m.find.list = ui.List{}
}

func (m *model) revealMatch() tea.Cmd {
	f := m.find
	if len(f.matches) == 0 {
		return nil
	}
	m.find = nil
	m.reveal = filepath.Join(f.root, filepath.FromSlash(f.matches[f.list.Cursor]))
	var above []string
	for dir := filepath.Dir(m.reveal); len(dir) > len(m.workspace.Root); dir = filepath.Dir(dir) {
		above = append(above, dir)
	}
	return m.openFolder(above...)
}

func walk(root string, limit int) (files []string, partial bool) {
	seen := 0
	for folders := []string{""}; len(folders) > 0; folders = folders[1:] {
		entries, _ := os.ReadDir(filepath.Join(root, filepath.FromSlash(folders[0])))
		for _, e := range entries {
			if seen++; seen > limit {
				return files, true
			}
			name := path.Join(folders[0], e.Name())
			switch {
			case !e.IsDir():
				files = append(files, name)
			case e.Name() != ".git":
				folders = append(folders, name)
			}
		}
	}
	return files, false
}

func search(files []string, query string) []string {
	letters := []rune(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, query))
	if len(letters) == 0 {
		return files
	}
	type match struct {
		file   string
		points int
	}
	var matches []match
	for _, file := range files {
		if points := rateFile(letters, file); points > 0 {
			matches = append(matches, match{file, points})
		}
	}
	slices.SortFunc(matches, func(a, b match) int {
		return cmp.Or(cmp.Compare(b.points, a.points), cmp.Compare(len(a.file), len(b.file)), strings.Compare(a.file, b.file))
	})
	found := make([]string, len(matches))
	for i, match := range matches {
		found[i] = match.file
	}
	return found
}

func rateFile(letters []rune, file string) int {
	const inName = 1_000_000
	if points := rate(letters, path.Base(file)); points > 0 {
		return inName + points
	}
	return rate(letters, file)
}

func rate(letters []rune, text string) int {
	best := 0
	for start, r := range text {
		if unicode.ToLower(r) != letters[0] {
			continue
		}
		points := rateFrom(letters, text, start)
		if points == 0 {
			break
		}
		best = max(best, points)
	}
	return best
}

func rateFrom(letters []rune, text string, start int) int {
	const inRun, wordStart = 4, 3
	points := 1
	previous, _ := utf8.DecodeLastRuneInString(text[:start])
	followed := false
	for _, r := range text[start:] {
		matched := unicode.ToLower(r) == letters[0]
		if matched {
			if followed {
				points += inRun
			}
			if startsWord(previous, r) {
				points += wordStart
			}
			if letters = letters[1:]; len(letters) == 0 {
				return points
			}
		}
		previous, followed = r, matched
	}
	return 0
}

func startsWord(previous, r rune) bool {
	return !unicode.IsLetter(previous) && !unicode.IsDigit(previous) || unicode.IsLower(previous) && unicode.IsUpper(r)
}
