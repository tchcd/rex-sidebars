package reposidebar

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/overview"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const (
	pinnedFrom     = 10
	shownFailures  = 5
	minPathCells   = 8
	pickerShortcut = "ctrl+s ⇄"
	branchShortcut = "ctrl+b ⇄"
)

type layout struct {
	head, body []line
	items      []item
}

type line struct {
	text  string
	item  int
	zones []zone
}

type zone struct {
	from, to int
	action   action
	index    int
}

type action int

const (
	pickRepository action = iota
	pickBranch
	showLinked
	showUncommitted
	showBranch
)

type item struct {
	change *git.Change
	commit *git.Commit
}

func (i item) id() string {
	if i.commit != nil {
		return "commit " + i.commit.Hash
	}
	return "change " + i.change.Path
}

func (l *layout) add(texts ...string) {
	for _, text := range texts {
		l.body = append(l.body, line{text: text, item: -1})
	}
}

func (l *layout) addItem(it item, text string) {
	l.body = append(l.body, line{text: text, item: len(l.items)})
	l.items = append(l.items, it)
}

func (l layout) lineOf(index int) int {
	for i, row := range l.body {
		if row.item == index {
			return i
		}
	}
	return 0
}

func (l layout) find(id string, before int) int {
	for i, it := range l.items {
		if it.id() == id {
			return i
		}
	}
	return max(0, min(before, len(l.items)-1))
}

func (l layout) at(y, offset, height int) (line, bool) {
	if y >= 0 && y < len(l.head) {
		return l.head[y], true
	}
	y -= len(l.head)
	if y < 0 || y >= height || y+offset >= len(l.body) {
		return line{}, false
	}
	return l.body[y+offset], true
}

func (m *model) bodyHeight(head int) int {
	if m.height > 1 {
		return max(0, m.height-head-1)
	}
	return m.height
}

func (m *model) offset() int {
	if m.repo == nil {
		return 0
	}
	return m.repo.offset
}

func (m *model) View() tea.View {
	lines := m.lines()
	if m.height > 1 {
		for len(lines) < m.height-1 {
			lines = append(lines, "")
		}
		lines = append(lines[:m.height-1], m.bottom())
	}
	return ui.View(ui.Screen(lines, m.width, m.height))
}

func (m *model) lines() []string {
	switch {
	case m.help:
		return helpLines()
	case m.picker != nil:
		return m.picker.view(m.width, m.bodyHeight(pickerHead), m.focused)
	}
	l := m.layout()
	var lines []string
	for _, row := range l.head {
		lines = append(lines, row.text)
	}
	first := min(m.offset(), len(l.body))
	last := min(first+m.bodyHeight(len(l.head)), len(l.body))
	for _, row := range l.body[first:last] {
		if row.item >= 0 {
			row.text = ui.Row(row.text, m.width, row.item == m.repo.cursor, m.focused)
		}
		lines = append(lines, row.text)
	}
	return lines
}

func (m *model) bottom() string {
	switch {
	case m.notice != nil && m.notice.Error:
		return " " + ui.Red.Render(ui.Clean(m.notice.Text))
	case m.notice != nil:
		return " " + ui.Clean(m.notice.Text)
	case m.help:
		return " " + ui.Gray.Render("esc back")
	case m.picker != nil:
		return " " + ui.Gray.Render("enter show · esc back")
	default:
		return " " + ui.Gray.Render("ctrl+/ keys")
	}
}

func helpLines() []string {
	return append([]string{" " + ui.Bold.Render("Keys"), ""}, ui.Help([][2]string{
		{"↑ ↓", "move"},
		{"home end", "first, last"},
		{"← →", "the agent's other PR or MR"},
		{"enter", "diff or commit"},
		{"tab", "uncommitted, branch"},
		{"ctrl+s", "switch repository"},
		{"ctrl+b", "show another branch"},
		{"ctrl+o", "open the PR or MR"},
		{"ctrl+e", "open the editor"},
		{"ctrl+a", "type the path"},
		{"ctrl+r", "refresh"},
		{"ctrl+/", "keys"},
		{"ctrl+c", "close"},
	})...)
}

