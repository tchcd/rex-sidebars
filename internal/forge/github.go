package forge

import (
	"context"
	"strconv"
	"strings"
	"time"
)

type githubRequest struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	IsDraft     bool      `json:"isDraft"`
	URL         string    `json:"url"`
	HeadRefName string    `json:"headRefName"`
	BaseRefName string    `json:"baseRefName"`
	IsCross     bool      `json:"isCrossRepository"`
	UpdatedAt   time.Time `json:"updatedAt"`
	HeadOwner   struct {
		Login string `json:"login"`
	} `json:"headRepositoryOwner"`
}

func (r githubRequest) state() State {
	switch {
	case r.State == "MERGED":
		return Merged
	case r.State == "CLOSED":
		return Closed
	case r.IsDraft:
		return Draft
	default:
		return Open
	}
}

// Origin may be the user's own fork, with the request made to its parent.
func (r githubRequest) foreign(owner string) bool {
	return r.IsCross && !strings.EqualFold(r.HeadOwner.Login, owner)
}

func (r githubRequest) candidate(owner string) candidate {
	return candidate{
		ChangeRequest: ChangeRequest{
			Forge: GitHub, Number: r.Number, Title: r.Title, State: r.state(), URL: r.URL,
			Source: r.HeadRefName, Fork: r.foreign(owner), Target: r.BaseRefName,
		},
		updated: r.UpdatedAt,
	}
}

const githubFields = "--json=number,title,state,isDraft,url,headRefName,baseRefName,isCrossRepository,headRepositoryOwner,updatedAt"

func readGitHubNumber(ctx context.Context, t tool, owner string, number int) (*ChangeRequest, error) {
	var r githubRequest
	if err := t.read(ctx, &r, "pr", "view", strconv.Itoa(number), githubFields); err != nil {
		return nil, err
	}
	request := r.candidate(owner).ChangeRequest
	return addGitHubDetails(ctx, t, &request)
}

func readGitHub(ctx context.Context, t tool, owner, branch string) (*ChangeRequest, error) {
	var list []githubRequest
	err := t.read(ctx, &list, "pr", "list", "--head="+branch, "--state=all", "--limit=100", githubFields)
	if err != nil {
		return nil, err
	}
	candidates := make([]candidate, 0, len(list))
	for _, r := range list {
		candidates = append(candidates, r.candidate(owner))
	}
	request, err := pick(t, candidates)
	if err != nil {
		return nil, err
	}
	return addGitHubDetails(ctx, t, request)
}

func addGitHubDetails(ctx context.Context, t tool, request *ChangeRequest) (*ChangeRequest, error) {
	var details struct {
		Comments []struct{}    `json:"comments"`
		Checks   []githubCheck `json:"statusCheckRollup"`
	}
	err := t.read(ctx, &details, "pr", "view", strconv.Itoa(request.Number), "--json=comments,statusCheckRollup")
	if ReasonOf(err) == NoAnswer {
		return nil, err
	}
	// After any other error the request still stands: a token may be allowed to
	// see it but not its checks.
	request.Comments = len(details.Comments)
	request.Checks = githubChecks(details.Checks)
	return request, nil
}

type githubCheck struct {
	Name       string    `json:"name"`
	Workflow   string    `json:"workflowName"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	StartedAt  time.Time `json:"startedAt"`

	Context string `json:"context"`
	State   string `json:"state"`
}

// A check that was run again is listed once for each run, of which only the
// latest counts.
func githubChecks(list []githubCheck) Checks {
	type key struct{ workflow, name, context string }
	latest := map[key]int{}
	for i, c := range list {
		k := key{c.Workflow, c.Name, c.Context}
		if last, ok := latest[k]; !ok || !c.StartedAt.Before(list[last].StartedAt) {
			latest[k] = i
		}
	}

	var checks Checks
	for i, c := range list {
		if latest[key{c.Workflow, c.Name, c.Context}] != i {
			continue
		}
		name, result := c.Name, c.Conclusion
		if c.Context != "" {
			name, result = c.Context, c.State
		} else if c.Status != "COMPLETED" {
			result = ""
		}
		switch result {
		case "SUCCESS", "NEUTRAL", "SKIPPED":
			checks.Passed++
		case "FAILURE", "ERROR", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
			checks.fail(name)
		default:
			checks.Pending++
		}
	}
	return checks
}
