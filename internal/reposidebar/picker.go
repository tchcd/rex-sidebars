package reposidebar

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const pickerHead = 2

type picker struct {
	title   string
	none    string
	key     string
	loaded  bool
	all     []choice
	choices []choice
	query   string
	list    ui.List
	clicked int
}

type choice struct {
	root    string
	branch  string
	name    string
	note    string
	current bool
}

type choicesMsg struct {
	picker  *picker
	choices []choice
}

func (m *model) pickRepository() tea.Cmd {
	p := &picker{title: "Repositories", none: "No git repositories here", key: "ctrl+s", clicked: -1}
	dir, current, icon := m.dir, m.root(), m.env.Icons.Branch
	m.picker = p
	return func() tea.Msg {
		ctx := context.Background()
		var choices []choice
		for _, root := range git.ByWork(ctx, git.OpenWorkspace(ctx, dir).Choices()) {
			choices = append(choices, choice{
				root: root, name: filepath.Base(root), note: ui.Label(icon, ui.Clean(git.BranchName(root))), current: root == current,
			})
		}
		return choicesMsg{picker: p, choices: choices}
	}
}

func (m *model) pickBranch() tea.Cmd {
	r := m.repo
	if r == nil || r.state == nil {
		return nil
	}
	p := &picker{title: "Branches", none: "No branches yet", key: "ctrl+b", clicked: -1}
	root, current := r.root, r.state.Status.Branch
	m.picker = p
	return func() tea.Msg {
		ctx := context.Background()
		branches, err := git.Branches(ctx, root)
		if err != nil {
			return choicesMsg{picker: p}
		}
		now := time.Now()
		choices := make([]choice, 0, len(branches))
		for _, b := range branches {
			when := b.Worked
			if when.IsZero() {
				when = b.Time
			}
			c := choice{root: root, branch: b.Name, name: b.Name, note: ui.Ago(when, now), current: b.Name == current}
			if dir := b.Folder; dir != "" {
				c.root, c.branch = dir, ""
				if dir != root {
					c.note = ui.Clean(filepath.Base(dir)) + "  " + c.note
				}
			}
			choices = append(choices, c)
		}
		return choicesMsg{picker: p, choices: choices}
	}
}

func (p *picker) fill(choices []choice, height int) {
	p.loaded, p.all = true, choices
	p.filter(height)
}

func (p *picker) filter(height int) {
	words := strings.Fields(strings.ToLower(p.query))
	p.choices, p.clicked = nil, -1
	for _, c := range p.all {
		name := strings.ToLower(c.name)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
			p.choices = append(p.choices, c)
		}
	}
	p.list = ui.List{}
	if len(words) == 0 {
		p.list.Cursor = max(0, slices.IndexFunc(p.choices, func(c choice) bool { return c.current }))
	}
	p.list.Reveal(len(p.choices), height)
}

func (m *model) pressPicker(key, text string) tea.Cmd {
	p, height := m.picker, m.bodyHeight(pickerHead)
	switch {
	case text != "":
		p.query += text
		p.filter(height)
	case key == "backspace" && p.query != "":
		runes := []rune(p.query)
		p.query = string(runes[:len(runes)-1])
		p.filter(height)
	case key == "esc" || key == p.key:
		m.picker = nil
	case key == "enter":
		if len(p.choices) == 0 {
			return nil
		}
		m.picker = nil
		m.trail.open = forge.Link{}
		c := p.choices[p.list.Cursor]
		return m.show(c.root, c.branch)
	case key != "":
		p.clicked = -1
		p.list.Move(key, len(p.choices), height)
	}
	return nil
}

func (m *model) clickPicker(y int) tea.Cmd {
	p := m.picker
	row := y - pickerHead
	if row < 0 || row >= m.bodyHeight(pickerHead) || row+p.list.Offset >= len(p.choices) {
		return nil
	}
	p.list.Cursor = row + p.list.Offset
	if p.clicked == p.list.Cursor {
		return m.pressPicker("enter", "")
	}
	p.clicked = p.list.Cursor
	return nil
}

func (p *picker) view(width, height int, focused bool) []string {
	field := ui.Gray.Render("type to find")
	if p.query != "" {
		field = ui.Clean(p.query) + ui.Reverse.Render(" ")
	}
	lines := []string{" " + ui.Bold.Render(p.title), " " + field}
	if len(p.choices) == 0 {
		text := "Reading…"
		switch {
		case p.loaded && len(p.all) == 0:
			text = p.none
		case p.loaded:
			text = "Nothing matches"
		}
		return append(lines, " "+ui.Gray.Render(text))
	}
	for i := p.list.Offset; i < min(len(p.choices), p.list.Offset+height); i++ {
		c := p.choices[i]
		mark := "  "
		if c.current {
			mark = "● "
		}
		name := " " + ui.Green.Render(mark) + ui.Clean(c.name)
		note := short(c.note, max(width/3, width-ui.Width(name)-1))
		lines = append(lines, ui.Row(ui.Between(name, ui.Gray.Render(note), width), width, i == p.list.Cursor, focused))
	}
	return lines
}
