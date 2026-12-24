package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func newRepo(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dir = realPath(dir)
	runGit(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "kept.txt", "one\ntwo\n")
	write(t, dir, ".gitignore", "build/\n")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "first")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadStatus(t *testing.T) {
	repo := newRepo(t, t.TempDir())
	write(t, repo, "old name.txt", "a\nb\nc\nd\n")
	write(t, repo, "gone.txt", "x\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-q", "-m", "second")

	write(t, repo, "kept.txt", "one\nTWO\nthree\n")
	runGit(t, repo, "mv", "old name.txt", "новое имя.txt")
	if err := os.Remove(filepath.Join(repo, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "staged.txt", "s\n")
	runGit(t, repo, "add", "staged.txt")
	write(t, repo, "fresh/a.txt", "f\n")

	status, err := ReadStatus(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if status.Branch != "main" || status.Head == "" || status.Tracked {
		t.Errorf("branch %q, head %q, tracked %v", status.Branch, status.Head, status.Tracked)
	}
	got := map[string]Change{}
	for _, c := range status.Changes {
		got[c.Path] = c
	}
	for path, kind := range map[string]Kind{
		"kept.txt": Modified, "новое имя.txt": Renamed, "gone.txt": Deleted, "staged.txt": Added, "fresh/a.txt": Untracked,
	} {
		if got[path].Kind != kind {
			t.Errorf("%s: kind %q, want %q", path, got[path].Kind.Letter(), kind.Letter())
		}
	}
	if len(got) != 5 {
		t.Errorf("got %d changes, want 5: %v", len(got), got)
	}
	if old := got["новое имя.txt"].OldPath; old != "old name.txt" {
		t.Errorf("old path %q", old)
	}
	if lines := got["kept.txt"].Lines; lines == nil || *lines != (LineCount{2, 1}) {
		t.Errorf("kept.txt lines %v, want +2 -1", lines)
	}
	if lines := got["fresh/a.txt"].Lines; lines == nil || *lines != (LineCount{1, 0}) {
		t.Errorf("new file lines %v, want +1", lines)
	}
}

func TestReadStatusBeforeFirstCommit(t *testing.T) {
	dir := realPath(t.TempDir())
	runGit(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.txt", "a\n")
	runGit(t, dir, "add", "a.txt")
	status, err := ReadStatus(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if status.Head != "" || len(status.Changes) != 1 || status.Changes[0].Lines == nil {
		t.Errorf("status %+v", status)
	}
	if diff, err := WorktreeDiff(context.Background(), dir, status.Changes[0]); err != nil || !strings.Contains(diff, "+a") {
		t.Errorf("diff %q, err %v", diff, err)
	}
}

func TestParseStatusConflict(t *testing.T) {
	s := parseStatus("# branch.ab +2 -3\x00u UU N... 100644 100644 100644 100644 a b c my file.go\x00")
	if !s.Tracked || s.Ahead != 2 || s.Behind != 3 {
		t.Errorf("ahead %d behind %d", s.Ahead, s.Behind)
	}
	if len(s.Changes) != 1 || s.Changes[0].Kind != Conflicted || s.Changes[0].Path != "my file.go" {
		t.Errorf("changes %+v", s.Changes)
	}
}

func TestMarks(t *testing.T) {
	root := filepath.FromSlash("/w/repo")
	marks := Status{
		Changes: []Change{{Path: "a/b/gone.go", Kind: Deleted}, {Path: "a/new.go", Kind: Untracked}},
		Ignored: []string{"build/"},
	}.Marks(root)
	want := map[string]Kind{
		"/w/repo": Modified, "/w/repo/a": Modified, "/w/repo/a/b": Modified,
		"/w/repo/a/b/gone.go": Deleted, "/w/repo/a/new.go": Untracked, "/w/repo/build": Ignored,
	}
	for path, kind := range want {
		if got := marks[filepath.FromSlash(path)]; got != kind {
			t.Errorf("%s: %q, want %q", path, got.Letter(), kind.Letter())
		}
	}
	if len(marks) != len(want) {
		t.Errorf("marks reach outside the repository: %v", marks)
	}
}

func TestBranch(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t, t.TempDir())
	if base := Base(ctx, repo, "main"); base != "" {
		t.Errorf("main has base %q", base)
	}
	runGit(t, repo, "switch", "-q", "-c", "feature")
	write(t, repo, "kept.txt", "one\n")
	runGit(t, repo, "commit", "-q", "-am", "shorten")
	runGit(t, repo, "mv", "kept.txt", "moved.txt")
	runGit(t, repo, "commit", "-q", "-m", "move")

	base := Base(ctx, repo, "feature")
	if ShortRef(base) != "main" {
		t.Fatalf("base %q, want main", base)
	}
	commits, err := ReadCommits(ctx, repo, base, "HEAD", "main", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Subject != "move" || !commits[1].Unpushed {
		t.Errorf("commits %+v", commits)
	}
	if time.Since(commits[0].Time) > time.Hour {
		t.Errorf("commit time %v", commits[0].Time)
	}
	changes, err := ReadBranchChanges(ctx, repo, base, "HEAD")
	if err != nil || len(changes) == 0 {
		t.Fatalf("changes %v, err %v", changes, err)
	}
	diff, err := BranchDiff(ctx, repo, base, "HEAD", changes[0])
	if err != nil || diff == "" {
		t.Errorf("diff %q, err %v", diff, err)
	}
	show, err := CommitDiff(ctx, repo, commits[1].Hash)
	if err != nil || !strings.Contains(show, "-two") {
		t.Errorf("show %q, err %v", show, err)
	}
}

func TestUntrackedDiff(t *testing.T) {
	repo := newRepo(t, t.TempDir())
	write(t, repo, "-odd name.txt", "hello\n")
	diff, err := WorktreeDiff(context.Background(), repo, Change{Path: "-odd name.txt", Kind: Untracked})
	if err != nil || !strings.Contains(diff, "+hello") {
		t.Errorf("diff %q, err %v", diff, err)
	}
}

func TestChoicesOfARepositoryThatHoldsAnother(t *testing.T) {
	dir := realPath(t.TempDir())
	newRepo(t, filepath.Join(dir, "beside"))
	outer := newRepo(t, filepath.Join(dir, "outer"))
	newRepo(t, filepath.Join(outer, "inner"))

	got := OpenWorkspace(context.Background(), outer).Choices()
	sort.Strings(got)
	want := []string{filepath.Join(dir, "beside"), outer, filepath.Join(outer, "inner")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Choices = %v, want %v", got, want)
	}
}

func TestUntrackedDiffReportsErrors(t *testing.T) {
	repo := newRepo(t, t.TempDir())
	if _, err := WorktreeDiff(context.Background(), repo, Change{Path: "missing.txt", Kind: Untracked}); err == nil {
		t.Error("no error for a file that is not there")
	}
}

func TestOpenWorkspace(t *testing.T) {
	ctx := context.Background()
	parent := realPath(t.TempDir())
	a := newRepo(t, filepath.Join(parent, "a"))
	b := newRepo(t, filepath.Join(parent, "b"))
	old := time.Now().Add(-time.Hour)
	for _, name := range []string{"index", "HEAD", "logs/HEAD"} {
		if err := os.Chtimes(filepath.Join(a, ".git", name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	write(t, a, "sub/x.txt", "x\n")

	folder := OpenWorkspace(ctx, parent)
	if folder.Root != parent || !reflect.DeepEqual(folder.Repos, []string{a, b}) {
		t.Errorf("folder %+v", folder)
	}
	if folder.Current() != b {
		t.Errorf("current %q, want the latest used, %q", folder.Current(), b)
	}

	inside := OpenWorkspace(ctx, filepath.Join(a, "sub"))
	if inside.Root != a || inside.Current() != a {
		t.Errorf("inside %+v", inside)
	}
	if got := inside.Choices(); !reflect.DeepEqual(got, []string{b, a}) {
		t.Errorf("choices %v, want the neighbors too", got)
	}

	runGit(t, parent, "init", "-q", "-b", "main")
	if w := OpenWorkspace(ctx, parent); w.Root != parent || len(w.Repos) != 2 {
		t.Errorf("empty outer repository: %+v", w)
	}
}

func TestBranchNameInWorktree(t *testing.T) {
	repo := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	linked := filepath.Join(filepath.Dir(repo), "linked")
	runGit(t, repo, "worktree", "add", "-q", "-b", "topic/x", linked)
	if got := BranchName(linked); got != "topic/x" {
		t.Errorf("branch %q", got)
	}
	if !IsRepo(linked) {
		t.Error("a worktree is not seen as a repository")
	}
}

func TestReadsDoNotWrite(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t, t.TempDir())
	now := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(repo, "kept.txt"), now, now); err != nil { // makes git want to refresh the index
		t.Fatal(err)
	}
	index := filepath.Join(repo, ".git", "index")
	before, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStatus(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStatusWithIgnored(ctx, repo); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if !before.ModTime().Equal(after.ModTime()) || !os.SameFile(before, after) {
		t.Error("reading the status rewrote the index")
	}
}
