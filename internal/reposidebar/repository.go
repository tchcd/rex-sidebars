package reposidebar

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/overview"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

type repository struct {
	root           string
	branch         string
	number         int
	numberBranch   string
	state          *overview.Overview
	err            error
	reading, again bool
	lookup         *lookup

	scopeChosen bool
	branchScope bool

	cursor   int
	selected string
	clicked  string
	offset   int
}

func (r *repository) read() tea.Cmd {
	if r.reading {
		r.again = true
		return nil
	}
	r.reading = true
	query := overview.Query{Root: r.root, Branch: r.branch, Target: r.target()}
	if r.lookup != nil {
		query.RequestOf = r.lookup.branch
	}
	return func() tea.Msg {
		state, err := overview.Read(context.Background(), query)
		return stateMsg{repo: r, state: state, err: err, gone: err != nil && !git.IsRepo(query.Root)}
	}
}

func (r *repository) target() string {
	if r.lookup == nil || r.lookup.request == nil || !r.lookup.request.IsOpen() {
		return ""
	}
	return r.lookup.request.Target
}

// On the first item it shows what is above it too, which no key could reach
// otherwise.
func (r *repository) reveal(l layout, height int) {
	line := l.lineOf(r.cursor)
	page := ui.List{Cursor: line, Offset: r.offset}
	page.Reveal(len(l.body), height)
	if r.cursor == 0 && line < height {
		page.Offset = 0
	}
	r.offset = page.Offset
}
