package overview

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/tchcd/rex-sidebars/internal/forge"
	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/uitest"
)

const origin = "https://gitlab.example.com/team/api.git"

// A repository on the branch "work", which has two commits that main lacks.
// Origin has the first of them.
func workRepo(t *testing.T, dir string) string {
	t.Helper()
	root := uitest.Repo(t, dir, "a.txt", "a\n")
	uitest.Git(t, root, "remote", "add", "origin", origin)
	uitest.Git(t, root, "update-ref", "refs/remotes/origin/main", "main")
	uitest.Git(t, root, "switch", "-qc", "work")
	commit(t, root, "one.txt")
	uitest.Git(t, root, "update-ref", "refs/remotes/origin/work", "work")
	commit(t, root, "two.txt")
	return root
}

func commit(t *testing.T, root, name string) {
	t.Helper()
	uitest.Write(t, root, name, "x\n")
	uitest.Git(t, root, "add", ".")
	uitest.Git(t, root, "commit", "-qm", "Add "+name)
}

func read(t *testing.T, q Query) Overview {
	t.Helper()
	o, err := Read(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestReadComparesWithTheBase(t *testing.T) {
	root := workRepo(t, t.TempDir())
	o := read(t, Query{Root: root})
	if o.Base != git.OriginRef("main") || o.OnBase || len(o.Changes) != 2 || len(o.Commits) != 2 {
		t.Fatalf("got %+v", o)
	}
	if !o.Commits[0].Unpushed || o.Commits[1].Unpushed {
		t.Errorf("want only the first commit pushed: %+v", o.Commits)
	}

	uitest.Git(t, root, "switch", "-q", "main")
	if o := read(t, Query{Root: root}); !o.OnBase || o.Base != "" || len(o.Commits) != 1 {
		t.Errorf("on the base branch: %+v", o)
	}
}

func TestReadUsesTheTargetOfItsOwnRequestOnly(t *testing.T) {
	root := workRepo(t, t.TempDir())
	uitest.Git(t, root, "update-ref", "refs/remotes/origin/release", "work~1")

	o := read(t, Query{Root: root, Target: "release", RequestOf: "work"})
	if o.Base != git.OriginRef("release") || len(o.Changes) != 1 {
		t.Errorf("with a request: %+v", o)
	}
	o = read(t, Query{Root: root, Target: "release", RequestOf: "other"})
	if o.Base != git.OriginRef("main") || o.Target != "" {
		t.Errorf("with the request of another branch: %+v", o)
	}
}

func TestReadABranchThatIsNotCheckedOut(t *testing.T) {
	root := workRepo(t, t.TempDir())
	uitest.Git(t, root, "switch", "-q", "main")
	uitest.Write(t, root, "a.txt", "changed\n")

	o := read(t, Query{Root: root, Branch: "work"})
	if o.Ref != "refs/heads/work" || len(o.Status.Changes) != 0 || len(o.Changes) != 2 {
		t.Errorf("got %+v", o)
	}
	if o := read(t, Query{Root: root, Branch: "unknown"}); !o.Missing {
		t.Errorf("an unknown branch: %+v", o)
	}
	if _, err := Read(context.Background(), Query{Root: t.TempDir(), Branch: "work"}); err == nil {
		t.Error("no error without a repository")
	}
}

func TestFindRequest(t *testing.T) {
	dir := t.TempDir()
	root := workRepo(t, filepath.Join(dir, "api"))
	copied := filepath.Join(t.TempDir(), "copy")
	uitest.Git(t, root, "branch", "idle", "main")
	uitest.Git(t, root, "worktree", "add", "-q", copied, "-b", "elsewhere", "main")
	fake := uitest.FakeProgram(t, "glab", `
[ "$1 $2" = "mr view" ] || exit 0
[ -f "$FAKE_DIR/$3" ] || { echo "dial tcp: no such host" >&2; exit 1; }
cat "$FAKE_DIR/$3"
`)
	request := func(number, state, source string) {
		uitest.Write(t, fake, number, `{"iid":`+number+`,"state":"`+state+`","source_branch":"`+source+`","target_branch":"main","source_project_id":7,"target_project_id":7}`)
	}
	find := func(number int, project string) (*LinkedRequest, error) {
		return FindRequest(context.Background(), dir, forge.Link{Host: "gitlab.example.com", Project: project, Number: number})
	}

	for i, tt := range []struct{ source, root, branch string }{
		{"work", root, ""},
		{"elsewhere", copied, ""},
		{"idle", root, "idle"},
		{"never-fetched", root, "never-fetched"},
	} {
		request(string(rune('1'+i)), "opened", tt.source)
		got, err := find(1+i, "team/api")
		if err != nil || got == nil {
			t.Fatalf("%s: %+v, %v", tt.source, got, err)
		}
		if filepath.Base(got.Root) != filepath.Base(tt.root) || got.Branch != tt.branch {
			t.Errorf("%s: found in %s, branch %q", tt.source, got.Root, got.Branch)
		}
	}

	request("8", "merged", "work")
	if got, err := find(8, "team/api"); got != nil || err != nil {
		t.Errorf("merged: %+v, %v", got, err)
	}
	if got, err := find(1, "team/other"); got != nil || err != nil {
		t.Errorf("another project: %+v, %v", got, err)
	}
	var e *forge.Error
	if _, err := find(9, "team/api"); !errors.As(err, &e) || e.Reason != forge.NoAnswer {
		t.Errorf("without a network: %v", err)
	}
}
