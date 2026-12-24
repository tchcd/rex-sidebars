package filesidebar

import (
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
	"github.com/tchcd/rex-sidebars/internal/ui"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

const (
	noticeFor  = 4 * time.Second
	wheelLines = 3
)

type model struct {
	env sidebar.Env
	dir string

	width, height int
	focused       bool

	workspace git.Workspace
	repos     map[string]*repository
	folders   map[string]listing
	open      map[string]bool

	rows   []row
	list   ui.List
	reveal string

	clicked string

	refresh refresh
	find    *finder
	help    bool

	notice   sidebar.NoticeMsg
	noticeID int
}

func New(env sidebar.Env, dir string) tea.Model {
	return &model{
		env:     env,
		dir:     dir,
		repos:   map[string]*repository{},
		folders: map[string]listing{},
		open:    map[string]bool{},
	}
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.readWorkspace(m.dir), tick(), m.env.WatchAnchor())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.update(msg)
}

type clearNoticeMsg int

func (m *model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.list.Reveal(len(m.rows), m.treeHeight())
		if m.find != nil {
			m.find.list.Reveal(len(m.find.matches), m.findHeight())
		}
	case tea.FocusMsg:
		m.focused = true
	case tea.BlurMsg:
		m.focused = false
	case tea.KeyPressMsg:
		m.focused = true // not every terminal says so when a program starts
		return m.press(msg)
	case tea.PasteMsg:
		if m.find != nil && !m.help {
			m.typeQuery(m.find.query + ui.Clean(strings.TrimSpace(msg.Content)))
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return m.click(msg.Y)
		}
	case tea.MouseWheelMsg:
		m.wheel(msg.Button)

	case tickMsg:
		return tea.Batch(tick(), m.refreshDue())
	case workspaceMsg:
		return m.gotWorkspace(msg)
	case foldersMsg:
		return m.gotFolders(msg)
	case statusMsg:
		return m.gotStatus(msg)
	case filesMsg:
		return m.gotFiles(msg)

	case sidebar.AnchorOpenMsg:
		return m.env.WatchAnchor()
	case sidebar.AnchorClosedMsg:
		return tea.Quit
	case sidebar.NoticeMsg:
		return m.say(msg)
	case clearNoticeMsg:
		if int(msg) == m.noticeID {
			m.notice = sidebar.NoticeMsg{}
		}
	}
	return nil
}

func (m *model) say(notice sidebar.NoticeMsg) tea.Cmd {
	m.notice = notice
	m.noticeID++
	id := m.noticeID
	return tea.Tick(noticeFor, func(time.Time) tea.Msg { return clearNoticeMsg(id) })
}

func (m *model) press(msg tea.KeyPressMsg) tea.Cmd {
	key := ui.Key(msg)
	switch {
	case key == "ctrl+c":
		return tea.Quit
	case m.help:
		if key == "esc" || key == "ctrl+/" {
			m.help = false
		}
		return nil
	case m.find != nil:
		return m.pressFind(key, ui.Text(msg))
	case key == "":
		return nil
	}

	m.reveal, m.clicked = "", ""
	if m.list.Move(key, len(m.rows), m.treeHeight()) {
		return nil
	}
	switch key {
	case "ctrl+/":
		m.help = true
		return nil
	case "ctrl+f":
		return m.openFind()
	case "ctrl+r":
		return m.refreshAll()
	}

	selected, ok := m.selected()
	if !ok {
		return nil
	}
	switch key {
	case "right":
		if selected.dir && !m.open[selected.path] {
			return m.toggle(selected)
		}
	case "left":
		if selected.dir && m.open[selected.path] {
			return m.toggle(selected)
		}
		m.selectParent()
	case "enter":
		return m.activate(selected)
	case "ctrl+d":
		return m.openDiff(selected)
	case "ctrl+e":
		return m.openEditor(selected)
	case "ctrl+a":
		return m.env.TypePath(selected.path)
	case "ctrl+g":
		if selected.repo == nil {
			return m.say(sidebar.NoticeMsg{Text: "Not in a repository"})
		}
		return m.env.ShowRepo(selected.repo.root)
	}
	return nil
}

func (m *model) click(y int) tea.Cmd {
	if y == m.height-1 && m.find == nil {
		m.help = !m.help
		return nil
	}
	if m.help {
		return nil
	}
	if m.find != nil {
		return m.clickFind(y - findTop)
	}
	line := y - treeTop
	index := m.list.Offset + line
	if line < 0 || line >= m.treeHeight() || index >= len(m.rows) {
		return nil
	}
	m.reveal = ""
	m.list.Cursor = index
	r := m.rows[index]
	again := m.clicked == r.path
	m.clicked = r.path
	if r.dir || again {
		return m.activate(r)
	}
	return nil
}

func (m *model) wheel(button tea.MouseButton) {
	delta := 0
	switch button {
	case tea.MouseWheelUp:
		delta = -wheelLines
	case tea.MouseWheelDown:
		delta = wheelLines
	}
	switch {
	case m.help:
	case m.find != nil:
		m.find.list.Scroll(delta, len(m.find.matches), m.findHeight())
	default:
		m.list.Scroll(delta, len(m.rows), m.treeHeight())
	}
}

func (m *model) activate(r row) tea.Cmd {
	if r.dir {
		return m.toggle(r)
	}
	return m.env.OpenViewer(m.request(r, r.gone))
}

func (m *model) openDiff(r row) tea.Cmd {
	switch {
	case r.dir:
		return m.say(sidebar.NoticeMsg{Text: "Select a file to see its diff"})
	case r.repo == nil:
		return m.say(sidebar.NoticeMsg{Text: "Not in a repository"})
	case r.kind == git.Unchanged || r.kind == git.Ignored:
		return m.say(sidebar.NoticeMsg{Text: "No changes in this file"})
	}
	return m.env.OpenViewer(m.request(r, true))
}

func (m *model) openEditor(r row) tea.Cmd {
	switch {
	case r.dir:
		return m.say(sidebar.NoticeMsg{Text: "Select a file to edit"})
	case r.gone:
		return m.say(sidebar.NoticeMsg{Text: "This file is deleted"})
	}
	return m.env.OpenEditor(r.path)
}

func (m *model) request(r row, diff bool) viewer.Request {
	request := viewer.Request{Root: m.workspace.Root, Diff: diff, Untracked: r.kind == git.Untracked}
	if r.repo != nil {
		request.Root = r.repo.root
		request.OldPath = r.repo.state.oldPaths[r.path]
	}
	if path, err := filepath.Rel(request.Root, r.path); err == nil {
		request.Path = filepath.ToSlash(path)
	}
	return request
}
