package overview

import (
	"context"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/git"
)

type LinkedRequest struct {
	Request *forge.ChangeRequest
	Root    string
	Branch  string // empty when it is checked out in Root
}

// FindRequest returns nil for a link that is not worth showing: to a project
// that is not in the workspace, or to a request from a fork or one that is over.
func FindRequest(ctx context.Context, dir string, link forge.Link) (*LinkedRequest, error) {
	roots, origin := reposOf(ctx, dir, link)
	if len(roots) == 0 {
		return nil, nil
	}
	request, err := forge.ReadNumber(ctx, roots[0], origin, link.Number)
	if err != nil {
		return nil, err
	}
	if !request.IsOpen() || request.Fork || request.Source == "" {
		return nil, nil
	}
	root, branch := locate(ctx, roots, request.Source)
	return &LinkedRequest{Request: request, Root: root, Branch: branch}, nil
}

func reposOf(ctx context.Context, dir string, link forge.Link) (roots []string, origin string) {
	var worktrees []string
	for _, root := range git.OpenWorkspace(ctx, dir).Choices() {
		address := git.OriginURL(ctx, root)
		if !link.Of(address) {
			continue
		}
		origin = address
		if git.IsWorktree(root) {
			worktrees = append(worktrees, root)
		} else {
			roots = append(roots, root)
		}
	}
	return append(roots, worktrees...), origin // people know a repository by its main folder
}

func locate(ctx context.Context, roots []string, source string) (root, branch string) {
	for _, root := range roots {
		if git.BranchName(root) == source {
			return root, ""
		}
	}
	for _, root := range roots {
		if folder := git.Worktrees(ctx, root)[source]; folder != "" {
			return folder, ""
		}
	}
	for _, root := range roots {
		if ref, _ := git.FindBranch(ctx, root, source); ref != "" {
			return root, source
		}
	}
	return roots[0], source
}
