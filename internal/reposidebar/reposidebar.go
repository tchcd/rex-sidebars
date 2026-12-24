package reposidebar

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/overview"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
	"github.com/tchcd/rex-sidebars/internal/ui"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

const (
	stateEvery   = 2 * time.Second
	requestEvery = time.Minute
	noticeStays  = 4 * time.Second
	wheelLines   = 3
)

func New(env sidebar.Env, dir string) tea.Model {
	return &model{env: env, dir: dir, handled: time.Now()}
}

type model struct {
	env           sidebar.Env
	dir           string
	width, height int
	focused       bool

	repo    *repository
	opening bool
	opened  bool
	handled time.Time

	notice *sidebar.NoticeMsg
	trail  trail
	help   bool
	picker *picker
}

// Each message carries the pointer it was started for, so an answer about
// something no longer shown can be told apart and dropped.
type (
	tickMsg struct {
		requested string
		when      time.Time
	}
	workspaceMsg struct{ current string }
	stateMsg     struct {
		repo  *repository
		state overview.Overview
		err   error
		gone  bool
	}
	noticeOverMsg struct{ notice *sidebar.NoticeMsg }
)

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.open(), m.tick(), m.watchLinks(0), m.env.WatchAnchor())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handle(msg)
}

func (m *model) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.keepPlace(func() { m.width, m.height = msg.Width, msg.Height })
		if m.picker != nil {
			m.picker.list.Reveal(len(m.picker.choices), m.bodyHeight(pickerHead))
		}
	case tea.FocusMsg:
		m.focused = true
	case tea.BlurMsg:
		m.focused = false
	case tea.KeyPressMsg:
		m.focused = true // not every terminal reports the focus it starts with
		return m.press(ui.Key(msg), ui.Text(msg))
	case tea.PasteMsg:
		if m.picker != nil && !m.help {
			return m.pressPicker("", ui.Clean(strings.TrimSpace(msg.Content)))
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return m.click(msg.X, msg.Y)
		}
	case tea.MouseWheelMsg:
		m.wheel(msg.Button)

	case tickMsg:
		return tea.Batch(m.tick(), m.follow(msg), m.refresh(false))
	case workspaceMsg:
		m.opening, m.opened = false, true
		if m.repo == nil && msg.current != "" {
			return m.show(msg.current, "")
		}
	case stateMsg:
		return m.gotState(msg)
	case requestMsg:
		return m.gotRequest(msg)
	case choicesMsg:
		msg.picker.fill(msg.choices, m.bodyHeight(pickerHead))
	case linksMsg:
		return m.gotLinks(msg)
	case linkedMsg:
		return m.gotLinked(msg)

	case sidebar.AnchorOpenMsg:
		return m.env.WatchAnchor()
	case sidebar.AnchorClosedMsg:
		return tea.Quit
	case sidebar.NoticeMsg:
		return m.say(msg)
	case noticeOverMsg:
		if m.notice == msg.notice {
			m.notice = nil
		}
	}
	return nil
}

func (m *model) root() string {
	if m.repo == nil {
		return ""
	}
	return m.repo.root
}

func (m *model) open() tea.Cmd {
	if m.opening {
		return nil
	}
	m.opening = true
	dir := m.dir
	return func() tea.Msg {
		return workspaceMsg{git.OpenWorkspace(context.Background(), dir).Current()}
	}
}

func (m *model) show(root, branch string) tea.Cmd {
	if root == m.root() && branch == m.repo.branch {
		return nil
	}
	for _, l := range m.trail.linked {
		if l.repo.root == root && l.repo.branch == branch {
			return m.turnTo(l.repo)
		}
	}
	return m.turnTo(&repository{root: root, branch: branch})
}

func (m *model) turnTo(r *repository) tea.Cmd {
	m.repo = r
	m.forgetFinished()
	return r.read()
}

func (m *model) tick() tea.Cmd {
	env := m.env
	return tea.Tick(stateEvery, func(time.Time) tea.Msg {
		root, when := env.RequestedRepo()
		if !git.IsRepo(root) {
			return tickMsg{}
		}
		return tickMsg{requested: root, when: when}
	})
}

