package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSubmodulesProgramsDoNotRun(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t, filepath.Join(t.TempDir(), "outer"))
	inner := newRepo(t, filepath.Join(repo, "inner"))
	runGit(t, repo, "add", "inner")
	runGit(t, repo, "commit", "-qm", "add inner")
	runGit(t, repo, "switch", "-qc", "work")
	write(t, inner, "kept.txt", "changed\n")
	runGit(t, inner, "commit", "-qam", "change")
	runGit(t, repo, "commit", "-qam", "move inner")

	ran := filepath.Join(t.TempDir(), "ran")
	runGit(t, inner, "config", "diff.external", "touch '"+ran+"'; echo")
	runGit(t, repo, "config", "diff.submodule", "diff")
	if _, err := BranchDiff(ctx, repo, localRefs+"main", "HEAD", Change{Path: "inner"}); err != nil {
		t.Error(err)
	}
	if diff, err := CommitDiff(ctx, repo, "HEAD"); err != nil || !strings.Contains(diff, "Subproject commit") {
		t.Errorf("commit %q, %v", diff, err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a program from the submodule's configuration ran")
	}
}

func TestOutputIsBounded(t *testing.T) {
	var out output
	out.buffer.Write(make([]byte, maxOutput))
	cmd := exec.Command("printf", "X")
	cmd.Stdout = &out
	if err := cmd.Run(); err == nil || !out.full || out.buffer.Len() > maxOutput {
		t.Errorf("err %v, full %v, %d bytes", err, out.full, out.buffer.Len())
	}
}

func TestPipesDoNotBlock(t *testing.T) {
	dir := realPath(t.TempDir())
	odd := filepath.Join(dir, "odd")
	if err := os.MkdirAll(filepath.Join(dir, "head", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(odd, ".git"), filepath.Join(dir, "head", ".git", "HEAD")} {
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Skip("no pipes here:", err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, root := range ByActivity(ReposIn(dir)) {
			_ = BranchName(root)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for a pipe")
	}
}

func TestATagDoesNotHideTheBase(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	runGit(t, repo, "update-ref", originRefs+"main", "HEAD")
	runGit(t, repo, "switch", "-qc", "work")
	write(t, repo, "a.txt", "a\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "work")
	runGit(t, repo, "tag", "origin/main")

	base := Base(ctx, repo, "work")
	if ShortRef(base) != "origin/main" {
		t.Errorf("base %q", base)
	}
	if changes, err := ReadBranchChanges(ctx, repo, base, "HEAD"); err != nil || len(changes) != 1 {
		t.Errorf("changes %v, %v", changes, err)
	}
}

func TestDiffFollowsTheFile(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	write(t, repo, "a.txt", "a\n")
	c := Change{Path: "a.txt", Kind: Untracked}
	if diff, err := WorktreeDiff(ctx, repo, c); err != nil || !strings.Contains(diff, "+a") {
		t.Errorf("new: %q, %v", diff, err)
	}
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "a")
	if diff, err := WorktreeDiff(ctx, repo, c); err != nil || diff != "" {
		t.Errorf("committed: %q, %v", diff, err)
	}
	write(t, repo, "a.txt", "b\n")
	runGit(t, repo, "add", ".")
	write(t, repo, "a.txt", "a\n")
	if diff, err := WorktreeDiff(ctx, repo, Change{Path: "a.txt", Kind: Modified}); err != nil || !strings.Contains(diff, "+b") {
		t.Errorf("staged: %q, %v", diff, err)
	}
}