func (m *model) layout() layout {
	var l layout
	r := m.repo
	if r == nil {
		if m.opened {
			l.add(" "+ui.Bold.Render("No git repository here"), "", " "+ui.Gray.Render("One will show up by itself."))
		}
		return l
	}
	width := m.env.HeaderWidth(m.width)
	if m.canSwitch() {
		l.body = append(l.body, m.linkedLine(width))
	}
	top := len(l.body)
	l.add(ui.Between(" "+ui.Bold.Render(ui.Clean(filepath.Base(r.root))), ui.Gray.Render(pickerShortcut), width))
	l.body[top].zones = []zone{{from: width - ui.Width(pickerShortcut), to: width, action: pickRepository}}
	if r.state == nil {
		l.add(" " + ui.Gray.Render("Reading…"))
	} else {
		l.add(ui.Between(" "+m.branchLine(), ui.Gray.Render(branchShortcut), width))
		l.body[top+1].zones = []zone{{from: width - ui.Width(branchShortcut), to: width, action: pickBranch}}
	}
	if m.height >= pinnedFrom {
		l.head, l.body = l.body, nil
	}
	if r.err != nil {
		l.add(" " + ui.Red.Render(ui.Clean(r.err.Error())))
	}
	if r.state == nil {
		return l
	}
	l.add(" "+syncLine(r.state), "")
	if r.lookup != nil {
		l.add(r.lookup.lines()...)
		l.add("")
	}
	if r.state.Missing {
		l.add(" " + ui.Gray.Render("Not fetched yet"))
		return l
	}
	if r.state.Ref == "" || r.state.Base != "" {
		m.addChanges(&l)
		l.add("")
	}
	addCommits(&l, r.state, m.width)
	return l
}

func (m *model) branchLine() string {
	status := m.repo.state.Status
	if status.Branch == "" {
		return ui.Yellow.Render(status.Head[:min(8, len(status.Head))]) + ui.Gray.Render(" detached")
	}
	return ui.Cyan.Render(ui.Label(m.env.Icons.Branch, ui.Clean(status.Branch)))
}

func syncLine(s *overview.Overview) string {
	sync := ui.Gray.Render("no upstream")
	switch {
	case s.Ref != "" || s.Missing:
		sync = ui.Gray.Render("not checked out")
	case s.Status.Tracked:
		sync = counted(ui.Yellow, "↑", s.Status.Ahead) + " " + counted(ui.Yellow, "↓", s.Status.Behind)
		if s.Status.Upstream != "origin/"+s.Status.Branch {
			sync += ui.Gray.Render(" " + ui.Clean(s.Status.Upstream))
		}
	case s.Status.Upstream != "":
		sync = ui.Gray.Render("upstream is gone")
	}
	fetched := "never fetched"
	if !s.Fetched.IsZero() {
		fetched = "fetched " + since(s.Fetched)
	}
	return sync + ui.Gray.Render(" · "+fetched)
}

func since(t time.Time) string {
	if text := ui.Ago(t, time.Now()); text != "now" {
		return text + " ago"
	}
	return "just now"
}

func counted(style ui.Style, sign string, n int) string {
	if n == 0 {
		style = ui.Gray
	}
	return style.Render(fmt.Sprintf("%s%d", sign, n))
}

func (l *lookup) lines() []string {
	var lines []string
	if l.request != nil {
		lines = requestLines(*l.request)
	}
	switch {
	case l.err != nil && l.request != nil:
		lines = append(lines, " "+ui.Yellow.Render(l.problem()))
	case l.err != nil:
		lines = append(lines, " "+ui.Gray.Render(l.problem()))
	case l.request == nil:
		lines = append(lines, " "+ui.Gray.Render("Looking for a request…"))
	}
	return lines
}

func requestLines(c forge.ChangeRequest) []string {
	lines := []string{
		" " + ui.Bold.Render(c.Label()) + "  " + stateStyle(c.State).Render(c.State.String()),
		" " + ui.Clean(c.Title),
		" " + ui.Gray.Render("into "+ui.Clean(c.Target)),
	}
	var parts []string
	if c.Checks.Passed+c.Checks.Failed+c.Checks.Pending > 0 {
		parts = append(parts, counted(ui.Green, "✓ ", c.Checks.Passed)+"  "+
			counted(ui.Red, "✗ ", c.Checks.Failed)+"  "+counted(ui.Yellow, "● ", c.Checks.Pending))
	}
	if c.Comments > 0 {
		parts = append(parts, plural(c.Comments, "comment"))
	}
	if len(parts) > 0 {
		lines = append(lines, " "+strings.Join(parts, "   "))
	}
	for i, name := range c.Checks.FailedNames {
		if i == shownFailures {
			lines = append(lines, ui.Gray.Render(fmt.Sprintf("   and %d more", len(c.Checks.FailedNames)-i)))
			break
		}
		lines = append(lines, "   "+ui.Red.Render("✗ "+ui.Clean(name)))
	}
	return lines
}