func (m *model) follow(msg tickMsg) tea.Cmd {
	if !msg.when.After(m.handled) {
		return nil
	}
	m.handled = msg.when
	m.picker = nil
	m.trail.open = forge.Link{}
	return m.show(msg.requested, "")
}

func (m *model) refresh(now bool) tea.Cmd {
	r := m.repo
	if r == nil {
		return m.open()
	}
	if !now {
		cmds := []tea.Cmd{r.askWhenDue()}
		if !r.reading {
			cmds = append(cmds, r.read())
		}
		return tea.Batch(cmds...)
	}
	return tea.Batch(r.read(), r.ask())
}

func (m *model) gotState(msg stateMsg) tea.Cmd {
	r := msg.repo
	if r != m.repo {
		r.reading, r.again = false, false
		return nil
	}
	again := r.again
	r.reading, r.again = false, false
	if msg.gone {
		m.repo = nil
		return m.open()
	}
	if msg.err != nil {
		r.err = msg.err
		return nil
	}
	var ask tea.Cmd
	m.keepPlace(func() {
		r.state, r.err = &msg.state, nil
		ask = r.followBranch()
	})
	if again || r.target() != r.state.Target {
		return tea.Batch(ask, r.read())
	}
	return ask
}

func (m *model) gotRequest(msg requestMsg) tea.Cmd {
	r := m.repo
	if r == nil || r.lookup != msg.lookup {
		msg.lookup.reading, msg.lookup.again = false, false
		return nil
	}
	for _, l := range m.trail.linked {
		if l.repo == r && msg.request != nil && msg.request.Number == l.link.Number {
			l.over = !msg.request.IsOpen()
		}
	}
	var again tea.Cmd
	m.keepPlace(func() { again = r.lookup.got(msg, r.root) })
	if r.target() != r.state.Target {
		return tea.Batch(again, r.read())
	}
	return again
}

func (m *model) say(n sidebar.NoticeMsg) tea.Cmd {
	m.notice = &n
	return tea.Tick(noticeStays, func(time.Time) tea.Msg { return noticeOverMsg{&n} })
}

func (m *model) press(key, text string) tea.Cmd {
	if key == "ctrl+c" {
		return tea.Quit
	}
	if key == "ctrl+/" && m.picker == nil {
		m.help = !m.help
		return nil
	}
	if m.help {
		if key == "esc" {
			m.help = false
		}
		return nil
	}
	if m.picker != nil {
		return m.pressPicker(key, text)
	}

	switch key {
	case "tab":
		m.setScope(!m.branchScope())
	case "enter":
		return m.openSelected()
	case "ctrl+a", "ctrl+e":
		return m.useFile(key)
	case "ctrl+o":
		return m.openRequest()
	case "ctrl+r":
		return m.refresh(true)
	case "ctrl+s":
		return m.pickRepository()
	case "ctrl+b":
		return m.pickBranch()
	case "left":
		return m.nextLinked(-1)
	case "right":
		return m.nextLinked(1)
	default:
		m.move(key)
	}
	return nil
}

func (m *model) click(x, y int) tea.Cmd {
	if y == m.height-1 && m.picker == nil {
		m.help = !m.help
		return nil
	}
	if m.help {
		return nil
	}
	if m.picker != nil {
		return m.clickPicker(y)
	}
	l := m.layout()
	row, ok := l.at(y, m.offset(), m.bodyHeight(len(l.head)))
	if !ok {
		return nil
	}
	for _, z := range row.zones {
		if x < z.from || x >= z.to {
			continue
		}
		switch z.action {
		case pickRepository:
			return m.pickRepository()
		case pickBranch:
			return m.pickBranch()
		case showLinked:
			m.trail.open = forge.Link{}
			return m.showLinked(m.trail.linked[z.index])
		case showUncommitted:
			m.setScope(false)
		case showBranch:
			m.setScope(true)
		}
		return nil
	}
	if row.item < 0 {
		return nil
	}
	r, id := m.repo, l.items[row.item].id()
	second := r.clicked == id
	r.cursor, r.selected, r.clicked = row.item, id, id
	if second {
		return m.openSelected()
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
	case m.picker != nil:
		m.picker.list.Scroll(delta, len(m.picker.choices), m.bodyHeight(pickerHead))
	case m.repo != nil:
		l := m.layout()
		page := ui.List{Offset: m.repo.offset}
		page.Scroll(delta, len(l.body), m.bodyHeight(len(l.head)))
		m.repo.offset = page.Offset
	}
}

