package viewer

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/ui"
)

const (
	refreshInterval = 2 * time.Second
	nextInterval    = 150 * time.Millisecond
	wheelLines      = 3
	sidewaysColumns = 8
)

type Options struct {
	Editor []string
	Icons  ui.Icons

	Next func() (Request, bool)
}

func New(r Request, o Options) tea.Model { return newModel(r, o) }

func newModel(r Request, o Options) model {
	return model{
		request: r, options: o,
		wantDiff: r.Diff,
		file:     page{message: "Reading…"},
		diff:     page{message: "Reading…", diff: true},
	}
}

type model struct {
	request       Request
	options       Options
	width, height int

	file, diff page
	wantDiff   bool

	version                  *version
	diffText                 *diffText
	readingFile, readingDiff bool

	search search
	help   bool
	notice string
}

type tickMsg struct{}

type nextMsg struct {
	request Request
	ok      bool
}

func (m model) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg { return tickMsg{} }, m.awaitNext())
}

func (m model) awaitNext() tea.Cmd {
	next := m.options.Next
	if next == nil {
		return nil
	}
	return tea.Tick(nextInterval, func(time.Time) tea.Msg {
		request, ok := next()
		return nextMsg{request, ok}
	})
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	return m, cmd
}

func (m *model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.page().scroll(0, m.bodyHeight())
	case tea.KeyPressMsg:
		return m.press(msg)
	case tea.PasteMsg:
		if m.search.open && !m.help {
			first, _, _ := strings.Cut(msg.Content, "\n")
			m.typeQuery(m.search.query + sanitize(first))
		}
	case tea.MouseWheelMsg:
		m.wheel(msg.Button)
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return m.click(msg.X, msg.Y)
		}
	case tickMsg:
		next := tea.Tick(refreshInterval, func(time.Time) tea.Msg { return tickMsg{} })
		return tea.Batch(m.refresh(), next)
	case nextMsg:
		if !msg.ok {
			return m.awaitNext()
		}
		width, height := m.width, m.height
		*m = newModel(msg.request, m.options)
		m.width, m.height = width, height
		return tea.Batch(m.awaitNext(), m.refresh())
	case fileMsg:
		if msg.request != m.request {
			return nil
		}
		return m.setFile(msg)
	case colorsMsg:
		paint(msg.lines, msg.spans)
	case diffMsg:
		if msg.request != m.request {
			return nil
		}
		m.readingDiff = false
		if !msg.same {
			m.diffText = &msg.text
			m.setContent(&m.diff, msg.text.message, msg.lines)
		}
	case editedMsg:
		if msg.err != nil {
			m.notice = ui.Clean("The editor failed: " + msg.err.Error())
		}
		return m.refresh()
	}
	return nil
}

func (m *model) refresh() tea.Cmd {
	return tea.Batch(m.readFile(), m.readDiff())
}

func (m *model) readFile() tea.Cmd {
	if m.request.Commit != "" || m.readingFile {
		return nil
	}
	m.readingFile = true
	request, last := m.request, m.version
	return func() tea.Msg { return readFile(request, last) }
}

func (m *model) readDiff() tea.Cmd {
	unchanging := m.request.Commit != "" && m.diffText != nil
	if !m.showsDiff() || m.readingDiff || unchanging {
		return nil
	}
	m.readingDiff = true
	request, last := m.request, m.diffText
	return func() tea.Msg { return readDiff(request, last) }
}

func (m *model) setFile(msg fileMsg) tea.Cmd {
	m.readingFile = false
	if msg.same {
		return nil
	}
	showedDiff := m.showsDiff()
	m.version = &msg.version
	m.setContent(&m.file, msg.message, msg.lines)
	if showedDiff != m.showsDiff() {
		return tea.Batch(m.turned(), awaitColors(msg))
	}
	return awaitColors(msg)
}

func (m *model) setContent(p *page, message string, lines []line) {
	p.set(message, lines)
	p.scroll(0, m.bodyHeight())
	if p == m.page() {
		current, _ := m.search.selected()
		m.search.find(lines, current)
	}
}

func (m *model) page() *page {
	if m.showsDiff() {
		return &m.diff
	}
	return &m.file
}

func (m *model) showsDiff() bool {
	return m.request.Commit != "" || m.wantDiff || m.fileGone()
}

func (m *model) fileGone() bool { return m.version != nil && m.version.missing }

