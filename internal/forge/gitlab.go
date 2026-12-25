package forge

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

type gitlabRequest struct {
	IID             int       `json:"iid"`
	Title           string    `json:"title"`
	State           string    `json:"state"`
	Draft           bool      `json:"draft"`
	WebURL          string    `json:"web_url"`
	UserNotesCount  int       `json:"user_notes_count"`
	SourceBranch    string    `json:"source_branch"`
	TargetBranch    string    `json:"target_branch"`
	SourceProjectID int       `json:"source_project_id"`
	TargetProjectID int       `json:"target_project_id"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (r gitlabRequest) state() State {
	switch {
	case r.State == "merged":
		return Merged
	case r.State == "closed":
		return Closed
	case r.Draft:
		return Draft
	default: // "locked" too: it is being merged at this moment
		return Open
	}
}

func (r gitlabRequest) candidate() candidate {
	return candidate{
		ChangeRequest: ChangeRequest{
			Forge: GitLab, Number: r.IID, Title: r.Title, State: r.state(), URL: r.WebURL,
			Source: r.SourceBranch, Fork: r.SourceProjectID != r.TargetProjectID, Target: r.TargetBranch, Comments: r.UserNotesCount,
		},
		updated: r.UpdatedAt,
	}
}

// Only the view of one request has these: a list does not say which pipeline is
// the latest.
type gitlabDetails struct {
	Pipeline *struct {
		ID        int `json:"id"`
		ProjectID int `json:"project_id"`
	} `json:"head_pipeline"`
}

func readGitLabNumber(ctx context.Context, t tool, project string, number int) (*ChangeRequest, error) {
	var r struct {
		gitlabRequest
		gitlabDetails
	}
	if err := t.read(ctx, &r, "mr", "view", strconv.Itoa(number), "--repo="+project, "--output=json"); err != nil {
		return nil, err
	}
	request := r.candidate().ChangeRequest
	return addGitLabChecks(ctx, t, &request, r.gitlabDetails)
}

func readGitLab(ctx context.Context, t tool, project, branch string) (*ChangeRequest, error) {
	var list []gitlabRequest
	err := t.read(ctx, &list, "mr", "list", "--repo="+project, "--source-branch="+branch, "--all", "--per-page=100", "--output=json")
	if err != nil {
		return nil, err
	}
	candidates := make([]candidate, 0, len(list))
	for _, r := range list {
		candidates = append(candidates, r.candidate())
	}
	request, err := pick(t, candidates)
	if err != nil {
		return nil, err
	}

	var details gitlabDetails
	err = t.read(ctx, &details, "mr", "view", strconv.Itoa(request.Number), "--repo="+project, "--output=json")
	if ReasonOf(err) == NoAnswer {
		return nil, err
	}
	return addGitLabChecks(ctx, t, request, details)
}

func addGitLabChecks(ctx context.Context, t tool, request *ChangeRequest, details gitlabDetails) (*ChangeRequest, error) {
	if details.Pipeline == nil {
		return request, nil
	}
	jobs, err := readJobs(ctx, t, details.Pipeline.ProjectID, details.Pipeline.ID)
	if ReasonOf(err) == NoAnswer {
		return nil, err
	}
	if err == nil {
		request.Checks = gitlabChecks(jobs)
	}
	return request, nil
}

func readJobs(ctx context.Context, t tool, project, pipeline int) ([]gitlabJob, error) {
	const perPage, maxPages = 100, 10
	var jobs []gitlabJob
	for page := 1; page <= maxPages; page++ {
		var more []gitlabJob
		endpoint := fmt.Sprintf("projects/%d/pipelines/%d/jobs?per_page=%d&page=%d", project, pipeline, perPage, page)
		if err := t.read(ctx, &more, "api", "--hostname="+t.host, endpoint); err != nil {
			return nil, err
		}
		jobs = append(jobs, more...)
		if len(more) < perPage {
			break
		}
	}
	return jobs, nil
}

type gitlabJob struct {
	Name         string `json:"name"`
	Status       string `json:"status"`
	AllowFailure bool   `json:"allow_failure"`
}

func gitlabChecks(jobs []gitlabJob) Checks {
	var checks Checks
	for _, j := range jobs {
		switch j.Status {
		case "success", "skipped":
			checks.Passed++
		case "failed", "canceled":
			if j.AllowFailure {
				checks.Passed++
			} else {
				checks.fail(j.Name)
			}
		case "manual":
			if j.AllowFailure {
				checks.Passed++
			} else {
				checks.Pending++
			}
		default:
			checks.Pending++
		}
	}
	return checks
}
