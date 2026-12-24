package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func at(t *testing.T, hour int) {
	t.Helper()
	date := time.Date(2020, 1, 1, hour, 0, 0, 0, time.UTC).Format(time.RFC3339)
	t.Setenv("GIT_COMMITTER_DATE", date)
	t.Setenv("GIT_AUTHOR_DATE", date)
}

func names(t *testing.T, root string) []string {
	t.Helper()
	branches, err := Branches(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range branches {
		names = append(names, b.Name)
	}
	return names
}

func TestBranchesByWork(t *testing.T) {
	at(t, 1)
	root := newRepo(t, t.TempDir())
	write(t, root, "a.txt", "a\n")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-qm", "first")
	runGit(t, root, "branch", "-M", "main")
	for hour, name := range []string{"old", "middle", "recent"} {
		at(t, 2+hour)
		runGit(t, root, "switch", "-qc", name)
	}
	at(t, 8)
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "somebody else's")
	runGit(t, root, "update-ref", "refs/remotes/origin/theirs", "HEAD")
	at(t, 5)
	runGit(t, root, "switch", "-q", "middle")
	// Its last commit is the latest, but it is not where the work was since.
	at(t, 9)
	runGit(t, root, "switch", "-q", "old")
	at(t, 10)
	runGit(t, root, "switch", "-q", "main")

	if got, want := names(t, root), []string{"main", "old", "middle", "recent", "theirs"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	linked := filepath.Join(t.TempDir(), "copy")
	at(t, 3)
	runGit(t, root, "worktree", "add", "-q", linked, "recent")
	write(t, linked, "draft.txt", "x\n")
	if got := names(t, root); got[0] != "recent" {
		t.Errorf("got %v, want the branch with the draft first", got)
	}
}

func TestByWork(t *testing.T) {
	dir := realPath(t.TempDir())
	var repos []string
	for hour, name := range []string{"first", "second", "edited"} {
		at(t, 5-hour)
		root := newRepo(t, filepath.Join(dir, name))
		write(t, root, "a.txt", "a\n")
		runGit(t, root, "add", ".")
		runGit(t, root, "commit", "-qm", "one")
		repos = append(repos, root)
	}
	now := time.Now()
	if err := os.Chtimes(filepath.Join(repos[1], ".git", "index"), now, now); err != nil {
		t.Fatal(err)
	}
	write(t, repos[2], "a.txt", "changed\n")

	got := ByWork(context.Background(), repos)
	if want := []string{repos[2], repos[0], repos[1]}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
