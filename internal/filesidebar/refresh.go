package filesidebar

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const (
	openEvery   = 2 * time.Second
	closedEvery = 30 * time.Second
	maxStatuses = 4
)

type refresh struct {
	workspace   bool
	workspaceAt time.Time
	folders     bool
	statuses    int
	queue       []string
}

type repository struct {
	root    string
	branch  string
	state   gitState
	busy    bool
	readAt  time.Time
	took    time.Duration
	problem string
}

type gitState struct {
	marks    map[string]git.Kind
	covered  map[string]git.Kind
	oldPaths map[string]string
	deleted  map[string][]entry
}

type (
	tickMsg      struct{}
	workspaceMsg git.Workspace
	foldersMsg   struct {
		folders  map[string]listing
		branches map[string]string
	}
	statusMsg struct {
		root  string
		state gitState
		err   error
	}
)

func tick() tea.Cmd {
	return tea.Tick(openEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *model) refreshDue() tea.Cmd {
	if m.workspace.Root == "" {
		return nil
	}
	var workspace tea.Cmd
	if time.Since(m.refresh.workspaceAt) >= closedEvery {
		workspace = m.readWorkspace(m.workspace.Root)
	}
	for _, root := range m.workspace.Repos {
		if m.repos[root].due(m.open[root]) {
			m.queueStatus(root)
		}
	}
	return tea.Batch(workspace, m.readFolders(), m.startStatuses())
}

// A repository that takes long to read is read less often, so that it does not
// keep git busy.
func (r *repository) due(open bool) bool {
	if !open {
		return time.Since(r.readAt) >= closedEvery
	}
	return r.took < openEvery/4 || time.Since(r.readAt) >= 5*r.took
}

func (m *model) refreshAll() tea.Cmd {
	if m.workspace.Root == "" {
		return nil
	}
	for _, root := range m.workspace.Repos {
		m.queueStatus(root)
	}
	return tea.Batch(m.readWorkspace(m.workspace.Root), m.readFolders(), m.startStatuses())
}

func (m *model) readWorkspace(dir string) tea.Cmd {
	if m.refresh.workspace {
		return nil
	}
	m.refresh.workspace = true
	return func() tea.Msg { return workspaceMsg(git.OpenWorkspace(context.Background(), dir)) }
}

func (m *model) gotWorkspace(msg workspaceMsg) tea.Cmd {
	m.refresh.workspace = false
	m.refresh.workspaceAt = time.Now()
	m.workspace = git.Workspace(msg)
	m.open[m.workspace.Root] = true

	repos := make(map[string]*repository, len(m.workspace.Repos))
	for _, root := range m.workspace.Repos {
		if repos[root] = m.repos[root]; repos[root] == nil {
			repos[root] = &repository{root: root}
		}
	}
	m.repos = repos
	m.rebuild()
	return m.refreshDue()
}

func (m *model) readFolders() tea.Cmd {
	if m.refresh.folders {
		return nil
	}
	m.refresh.folders = true
	dirs, repos := m.openFolders(), m.workspace.Repos
	return func() tea.Msg {
		msg := foldersMsg{folders: make(map[string]listing, len(dirs)), branches: make(map[string]string, len(repos))}
		for _, dir := range dirs {
			msg.folders[dir] = listFolder(dir)
		}
		for _, root := range repos {
			msg.branches[root] = git.BranchName(root)
		}
		return msg
	}
}

func (m *model) gotFolders(msg foldersMsg) tea.Cmd {
	m.refresh.folders = false
	var notice tea.Cmd
	for dir, list := range msg.folders {
		_, known := m.folders[dir]
		if !known && list.err != nil && !errors.Is(list.err, fs.ErrNotExist) {
			notice = m.say(sidebar.NoticeMsg{Text: "Cannot read " + ui.Clean(filepath.Base(dir)), Error: true})
		}
		m.folders[dir] = list
	}
	for root, branch := range msg.branches {
		if repo := m.repos[root]; repo != nil {
			repo.branch = branch
		}
	}
	m.rebuild()

	unread := func(dir string) bool { _, ok := m.folders[dir]; return !ok }
	if slices.ContainsFunc(m.openFolders(), unread) {
		return tea.Batch(notice, m.readFolders())
	}
	return notice
}

func (m *model) queueStatus(root string) {
	if repo := m.repos[root]; repo != nil && !repo.busy {
		repo.busy = true
		m.refresh.queue = append(m.refresh.queue, root)
	}
}

func (m *model) startStatuses() tea.Cmd {
	var cmds []tea.Cmd
	for m.refresh.statuses < maxStatuses && len(m.refresh.queue) > 0 {
		root := m.refresh.queue[0]
		m.refresh.queue = m.refresh.queue[1:]
		repo := m.repos[root]
		if repo == nil {
			continue
		}
		repo.readAt = time.Now()
		m.refresh.statuses++
		cmds = append(cmds, readStatus(root))
	}
	return tea.Batch(cmds...)
}

func readStatus(root string) tea.Cmd {
	return func() tea.Msg {
		status, err := git.ReadStatusWithIgnored(context.Background(), root)
		if err != nil {
			return statusMsg{root: root, err: err}
		}
		return statusMsg{root: root, state: newGitState(root, status)}
	}
}

func (m *model) gotStatus(msg statusMsg) tea.Cmd {
	m.refresh.statuses--
	next := m.startStatuses()
	repo := m.repos[msg.root]
	if repo == nil {
		return next
	}
	repo.busy = false
	repo.took = time.Since(repo.readAt)
	if msg.err != nil {
		problem := ui.Clean(filepath.Base(msg.root) + ": " + msg.err.Error())
		if problem == repo.problem {
			return next
		}
		repo.problem = problem
		return tea.Batch(next, m.say(sidebar.NoticeMsg{Text: problem, Error: true}))
	}
	repo.problem = ""
	repo.state = msg.state
	m.rebuild()
	return next
}

func newGitState(root string, status git.Status) gitState {
	s := gitState{
		marks:    status.Marks(root),
		covered:  map[string]git.Kind{},
		oldPaths: map[string]string{},
		deleted:  map[string][]entry{},
	}
	for _, path := range status.Ignored {
		if strings.HasSuffix(path, "/") {
			s.covered[filepath.Join(root, filepath.FromSlash(path))] = git.Ignored
		}
	}
	withFolder := map[string]bool{root: true}
	for _, change := range status.Changes {
		path := filepath.Join(root, filepath.FromSlash(change.Path))
		switch change.Kind {
		case git.Untracked:
			if strings.HasSuffix(change.Path, "/") {
				s.covered[path] = git.Untracked
			}
		case git.Renamed:
			s.oldPaths[path] = change.OldPath
		case git.Deleted:
			dir := filepath.Dir(path)
			s.deleted[dir] = append(s.deleted[dir], entry{name: filepath.Base(path), gone: true})
			for ; !withFolder[dir]; dir = filepath.Dir(dir) {
				withFolder[dir] = true
				above := filepath.Dir(dir)
				s.deleted[above] = append(s.deleted[above], entry{name: filepath.Base(dir), dir: true, gone: true})
			}
		}
	}
	return s
}
