package forge

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tchcd/rex-sidebars/internal/uitest"
)

// Leaves only these on PATH, so that no test can reach the real tools.
func isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"cat", "sleep"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func answers(t *testing.T, name string, byCommand map[string]string) (dir string) {
	t.Helper()
	script := `echo "$@" >> "$FAKE_DIR/calls"` + "\ncase \"$*\" in\n"
	for command, answer := range byCommand {
		script += "'" + command + "'*) cat <<'END'\n" + answer + "\nEND\n;;\n"
	}
	return uitest.FakeProgram(t, name, script+"*) echo 'unexpected' >&2; exit 1 ;;\nesac\n")
}

func calls(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const gitlabList = `[
{"iid":40,"title":"Old try","state":"closed","draft":false,"web_url":"https://gitlab.example.com/team/api/-/merge_requests/40",
 "user_notes_count":9,"target_branch":"main","source_project_id":7,"target_project_id":7,"updated_at":"2026-03-04T10:00:00.000Z"},
{"iid":42,"title":"Add refunds","state":"opened","draft":false,"web_url":"https://gitlab.example.com/team/api/-/merge_requests/42",
 "user_notes_count":3,"target_branch":"develop","source_project_id":7,"target_project_id":7,"updated_at":"2026-03-02T10:00:00.000Z"},
{"iid":43,"title":"Same name, other fork","state":"opened","draft":false,"web_url":"https://gitlab.example.com/team/api/-/merge_requests/43",
 "user_notes_count":0,"target_branch":"main","source_project_id":99,"target_project_id":7,"updated_at":"2026-03-05T10:00:00.000Z"}]`

func TestGitLab(t *testing.T) {
	isolate(t)
	fake := answers(t, "glab", map[string]string{
		"mr list": gitlabList,
		"mr view": `{"iid":42,"head_pipeline":{"id":500,"project_id":7,"status":"failed"}}`,
		"api": `[{"name":"build","status":"success","allow_failure":false},
			{"name":"docs","status":"skipped","allow_failure":false},
			{"name":"flaky","status":"failed","allow_failure":true},
			{"name":"deploy","status":"manual","allow_failure":true},
			{"name":"approve","status":"manual","allow_failure":false},
			{"name":"lint","status":"failed","allow_failure":false},
			{"name":"e2e","status":"canceled","allow_failure":false},
			{"name":"unit","status":"running","allow_failure":false}]`,
	})
	got, err := Read(context.Background(), t.TempDir(), "git@gitlab.example.com:team/api.git", "-odd")
	if err != nil {
		t.Fatal(err)
	}
	want := &ChangeRequest{
		Forge: GitLab, Number: 42, Title: "Add refunds", State: Open, Target: "develop", Comments: 3,
		URL:    "https://gitlab.example.com/team/api/-/merge_requests/42",
		Checks: Checks{Passed: 4, Failed: 2, Pending: 2, FailedNames: []string{"lint", "e2e"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if got.Label() != "MR !42" {
		t.Errorf("label %q", got.Label())
	}
	for _, want := range []string{"--source-branch=-odd ", "mr view 42 ", "api --hostname=gitlab.example.com projects/7/pipelines/500/jobs?per_page=100"} {
		if !strings.Contains(calls(t, fake), want) {
			t.Errorf("no %q in:\n%s", want, calls(t, fake))
		}
	}
}

func TestGitLabWithoutChecks(t *testing.T) {
	for name, view := range map[string]string{
		"no pipeline":     `{"head_pipeline":null}`,
		"jobs are hidden": `{"head_pipeline":{"id":500,"project_id":7}}`,
	} {
		isolate(t)
		answers(t, "glab", map[string]string{"mr list": gitlabList, "mr view": view})
		got, err := Read(context.Background(), t.TempDir(), "https://gitlab.com/team/api.git", "x")
		if err != nil || got.Number != 42 || !reflect.DeepEqual(got.Checks, Checks{}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestGitHub(t *testing.T) {
	isolate(t)
	fake := answers(t, "gh", map[string]string{
		"pr list": `[
			{"number":7,"title":"Merged one","state":"MERGED","isDraft":false,"url":"https://github.com/team/api/pull/7","baseRefName":"main",
			 "isCrossRepository":false,"headRepositoryOwner":{"login":"team"},"updatedAt":"2026-03-04T10:00:00Z"},
			{"number":8,"title":"In work","state":"OPEN","isDraft":true,"url":"https://github.com/team/api/pull/8","baseRefName":"main",
			 "isCrossRepository":false,"headRepositoryOwner":{"login":"team"},"updatedAt":"2026-03-01T10:00:00Z"}]`,
		"pr view": `{"comments":[{"body":"a"},{"body":"b"}],"statusCheckRollup":[
			{"__typename":"CheckRun","name":"test","workflowName":"CI","status":"COMPLETED","conclusion":"SUCCESS","startedAt":"2026-03-01T09:30:00Z"},
			{"__typename":"CheckRun","name":"test","workflowName":"CI","status":"COMPLETED","conclusion":"CANCELLED","startedAt":"2026-03-01T09:00:00Z"},
			{"__typename":"CheckRun","name":"docs","status":"COMPLETED","conclusion":"SKIPPED"},
			{"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"FAILURE"},
			{"__typename":"CheckRun","name":"e2e","status":"IN_PROGRESS","conclusion":""},
			{"__typename":"StatusContext","context":"ci/build","state":"ERROR"},
			{"__typename":"StatusContext","context":"ci/deploy","state":"PENDING"}]}`,
	})
	got, err := Read(context.Background(), t.TempDir(), "https://github.com/team/api.git", "-odd")
	if err != nil {
		t.Fatal(err)
	}
	want := &ChangeRequest{
		Forge: GitHub, Number: 8, Title: "In work", State: Draft, Target: "main", Comments: 2,
		URL:    "https://github.com/team/api/pull/8",
		Checks: Checks{Passed: 2, Failed: 2, Pending: 2, FailedNames: []string{"lint", "ci/build"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if got.Label() != "PR #8" {
		t.Errorf("label %q", got.Label())
	}
	if !strings.Contains(calls(t, fake), "--head=-odd ") {
		t.Errorf("the branch is not one argument:\n%s", calls(t, fake))
	}
}

func TestGitHubPrefersTheUsersFork(t *testing.T) {
	isolate(t)
	answers(t, "gh", map[string]string{
		"pr list": `[
			{"number":1,"state":"OPEN","isCrossRepository":true,"headRepositoryOwner":{"login":"stranger"},"updatedAt":"2026-03-04T10:00:00Z"},
			{"number":2,"state":"CLOSED","isCrossRepository":true,"headRepositoryOwner":{"login":"dev"},"updatedAt":"2026-03-01T10:00:00Z"}]`,
		"pr view": `{"comments":[],"statusCheckRollup":[]}`,
	})
	got, err := Read(context.Background(), t.TempDir(), "git@github.com:Dev/api.git", "patch-1")
	if err != nil || got.Number != 2 || got.State != Closed {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestErrors(t *testing.T) {
	const gitlab, github, other = "https://gitlab.example.com/a/b", "https://github.com/a/b", "https://git.example.com/a/b"
	tests := []struct {
		name, origin, gh, glab string
		want                   Error
	}{
		{name: "no request", origin: gitlab, glab: "echo '[]'",
			want: Error{Reason: NoRequest, Forge: GitLab, Tool: "glab"}},
		{name: "no glab", origin: gitlab, gh: "exit 0",
			want: Error{Reason: NotInstalled, Forge: GitLab, Tool: "glab"}},
		{name: "no gh", origin: github, glab: "exit 0",
			want: Error{Reason: NotInstalled, Forge: GitHub, Tool: "gh"}},
		{name: "neither", origin: other, want: Error{Reason: NotInstalled}},
		{name: "gh without a login", origin: github, gh: "echo 'To get started with GitHub CLI, please run:  gh auth login' >&2; exit 4",
			want: Error{Reason: NotLoggedIn, Forge: GitHub, Tool: "gh"}},
		{name: "glab without a login", origin: gitlab,
			glab: `printf '%s' '{"error":{"message":"none of the git remotes point to a known GitLab host. Please use glab auth login\n\nmore"}}'; echo ERROR >&2; exit 1`,
			want: Error{Reason: NotLoggedIn, Forge: GitLab, Tool: "glab"}},
		{name: "expired token", origin: gitlab, glab: "echo 'GET https://gitlab.example.com/api: 401 {message: 401 Unauthorized}' >&2; exit 1",
			want: Error{Reason: NotLoggedIn, Forge: GitLab, Tool: "glab"}},
		{name: "no network for glab", origin: gitlab,
			glab: `printf '%s' '{"error":{"message":"Get \"https://gitlab.example.com\": dial tcp: lookup gitlab.example.com: no such host"}}'; exit 1`,
			want: Error{Reason: NoAnswer, Forge: GitLab, Tool: "glab"}},
		{name: "no network for gh", origin: github, gh: "echo 'error connecting to api.github.com' >&2; exit 1",
			want: Error{Reason: NoAnswer, Forge: GitHub, Tool: "gh"}},
		{name: "something else", origin: gitlab, glab: "echo '404 Project Not Found' >&2; echo more >&2; exit 1",
			want: Error{Reason: Failed, Forge: GitLab, Tool: "glab", Detail: "404 Project Not Found"}},
		{name: "not JSON", origin: gitlab, glab: "echo hello",
			want: Error{Reason: Failed, Forge: GitLab, Tool: "glab"}},
		{name: "no login for an unknown host", origin: other, gh: "exit 1", glab: "exit 1", want: Error{Reason: Unsupported}},
		{name: "a folder on disk", origin: "/srv/git/api.git", gh: "exit 0", want: Error{Reason: Unsupported}},
		{name: "no origin", origin: "", gh: "exit 0", want: Error{Reason: Unsupported}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolate(t)
			if tt.gh != "" {
				uitest.FakeProgram(t, "gh", tt.gh)
			}
			if tt.glab != "" {
				uitest.FakeProgram(t, "glab", tt.glab)
			}
			_, err := Read(context.Background(), t.TempDir(), tt.origin, "x")
			got, ok := err.(*Error) //nolint:errorlint // Read promises exactly this type
			if !ok {
				t.Fatalf("got %v", err)
			}
			if got.Reason != tt.want.Reason || got.Forge != tt.want.Forge || got.Tool != tt.want.Tool {
				t.Errorf("got %+v, want %+v", *got, tt.want)
			}
			if tt.want.Detail != "" && got.Detail != tt.want.Detail {
				t.Errorf("detail %q, want %q", got.Detail, tt.want.Detail)
			}
			if got.Error() == "" || strings.Contains(got.Error(), "\n") {
				t.Errorf("text %q", got.Error())
			}
		})
	}
}

func TestSlowToolIsNoAnswer(t *testing.T) {
	isolate(t)
	uitest.FakeProgram(t, "gh", "sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := Read(ctx, t.TempDir(), "https://github.com/a/b", "x")
	if ReasonOf(err) != NoAnswer {
		t.Errorf("got %v", err)
	}
	if time.Since(started) > 10*time.Second {
		t.Error("waited for the tool to end")
	}
}

func TestUnknownHostUsesTheToolLoggedInThere(t *testing.T) {
	const origin = "ssh://git@git.example.com:2222/team/api.git"
	isolate(t)
	uitest.FakeProgram(t, "gh", "echo 'You are not logged into any accounts on git.example.com' >&2; exit 1")
	fake := answers(t, "glab", map[string]string{
		"auth status --hostname=git.example.com": "ok", "mr list": gitlabList, "mr view": `{}`,
	})
	if got, err := Read(context.Background(), t.TempDir(), origin, "x"); err != nil || got.Forge != GitLab {
		t.Errorf("got %+v, %v; calls:\n%s", got, err, calls(t, fake))
	}

	// With the network down, the tool that has a login still tells whose it is.
	uitest.FakeProgram(t, "glab", "echo 'API call failed: dial tcp: no route to host' >&2; exit 1")
	_, err := Read(context.Background(), t.TempDir(), origin, "x")
	if e, ok := err.(*Error); !ok || e.Reason != NoAnswer || e.Forge != GitLab { //nolint:errorlint // as above
		t.Errorf("got %v", err)
	}
}

func TestAddresses(t *testing.T) {
	for address, want := range map[string][2]string{
		"https://github.com/team/api.git":             {"github.com", "team"},
		"https://dev@GitHub.com/team/api":             {"github.com", "team"},
		"https://git.example.com:8443/team/api":       {"git.example.com:8443", "team"},
		"ssh://git@git.example.com:2222/team/api.git": {"git.example.com", "team"},
		"ssh://git@ssh.github.com:443/team/api.git":   {"github.com", "team"},
		"git@gitlab.example.com:group/sub/api.git":    {"gitlab.example.com", "group"},
		"git@altssh.gitlab.com:team/api":              {"gitlab.com", "team"},
		"git.example.com:team/api":                    {"git.example.com", "team"},
		"/srv/git/api.git":                            {"", ""},
		"../api":                                      {"", ""},
		"./odd:name":                                  {"", ""},
		"file:///srv/git/api.git":                     {"", ""},
		"":                                            {"", ""},
	} {
		if got := [2]string{hostOf(address), ownerOf(address)}; got != want {
			t.Errorf("%s: got %v, want %v", address, got, want)
		}
	}
}
