package reposidebar

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

type lookup struct {
	branch, origin string
	number         int
	head           string
	asked          time.Time
	reading, again bool

	request *forge.ChangeRequest
	read    time.Time
	err     error
}

type requestMsg struct {
	lookup  *lookup
	request *forge.ChangeRequest
	err     error
}

func (r *repository) followBranch() tea.Cmd {
	branch, head := r.state.Status.Branch, r.state.Status.Head
	if branch == "" || head == "" && branch != r.numberBranch || r.state.OnBase {
		r.lookup = nil
		return nil
	}
	if r.lookup == nil || r.lookup.branch != branch || r.lookup.origin != r.state.Origin {
		r.lookup = &lookup{branch: branch, origin: r.state.Origin}
		if branch == r.numberBranch {
			r.lookup.number = r.number
		}
	}
	if r.lookup.head == head && !r.lookup.asked.IsZero() {
		return nil
	}
	r.lookup.head = head
	return r.ask()
}

func (r *repository) ask() tea.Cmd {
	if r.lookup == nil {
		return nil
	}
	return r.lookup.ask(r.root)
}

func (r *repository) askWhenDue() tea.Cmd {
	if l := r.lookup; l == nil || l.reading || time.Since(l.asked) < requestEvery {
		return nil
	}
	return r.ask()
}

func (l *lookup) ask(root string) tea.Cmd {
	if l.reading {
		l.again = true
		return nil
	}
	l.reading, l.asked = true, time.Now()
	origin, branch, number := l.origin, l.branch, l.number
	return func() tea.Msg {
		if number != 0 {
			request, err := forge.ReadNumber(context.Background(), root, origin, number)
			return requestMsg{lookup: l, request: request, err: err}
		}
		request, err := forge.Read(context.Background(), root, origin, branch)
		return requestMsg{lookup: l, request: request, err: err}
	}
}

func (l *lookup) got(msg requestMsg, root string) tea.Cmd {
	l.reading, l.err = false, msg.err
	reason := forge.ReasonOf(msg.err)
	switch {
	case msg.err == nil:
		l.request, l.read = msg.request, time.Now()
	case reason != forge.NoAnswer && reason != forge.Failed:
		l.request = nil
	}
	if l.again {
		l.again = false
		return l.ask(root)
	}
	return nil
}

func (l *lookup) problem() string {
	var e *forge.Error
	if !errors.As(l.err, &e) {
		return ui.Clean(l.err.Error())
	}
	word := e.Forge.Word()
	switch e.Reason {
	case forge.NoRequest:
		return "No " + word + " for this branch"
	case forge.NotInstalled:
		if e.Tool == "" {
			return "Install gh or glab to see it"
		}
		return "Install " + e.Tool + " to see the " + word
	case forge.NotLoggedIn:
		return "Log in with: " + e.Tool + " auth login"
	case forge.Unsupported:
		switch {
		case l.origin == "":
			return "No remote called origin"
		case e.Host == "":
			return "Not on GitHub or GitLab"
		}
		return "No gh or glab login for " + ui.Clean(e.Host)
	case forge.NoAnswer:
		if l.request != nil {
			return "No answer, this is " + age(l.read) + " old"
		}
		return "No answer from " + e.Forge.String()
	default:
		if l.request != nil {
			return "Failed, this is " + age(l.read) + " old"
		}
		return ui.Clean(e.Error())
	}
}

func age(t time.Time) string {
	if text := ui.Ago(t, time.Now()); text != "now" {
		return text
	}
	return "1m"
}