func (m *model) hasTabs() bool { return m.request.Commit == "" && !m.fileGone() }

func (m *model) bodyHeight() int { return max(0, m.height-2) }

func (m *model) press(msg tea.KeyPressMsg) tea.Cmd {
	m.notice = ""
	key := ui.Key(msg)
	switch key {
	case "ctrl+c":
		return tea.Quit
	case "ctrl+/":
		m.help = !m.help
		return nil
	case "esc":
		switch {
		case m.help:
			m.help = false
		case m.search.open:
			m.search = search{}
		default:
			return tea.Quit
		}
		return nil
	}
	if m.help {
		return nil
	}
	if m.search.open && m.pressInSearch(key, ui.Text(msg)) {
		return nil
	}

	height := m.bodyHeight()
	switch key {
	case "up":
		m.page().scroll(-1, height)
	case "down":
		m.page().scroll(1, height)
	case "pgup":
		m.page().scroll(-max(1, height-1), height)
	case "pgdown":
		m.page().scroll(max(1, height-1), height)
	case "home":
		m.page().scroll(-len(m.page().lines), height)
	case "end":
		m.page().scroll(len(m.page().lines), height)
	case "left":
		m.page().scrollSideways(-sidewaysColumns, m.width, height)
	case "right":
		m.page().scrollSideways(sidewaysColumns, m.width, height)
	case "tab":
		return m.turn(!m.showsDiff())
	case "ctrl+f":
		m.search.open = true
	case "ctrl+e":
		return m.edit()
	}
	return nil
}

func (m *model) pressInSearch(key, text string) bool {
	switch key {
	case "enter", "down":
		m.search.step(1)
	case "up":
		m.search.step(-1)
	case "backspace":
		if query := []rune(m.search.query); len(query) > 0 {
			m.typeQuery(string(query[:len(query)-1]))
		}
		return true
	case "":
		if text != "" {
			m.typeQuery(m.search.query + text)
		}
		return true
	default:
		return false
	}
	m.revealMatch()
	return true
}

func (m *model) typeQuery(query string) {
	from := match{line: m.page().top}
	if current, ok := m.search.selected(); ok && current.line >= from.line && current.line < from.line+m.bodyHeight() {
		from = current
	}
	m.search.query = query
	m.search.find(m.page().lines, from)
	m.revealMatch()
}

func (m *model) revealMatch() {
	if current, ok := m.search.selected(); ok {
		m.page().reveal(current, m.width, m.bodyHeight())
	}
}

func (m *model) wheel(button tea.MouseButton) {
	if m.help {
		return
	}
	switch button {
	case tea.MouseWheelUp:
		m.page().scroll(-wheelLines, m.bodyHeight())
	case tea.MouseWheelDown:
		m.page().scroll(wheelLines, m.bodyHeight())
	case tea.MouseWheelLeft:
		m.page().scrollSideways(-wheelLines, m.width, m.bodyHeight())
	case tea.MouseWheelRight:
		m.page().scrollSideways(wheelLines, m.width, m.bodyHeight())
	}
}

func (m *model) click(x, y int) tea.Cmd {
	if y == m.height-1 && m.onHelpHint(x) {
		m.help = !m.help
		return nil
	}
	_, right := m.header()
	x -= m.width - ui.Width(right)
	if y != 0 || m.help || x < 0 || x >= len(fileTab+tabGap+diffTab) {
		return nil
	}
	return m.turn(x >= len(fileTab+tabGap))
}

func (m *model) turn(toDiff bool) tea.Cmd {
	if !m.hasTabs() || toDiff == m.showsDiff() {
		return nil
	}
	m.wantDiff = toDiff
	return m.turned()
}

func (m *model) turned() tea.Cmd {
	m.page().scroll(0, m.bodyHeight())
	m.search.find(m.page().lines, match{line: m.page().top})
	m.revealMatch()
	return m.readDiff()
}

func (m *model) edit() tea.Cmd {
	switch {
	case m.request.Commit != "":
		m.notice = "A commit has no file to edit"
	case m.request.Tip != "":
		m.notice = "This branch is not checked out"
	case m.fileGone():
		m.notice = "This file does not exist"
	case len(m.options.Editor) == 0:
		m.notice = "No editor is set"
	default:
		line := m.page().fileLine(m.bodyHeight())
		return edit(editorCommand(m.options.Editor, m.request.File(), line), m.request.Root)
	}
	return nil
}
