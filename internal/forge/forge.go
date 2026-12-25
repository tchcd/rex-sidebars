package forge

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

type Forge int

const (
	GitHub Forge = iota + 1
	GitLab
)

func (f Forge) String() string {
	switch f {
	case GitHub:
		return "GitHub"
	case GitLab:
		return "GitLab"
	default:
		return "unknown forge"
	}
}

func (f Forge) Word() string {
	if f == GitLab {
		return "MR"
	}
	return "PR"
}

type State int

const (
	Open State = iota
	Draft
	Merged
	Closed
)

func (s State) String() string {
	switch s {
	case Draft:
		return "Draft"
	case Merged:
		return "Merged"
	case Closed:
		return "Closed"
	default:
		return "Open"
	}
}

type ChangeRequest struct {
	Forge    Forge
	Number   int
	Title    string
	State    State
	URL      string
	Source   string
	Fork     bool
	Target   string
	Comments int
	Checks   Checks
}

func (c ChangeRequest) Label() string {
	if c.Forge == GitLab {
		return fmt.Sprintf("MR !%d", c.Number)
	}
	return fmt.Sprintf("PR #%d", c.Number)
}

func (c ChangeRequest) IsOpen() bool { return c.State == Open || c.State == Draft }

type Checks struct {
	Passed, Failed, Pending int
	FailedNames             []string
}

func (c *Checks) fail(name string) {
	c.Failed++
	c.FailedNames = append(c.FailedNames, name)
}

type Reason int

const (
	Failed Reason = iota
	NoRequest
	NotInstalled
	NotLoggedIn
	NoAnswer
	Unsupported
)

type Error struct {
	Reason Reason
	Forge  Forge
	Tool   string
	Host   string
	Detail string
}

func ReasonOf(err error) Reason {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return Failed
}

func (e *Error) Error() string {
	switch e.Reason {
	case NoRequest:
		return "no " + e.Forge.Word() + " for this branch"
	case NotInstalled:
		if e.Tool == "" {
			return "neither gh nor glab is installed"
		}
		return e.Tool + " is not installed"
	case NotLoggedIn:
		return e.Tool + " is not logged in to " + e.Host
	case NoAnswer:
		return "no answer from " + e.Host
	case Unsupported:
		return "origin is not on GitHub or GitLab"
	default:
		return e.Tool + ": " + e.Detail
	}
}

func Read(ctx context.Context, root, originURL, branch string) (*ChangeRequest, error) {
	t, err := chooseTool(ctx, root, hostOf(originURL))
	if err != nil {
		return nil, err
	}
	if t.forge == GitLab {
		return readGitLab(ctx, t, projectURL(originURL), branch)
	}
	return readGitHub(ctx, t, ownerOf(originURL), branch)
}

func ReadNumber(ctx context.Context, root, originURL string, number int) (*ChangeRequest, error) {
	t, err := chooseTool(ctx, root, hostOf(originURL))
	if err != nil {
		return nil, err
	}
	if t.forge == GitLab {
		return readGitLabNumber(ctx, t, projectURL(originURL), number)
	}
	return readGitHubNumber(ctx, t, ownerOf(originURL), number)
}

type candidate struct {
	ChangeRequest
	updated time.Time
}

// A branch of a fork may have the same name by chance, so the repository's own
// come first; then open ones, then the latest.
func pick(t tool, list []candidate) (*ChangeRequest, error) {
	if len(list) == 0 {
		return nil, t.fail(NoRequest, "")
	}
	best := slices.MaxFunc(list, func(a, b candidate) int {
		return cmp.Or(
			prefer(!a.Fork, !b.Fork),
			prefer(a.IsOpen(), b.IsOpen()),
			a.updated.Compare(b.updated),
		)
	})
	return &best.ChangeRequest, nil
}

func prefer(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}
