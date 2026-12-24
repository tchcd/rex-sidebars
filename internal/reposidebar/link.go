package reposidebar

import (
	"context"
	"path"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/overview"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const (
	linkEvery   = 2 * time.Second
	linkAtMost  = 15 * time.Second
	linkPatient = 10

	maxLinked = 3
)

type trail struct {
	seen    map[forge.Link]int
	open    forge.Link
	linked  []*linked
	retryAt time.Time
}

type linked struct {
	link   forge.Link
	name   string
	mark   string
	source string
	repo   *repository
	over   bool
}

type (
	linksMsg struct {
		links []forge.Link
		took  time.Duration
	}
	linkedMsg struct {
		link  forge.Link
		found *overview.LinkedRequest
		err   error
	}
)

func (m *model) watchLinks(after time.Duration) tea.Cmd {
	env := m.env
	return tea.Tick(after, func(time.Time) tea.Msg {
		start := time.Now()
		return linksMsg{links: env.MentionedRequests(), took: time.Since(start)}
	})
}

// A link that was seen before may only have scrolled back into view.
func (m *model) gotLinks(msg linksMsg) tea.Cmd {
	cmds := []tea.Cmd{m.watchLinks(min(max(linkEvery, linkPatient*msg.took), linkAtMost))}
	t, dir := &m.trail, m.dir
	if time.Now().Before(t.retryAt) {
		return cmds[0]
	}
	if t.seen == nil {
		t.seen = map[forge.Link]int{}
	}
	for i, link := range msg.links {
		if _, old := t.seen[link]; old {
			continue
		}
		t.seen[link] = len(t.seen)
		if i == len(msg.links)-1 {
			t.open = link
		}
		cmds = append(cmds, func() tea.Msg {
			found, err := overview.FindRequest(context.Background(), dir, link)
			return linkedMsg{link: link, found: found, err: err}
		})
	}
	return tea.Batch(cmds...)
}

func (m *model) gotLinked(msg linkedMsg) tea.Cmd {
	t := &m.trail
	if forge.ReasonOf(msg.err) == forge.NoAnswer {
		delete(t.seen, msg.link)
		t.retryAt = time.Now().Add(requestEvery)
		return nil
	}
	if msg.found == nil {
		return nil
	}

	request, root, branch := msg.found.Request, msg.found.Root, msg.found.Branch
	label := request.Label()
	l := &linked{
		link: msg.link, name: path.Base(msg.link.Project), mark: label[strings.Index(label, " ")+1:], source: request.Source,
		repo: &repository{root: root, branch: branch},
	}
	if r := m.repo; r != nil && r.root == root && r.branch == branch {
		l.repo = r
	}
	if r := l.repo; r.number != msg.link.Number || r.numberBranch != l.source {
		r.number, r.numberBranch = msg.link.Number, l.source
		r.lookup = nil // it was for the branch, which may have several
	}
	var opened tea.Cmd
	m.keepPlace(func() {
		t.linked = append(t.linked, l)
		slices.SortFunc(t.linked, func(a, b *linked) int { return t.seen[a.link] - t.seen[b.link] })
		for len(t.linked) > maxLinked {
			t.linked = t.linked[1:]
		}
	})
	if msg.link == t.open {
		m.picker = nil
		opened = tea.Batch(m.showLinked(l), m.say(sidebar.NoticeMsg{Text: "Opened " + label}))
	}
	return opened
}

func (m *model) showLinked(l *linked) tea.Cmd {
	// The folder may be on another branch by now.
	if l.repo.branch == "" && git.BranchName(l.repo.root) != l.source {
		l.repo = &repository{root: l.repo.root, branch: l.source, number: l.link.Number, numberBranch: l.source}
	}
	return m.turnTo(l.repo)
}

func (m *model) nextLinked(by int) tea.Cmd {
	list := m.trail.linked
	if !m.canSwitch() {
		return nil
	}
	m.trail.open = forge.Link{}
	at := slices.IndexFunc(list, m.isShown)
	if at < 0 && by < 0 {
		at = 0
	}
	return m.showLinked(list[(at+by+len(list))%len(list)])
}

func (m *model) isShown(l *linked) bool { return l.repo == m.repo }

func (m *model) canSwitch() bool {
	return slices.ContainsFunc(m.trail.linked, func(l *linked) bool { return !m.isShown(l) })
}

func (m *model) forgetFinished() {
	m.trail.linked = slices.DeleteFunc(m.trail.linked, func(l *linked) bool { return l.over && !m.isShown(l) })
}

func (m *model) linkedLine(width int) line {
	const gap = " · "
	texts := make([]string, len(m.trail.linked))
	room := width - 1
	for i, l := range m.trail.linked {
		texts[i] = ui.Clean(l.name) + " " + l.mark
		room -= ui.Width(texts[i])
	}
	room -= (len(texts) - 1) * ui.Width(gap)
	for i, l := range m.trail.linked {
		if room < 0 && !m.isShown(l) {
			room += ui.Width(texts[i]) - ui.Width(l.mark)
			texts[i] = l.mark
		}
	}
	row := line{text: " ", item: -1}
	at := 1
	for i, l := range m.trail.linked {
		if i > 0 {
			row.text += ui.Gray.Render(gap)
			at += ui.Width(gap)
		}
		style := ui.Gray
		if m.isShown(l) {
			style = ui.Bold.With(ui.Cyan)
		}
		row.text += style.Render(texts[i])
		end := at + ui.Width(texts[i])
		row.zones = append(row.zones, zone{from: at, to: end, action: showLinked, index: i})
		at = end
	}
	return row
}
