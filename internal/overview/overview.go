package overview

import (
	"context"
	"errors"
	"time"

	"github.com/tchcd/rex-sidebars/internal/git"
)

const (
	BranchCommits = 50
	latestCommits = 10
)

type Query struct {
	Root   string
	Branch string // empty for the one that is checked out

	Target    string // where the change request goes, if there is one
	RequestOf string // the branch that request is from
}

type Overview struct {
	Status     git.Status
	Ref        string // empty when the branch is checked out
	Missing    bool
	Fetched    time.Time
	Origin     string
	Target     string
	Base       string
	OnBase     bool
	Changes    []git.Change
	ChangesErr error
	Commits    []git.Commit
}

func Read(ctx context.Context, q Query) (Overview, error) {
	o, err := readBranch(ctx, q)
	if err != nil {
		return Overview{}, err
	}
	o.Fetched = git.LastFetch(ctx, q.Root)
	o.Origin = git.OriginURL(ctx, q.Root)
	if o.Status.Branch == q.RequestOf {
		o.Target = q.Target
	}
	if o.Status.Head == "" {
		return o, nil
	}
	o.Base, o.OnBase = findBase(ctx, q.Root, o.Status.Branch, o.Target)

	tip, limit := "HEAD", latestCommits
	if o.Ref != "" {
		tip = o.Ref
	}
	if o.Base != "" {
		limit = BranchCommits
		o.Changes, o.ChangesErr = git.ReadBranchChanges(ctx, q.Root, o.Base, tip)
	}
	o.Commits, err = git.ReadCommits(ctx, q.Root, o.Base, tip, pushedTo(ctx, q.Root, o), limit)
	return o, err
}

func readBranch(ctx context.Context, q Query) (Overview, error) {
	if q.Branch == "" || q.Branch == git.BranchName(q.Root) {
		status, err := git.ReadStatus(ctx, q.Root)
		return Overview{Status: status}, err
	}
	if !git.IsRepo(q.Root) {
		return Overview{}, errors.New("the repository is gone")
	}
	ref, head := git.FindBranch(ctx, q.Root, q.Branch)
	return Overview{Status: git.Status{Branch: q.Branch, Head: head}, Ref: ref, Missing: ref == ""}, nil
}

func findBase(ctx context.Context, root, branch, target string) (base string, onBase bool) {
	base = git.Base(ctx, root, branch)
	// Asking for the base of no branch tells a base branch from a repository
	// whose base is unknown.
	onBase = base == "" && git.Base(ctx, root, "") != ""
	if ref := git.OriginRef(target); target != "" && git.RefExists(ctx, root, ref) {
		base = ref
	}
	return base, onBase
}

func pushedTo(ctx context.Context, root string, o Overview) string {
	switch {
	case o.Status.Tracked:
		return "@{upstream}"
	case o.Status.Branch == "":
		return ""
	case git.RefExists(ctx, root, git.OriginRef(o.Status.Branch)): // pushed without -u
		return git.OriginRef(o.Status.Branch)
	default:
		return o.Base // never pushed, so all of its own commits are not
	}
}
