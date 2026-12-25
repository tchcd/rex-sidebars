package sidebar

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/rex"
	"github.com/tchcd/rex-sidebars/internal/ui"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

type Env struct {
	Icons ui.Icons

	anchor     string
	rex        rex.Client
	executable string
	settings   settings
}

type AnchorClosedMsg struct{}

type NoticeMsg struct {
	Text  string
	Error bool
}

func notice(err error) tea.Msg {
	if err == nil {
		return nil
	}
	return NoticeMsg{Text: err.Error(), Error: true}
}

func (e Env) WatchAnchor() tea.Cmd {
	if e.anchor == "" {
		return nil
	}
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		panes, err := e.rex.Panes(context.Background(), e.anchor)
		if err == nil {
			if _, ok := rex.Find(panes, e.anchor); !ok {
				return AnchorClosedMsg{}
			}
			return AnchorOpenMsg{}
		}
		// The anchor names the session to ask, so asking fails once it is
		// gone. Our own pane tells that apart from Rex not answering.
		if self := rex.CurrentPane(); self != "" {
			if panes, err := e.rex.Panes(context.Background(), self); err == nil {
				if _, ok := rex.Find(panes, e.anchor); !ok {
					return AnchorClosedMsg{}
				}
			}
		}
		return AnchorOpenMsg{}
	})
}

type AnchorOpenMsg struct{}

const viewerLabel = "Viewer"

func (e Env) OpenViewer(r viewer.Request) tea.Cmd {
	command := append([]string{e.executable, "view"}, e.settings.args()...)
	owner := e.anchor
	if owner == "" {
		owner = e.pane()
	}
	if owner == "" {
		return e.open(viewerLabel, r.Root, append(command, r.Args()...))
	}
	command = append(append(command, "--anchor="+owner), r.Args()...)
	return func() tea.Msg { return notice(e.showInViewer(owner, r, command)) }
}

func (e Env) showInViewer(owner string, r viewer.Request, command []string) error {
	ctx := context.Background()
	unlock, err := lockState(owner, "viewer.lock")
	if err != nil {
		return err
	}
	defer unlock()
	panes, err := e.rex.Panes(ctx, e.pane())
	if err != nil {
		return err
	}
	if open, ok := findSidebar(panes, viewerLabel, owner); ok {
		if err := writeState(open.ID, "opener", e.pane()); err != nil {
			return err
		}
		if err := askViewer(open.ID, r); err != nil {
			return err
		}
		return e.rex.Focus(ctx, open.ID)
	}
	opened, err := e.rex.Float(ctx, e.pane(), viewerLabel, r.Root, command)
	if err != nil {
		return err
	}
	return errors.Join(writeState(opened, "anchor", owner), writeState(opened, "opener", e.pane()))
}

// When a floating window closes, Rex gives the focus to the anchor pane, even
// if the window was opened from a sidebar.
func (e Env) focusOpener() {
	self := rex.CurrentPane()
	opener, _ := readState(self, "opener")
	if opener == "" {
		return
	}
	removeState(self, "opener")
	_ = e.rex.Focus(context.Background(), opener) // it may be closed by now
}

func (e Env) OpenEditor(path string) tea.Cmd {
	return e.open(ui.Clean(filepath.Base(path)), filepath.Dir(path), append(e.Editor(), path))
}

func (e Env) open(label, dir string, command []string) tea.Cmd {
	if pane := e.pane(); pane != "" {
		return func() tea.Msg {
			wrapped := append([]string{e.executable, "edit", "--"}, command...)
			opened, err := e.rex.Float(context.Background(), pane, label, dir, wrapped)
			if err != nil {
				return notice(err)
			}
			return notice(writeState(opened, "opener", pane))
		}
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = dir
	return tea.ExecProcess(cmd, notice)
}

func (e Env) pane() string {
	if self := rex.CurrentPane(); self != "" {
		return self
	}
	return e.anchor
}

func (e Env) Editor() []string { return e.settings.editorCommand() }

func (e Env) TypePath(path string) tea.Cmd {
	return func() tea.Msg {
		if e.anchor == "" {
			return NoticeMsg{Text: "There is no pane to type into", Error: true}
		}
		// A line break in a name would send whatever is in the prompt.
		if strings.ContainsFunc(path, breaksLine) {
			return NoticeMsg{Text: "This name has control characters", Error: true}
		}
		// The pane may hold a shell, which would run what such a name says.
		if strings.ContainsAny(path, "`;&|<>\"\\!") || strings.Contains(path, "$(") || strings.Contains(path, "${") || strings.Contains(path, "$[") {
			return NoticeMsg{Text: "This name is not safe to type", Error: true}
		}
		if dir, err := e.rex.Directory(context.Background(), e.anchor); err == nil {
			path = relativeTo(dir, path)
		}
		if strings.ContainsFunc(path, needsQuotes) {
			path = `"` + path + `"`
		}
		if err := e.rex.Type(context.Background(), e.anchor, "@"+path+" "); err != nil {
			return notice(err)
		}
		return NoticeMsg{Text: "Typed the path, not sent"}
	}
}

func breaksLine(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// Shells give a meaning to many signs, brackets among them, so only those that
// are known to have none in the middle of a word go without quotes.
func needsQuotes(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-+,@%:", r)
}

func (e Env) MentionedRequests() []forge.Link {
	const enough, limit = 256 << 10, 5
	if e.anchor == "" {
		return nil
	}
	text, err := e.rex.Output(context.Background(), e.anchor, enough)
	if err != nil {
		return nil
	}
	return forge.LastLinks(text, limit)
}

func relativeTo(dir, path string) string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return path
}

func (e Env) OpenURL(url string) tea.Cmd {
	return func() tea.Msg {
		if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
			return notice(fmt.Errorf("not a web address: %s", ui.Clean(url)))
		}
		opener := "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
		return notice(exec.Command(opener, url).Run())
	}
}

func (e Env) ShowRepo(root string) tea.Cmd {
	return func() tea.Msg {
		if e.anchor == "" {
			return NoticeMsg{Text: "There is no repo sidebar here", Error: true}
		}
		if err := writeState(e.anchor, "repo", root); err != nil {
			return notice(err)
		}
		panes, err := e.rex.Panes(context.Background(), e.anchor)
		if err != nil {
			return notice(err)
		}
		if _, ok := findSidebar(panes, RepoSidebar, e.anchor); !ok {
			return NoticeMsg{Text: "Open the repo sidebar first", Error: true}
		}
		return NoticeMsg{Text: "Shown in the repo sidebar"}
	}
}

func (e Env) RequestedRepo() (string, time.Time) {
	if e.anchor == "" {
		return "", time.Time{}
	}
	return readState(e.anchor, "repo")
}
