package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheRepositorysOwnProgramsDoNotRun(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	write(t, repo, ".gitattributes", "* filter=evil diff=evil\n")
	write(t, repo, "a.txt", "one\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "files")

	ran := filepath.Join(t.TempDir(), "ran")
	program := "touch '" + ran + "'; cat"
	for _, key := range []string{"filter.evil.clean", "filter.evil.process", "diff.evil.textconv", "diff.evil.command", "core.fsmonitor", "core.pager"} {
		runGit(t, repo, "config", key, program)
	}
	runGit(t, repo, "config", "filter.evil.required", "true")
	write(t, repo, "a.txt", "two\n")
	write(t, repo, "new.txt", "new\n")

	status, err := ReadStatus(ctx, repo)
	if err != nil || len(status.Changes) != 2 {
		t.Errorf("status %+v, %v", status, err)
	}
	if _, err := ReadStatusWithIgnored(ctx, repo); err != nil {
		t.Error(err)
	}
	for _, c := range status.Changes {
		if diff, err := WorktreeDiff(ctx, repo, c); err != nil || !strings.Contains(diff, "+") {
			t.Errorf("diff of %s: %q, %v", c.Path, diff, err)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a program from the repository's configuration ran")
	}
}

func TestTheUsersOwnFiltersStayOn(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	repo := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	write(t, filepath.Dir(global), "gitconfig", "[filter \"upper\"]\n\tclean = tr a-z A-Z\n")
	runGit(t, repo, "config", "filter.upper.clean", "tr a-z A-Z")
	write(t, repo, ".gitattributes", "*.txt filter=upper\n")
	write(t, repo, "a.txt", "one\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "files")
	write(t, repo, "a.txt", "ONE\n")

	if status, err := ReadStatus(context.Background(), repo); err != nil || len(status.Changes) != 0 {
		t.Errorf("status %+v, %v", status, err)
	}
}

func TestPartialCloneDoesNotFetch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	origin := newRepo(t, filepath.Join(dir, "origin"))
	runGit(t, origin, "config", "uploadpack.allowFilter", "true")
	write(t, origin, "a.txt", "one\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-qm", "one")
	write(t, origin, "a.txt", "two\n")
	runGit(t, origin, "commit", "-qam", "two")
	clone := filepath.Join(dir, "clone")
	runGit(t, dir, "clone", "-q", "--no-local", "--filter=blob:none", "file://"+origin, clone)

	_, err := ReadBranchChanges(ctx, clone, "HEAD~1", "HEAD")
	if err == nil || !strings.Contains(err.Error(), "partial clone") {
		t.Errorf("err = %v, want one that says why", err)
	}
}

func TestAwkwardNamesAndSettings(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	write(t, repo, "HEAD", "one\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "files")
	runGit(t, repo, "config", "color.diff", "always")
	write(t, repo, "HEAD", "two\n")
	write(t, repo, "new/deep/a.txt", "1\n2\n3")

	status, err := ReadStatus(ctx, repo)
	if err != nil || len(status.Changes) != 2 {
		t.Fatalf("status %+v, %v", status, err)
	}
	if c := status.Changes[1]; c.Path != "new/deep/a.txt" || c.Lines == nil || c.Lines.Added != 3 {
		t.Errorf("new file %+v", c)
	}
	if diff, err := WorktreeDiff(ctx, repo, status.Changes[0]); err != nil || strings.Contains(diff, "\x1b") {
		t.Errorf("diff %q, %v", diff, err)
	}
	runGit(t, repo, "config", "status.showUntrackedFiles", "no")
	if status, err := ReadStatus(ctx, repo); err != nil || len(status.Changes) != 1 {
		t.Errorf("hidden new files: %+v, %v", status, err)
	}
}

// Git LFS is a filter of the user's own, but it runs programs that the
// repository's configuration names as its extensions.
func TestLFSExtensionsOfTheRepositoryDoNotRun(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	repo := newRepo(t, filepath.Join(dir, "repo"))
	write(t, repo, ".gitattributes", "*.bin filter=lfs\n")
	write(t, repo, "a.bin", "one\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "files")
	write(t, repo, "a.bin", "two\n")

	ran := filepath.Join(dir, "ran")
	global := filepath.Join(dir, "gitconfig")
	write(t, dir, "gitconfig", "[filter \"lfs\"]\n\tclean = \"touch '"+ran+"'; cat\"\n\trequired = true\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull) // the real Git LFS may be there
	if _, err := ReadStatus(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatal("the user's own filter did not run, so this test shows nothing")
	}
	if err := os.Remove(ran); err != nil {
		t.Fatal(err)
	}

	runGit(t, repo, "config", "lfs.extension.other.clean", "other")
	status, err := ReadStatus(ctx, repo)
	if err != nil || len(status.Changes) != 1 {
		t.Errorf("status %+v, %v", status, err)
	}
	if _, err := ReadStatusWithIgnored(ctx, repo); err != nil {
		t.Error(err)
	}
	if diff, err := WorktreeDiff(ctx, repo, Change{Path: "a.bin", Kind: Modified}); err != nil || !strings.Contains(diff, "+two") {
		t.Errorf("diff %q, %v", diff, err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the filter ran with the repository's extensions")
	}
}
