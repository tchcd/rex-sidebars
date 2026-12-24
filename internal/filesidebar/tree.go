package filesidebar

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/text/unicode/norm"

	"github.com/tchcd/rex-sidebars/internal/git"
)

type entry struct {
	name     string
	dir      bool // a link to a folder is not one, so that links cannot make a loop
	gone     bool
	modified time.Time
}

type listing struct {
	entries []entry
	err     error
}

type row struct {
	entry
	path  string
	depth int
	kind  git.Kind
	whole bool
	repo  *repository
}

func listFolder(dir string) listing {
	found, err := os.ReadDir(dir)
	entries := make([]entry, 0, len(found))
	for _, f := range found {
		if f.Name() == ".git" {
			continue
		}
		e := entry{name: f.Name(), dir: f.IsDir()}
		if runtime.GOOS == "darwin" {
			// A letter with an accent can be stored in two ways, which the Mac's
			// file systems take for the same. Git reports this one.
			e.name = norm.NFC.String(e.name)
		}
		if !e.dir {
			if info, err := f.Info(); err == nil {
				e.modified = info.ModTime()
			}
		}
		entries = append(entries, e)
	}
	slices.SortFunc(entries, compareEntries)
	return listing{entries: entries, err: err}
}

func compareEntries(a, b entry) int {
	if a.dir != b.dir {
		if a.dir {
			return -1
		}
		return 1
	}
	return cmp.Or(strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), strings.Compare(a.name, b.name))
}

func (m *model) rebuild() {
	height := m.treeHeight()
	selected, top := m.pathAt(m.list.Cursor), m.pathAt(m.list.Offset)
	line := m.list.Cursor - m.list.Offset
	onScreen := line >= 0 && line < height

	m.rows = m.rows[:0]
	if root := m.workspace.Root; root != "" {
		m.addRows(root, 0, m.repos[root], git.Unchanged)
	}

	if i := m.indexOf(selected); i >= 0 {
		m.list.Cursor = i
	}
	m.list.Cursor = max(0, min(m.list.Cursor, len(m.rows)-1))
	if m.list.Offset > 0 {
		if onScreen {
			m.list.Offset = m.list.Cursor - line
		} else if i := m.indexOf(top); i >= 0 {
			m.list.Offset = i
		}
	}
	m.list.Scroll(0, len(m.rows), height)
	if onScreen {
		m.list.Reveal(len(m.rows), height)
	}

	if i := m.indexOf(m.reveal); i >= 0 {
		m.reveal = ""
		m.list.Cursor = i
		m.list.Reveal(len(m.rows), height)
	}
}

func (m *model) addRows(dir string, depth int, repo *repository, covered git.Kind) {
	for _, e := range m.children(dir, repo) {
		r := row{entry: e, path: filepath.Join(dir, e.name), depth: depth, kind: covered, repo: repo}
		inside := covered
		if own := m.repos[r.path]; own != nil {
			r.repo, r.kind, inside = own, git.Unchanged, git.Unchanged
		}
		if r.repo != nil {
			if kind, ok := r.repo.state.marks[r.path]; ok {
				r.kind = kind
			}
			if kind, ok := r.repo.state.covered[r.path]; ok {
				inside = kind
			}
		}
		r.whole = inside != git.Unchanged
		m.rows = append(m.rows, r)
		if r.dir && m.open[r.path] {
			m.addRows(r.path, depth+1, r.repo, inside)
		}
	}
}

func (m *model) children(dir string, repo *repository) []entry {
	list, known := m.folders[dir]
	if !known || repo == nil || len(repo.state.deleted[dir]) == 0 {
		return list.entries
	}
	exists := make(map[string]bool, len(list.entries))
	for _, e := range list.entries {
		exists[e.name] = true
	}
	entries := slices.Clone(list.entries)
	for _, e := range repo.state.deleted[dir] {
		if !exists[e.name] {
			entries = append(entries, e)
		}
	}
	slices.SortFunc(entries, compareEntries)
	return entries
}

func (m *model) openFolders() []string {
	dirs := []string{m.workspace.Root}
	for _, r := range m.rows {
		if r.dir && m.open[r.path] {
			dirs = append(dirs, r.path)
		}
	}
	return dirs
}

func (m *model) selected() (row, bool) {
	if m.list.Cursor >= len(m.rows) {
		return row{}, false
	}
	return m.rows[m.list.Cursor], true
}

func (m *model) pathAt(index int) string {
	if index >= len(m.rows) {
		return ""
	}
	return m.rows[index].path
}

func (m *model) indexOf(path string) int {
	if path == "" {
		return -1
	}
	return slices.IndexFunc(m.rows, func(r row) bool { return r.path == path })
}

func (m *model) toggle(r row) tea.Cmd {
	if m.open[r.path] {
		delete(m.open, r.path)
		m.rebuild()
		return nil
	}
	return m.openFolder(r.path)
}

func (m *model) openFolder(paths ...string) tea.Cmd {
	for _, path := range paths {
		m.open[path] = true
		m.queueStatus(path)
	}
	m.rebuild()
	return tea.Batch(m.readFolders(), m.startStatuses())
}

func (m *model) selectParent() {
	for i := m.list.Cursor - 1; i >= 0; i-- {
		if m.rows[i].depth < m.rows[m.list.Cursor].depth {
			m.list.Cursor = i
			break
		}
	}
	m.list.Reveal(len(m.rows), m.treeHeight())
}