func (m *model) branchScope() bool {
	r := m.repo
	if r == nil || r.state == nil || r.state.Base == "" {
		return false
	}
	if r.state.Ref != "" {
		return true
	}
	if r.scopeChosen {
		return r.branchScope
	}
	return len(r.state.Status.Changes) == 0
}

func (m *model) setScope(branch bool) {
	r := m.repo
	if r == nil || r.state == nil || r.state.Base == "" || r.state.Ref != "" {
		return
	}
	m.keepPlace(func() { r.scopeChosen, r.branchScope = true, branch })
}

func (m *model) selected() (item, bool) {
	if m.repo == nil {
		return item{}, false
	}
	items := m.layout().items
	if len(items) == 0 {
		return item{}, false
	}
	return items[min(m.repo.cursor, len(items)-1)], true
}

func (m *model) openSelected() tea.Cmd {
	it, ok := m.selected()
	if !ok {
		return nil
	}
	request := viewer.Request{Root: m.repo.root}
	if it.commit != nil {
		request.Commit = it.commit.Hash
		return m.env.OpenViewer(request)
	}
	if isFolder(*it.change) {
		return m.say(sidebar.NoticeMsg{Text: "This folder is a repository of its own"})
	}
	request.Path, request.OldPath = it.change.Path, it.change.OldPath
	request.Untracked = it.change.Kind == git.Untracked
	request.Diff = true
	if m.branchScope() {
		request.Base, request.Tip = m.repo.state.Base, m.repo.state.Ref
	}
	return m.env.OpenViewer(request)
}

func (m *model) useFile(key string) tea.Cmd {
	it, ok := m.selected()
	if !ok || it.change == nil {
		return m.say(sidebar.NoticeMsg{Text: "Select a file first"})
	}
	if m.repo.state.Ref != "" {
		return m.say(sidebar.NoticeMsg{Text: "This branch is not checked out"})
	}
	path := filepath.Join(m.repo.root, filepath.FromSlash(it.change.Path))
	if key == "ctrl+a" {
		return m.env.TypePath(path)
	}
	switch {
	case isFolder(*it.change):
		return m.say(sidebar.NoticeMsg{Text: "This is a folder"})
	case it.change.Kind == git.Deleted:
		return m.say(sidebar.NoticeMsg{Text: "This file is deleted"})
	}
	return m.env.OpenEditor(path)
}

// Git lists the files of an untracked folder, unless it is a repository of its
// own.
func isFolder(c git.Change) bool { return strings.HasSuffix(c.Path, "/") }

func (m *model) openRequest() tea.Cmd {
	if m.repo == nil || m.repo.lookup == nil || m.repo.lookup.request == nil {
		return m.say(sidebar.NoticeMsg{Text: "No change request to open"})
	}
	return m.env.OpenURL(m.repo.lookup.request.URL)
}

func (m *model) move(key string) {
	r := m.repo
	if r == nil {
		return
	}
	l := m.layout()
	height := m.bodyHeight(len(l.head))
	list := ui.List{Cursor: r.cursor}
	if len(l.items) == 0 || !list.Move(key, len(l.items), height) {
		return
	}
	r.cursor, r.selected, r.clicked = list.Cursor, l.items[list.Cursor].id(), ""
	r.reveal(l, height)
}

func (m *model) keepPlace(change func()) {
	r := m.repo
	if r == nil {
		change()
		return
	}
	before := m.layout()
	line := before.lineOf(r.cursor)
	visible := line >= r.offset && line < r.offset+m.bodyHeight(len(before.head))

	change()

	after := m.layout()
	height := m.bodyHeight(len(after.head))
	r.cursor = after.find(r.selected, r.cursor)
	r.selected = ""
	if len(after.items) > 0 {
		r.selected = after.items[r.cursor].id()
	}
	if !visible || len(before.items) == 0 {
		page := ui.List{Offset: r.offset}
		page.Scroll(0, len(after.body), height)
		r.offset = page.Offset
		return
	}
	if r.offset > 0 {
		r.offset = max(0, r.offset+after.lineOf(r.cursor)-line)
	}
	r.reveal(after, height)
}