func stateStyle(s forge.State) ui.Style {
	switch s {
	case forge.Draft:
		return ui.Gray
	case forge.Merged:
		return ui.Magenta
	case forge.Closed:
		return ui.Red
	default:
		return ui.Green
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func (m *model) addChanges(l *layout) {
	const title, uncommitted, divider, branch = "Changes", "uncommitted", " │ ", "branch"
	s, whole := m.repo.state, m.branchScope()
	on, off := ui.Bold.With(ui.Cyan), ui.Gray
	heading := line{item: -1, text: " " + ui.Bold.Render(title) + "  "}
	at := ui.Width(heading.text)
	switch {
	case s.Base == "":
		heading.text += on.Render(uncommitted)
	case s.Ref != "":
		heading.text += on.Render(branch)
	default:
		first, second := on, off
		if whole {
			first, second = off, on
		}
		heading.text += first.Render(uncommitted) + off.Render(divider) + second.Render(branch)
		split := at + ui.Width(uncommitted)
		next := split + ui.Width(divider)
		heading.zones = []zone{
			{from: at, to: split, action: showUncommitted},
			{from: next, to: next + ui.Width(branch), action: showBranch},
		}
	}
	l.body = append(l.body, heading)

	changes, against := s.Status.Changes, ""
	if whole {
		changes, against = s.Changes, ui.Gray.Render("  vs "+ui.Clean(git.ShortRef(s.Base)))
		if s.ChangesErr != nil {
			l.add(" " + ui.Red.Render(ui.Clean(s.ChangesErr.Error())))
			return
		}
	}
	if len(changes) == 0 {
		l.add(" " + ui.Gray.Render("No changes") + against)
		return
	}
	total := git.Total(changes)
	summary := plural(len(changes), "file")
	if lines := ui.Lines(&total); lines != "" {
		summary += "  " + lines
	}
	l.add(" " + summary + against)
	for i := range changes {
		l.addItem(item{change: &changes[i]}, changeRow(changes[i], m.width))
	}
}

func changeRow(c git.Change, width int) string {
	counts := ui.Lines(c.Lines)
	const before = 3
	room := width - before
	if counts != "" {
		if rest := room - ui.Width(counts) - 1; rest >= minPathCells {
			room = rest
		} else {
			counts = ""
		}
	}
	dir, name := splitPath(shortPath(ui.Clean(c.Path), room))
	left := " " + ui.KindStyle(c.Kind).Render(c.Kind.Letter()) + " " + ui.Gray.Render(dir) + name
	return ui.Between(left, counts, width)
}

func splitPath(path string) (dir, name string) {
	cut := strings.LastIndex(strings.TrimSuffix(path, "/"), "/") + 1
	return path[:cut], path[cut:]
}

func shortPath(path string, width int) string {
	dir, name := splitPath(path)
	for shown := path; ; shown = "…/" + dir + name {
		if ui.Width(shown) <= width {
			return shown
		}
		_, rest, ok := strings.Cut(dir, "/")
		if !ok {
			return name
		}
		dir = rest
	}
}

func addCommits(l *layout, s *overview.Overview, width int) {
	heading := " " + ui.Bold.Render("Latest commits")
	if s.Base != "" {
		count := fmt.Sprint(len(s.Commits))
		if len(s.Commits) == overview.BranchCommits {
			count += "+"
		}
		heading = " " + ui.Bold.Render("Commits") + " " + count
	}
	l.add(heading)
	if len(s.Commits) == 0 {
		text := "No commits yet"
		if s.Base != "" {
			text = "Nothing that " + ui.Clean(git.ShortRef(s.Base)) + " does not have"
		}
		l.add(" " + ui.Gray.Render(text))
		return
	}
	now := time.Now()
	for i, c := range s.Commits {
		mark := " "
		if c.Unpushed {
			mark = ui.Yellow.Render("↑")
		}
		left := " " + mark + " " + ui.Gray.Render(c.Short) + " " + ui.Clean(c.Subject)
		l.addItem(item{commit: &s.Commits[i]}, ui.Between(left, ui.Gray.Render(ui.Ago(c.Time, now)), width))
	}
}

func short(text string, width int) string {
	return strings.TrimRight(ui.Fit(text, width), " ")
}
