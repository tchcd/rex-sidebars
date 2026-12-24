package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Commit struct {
	Hash     string
	Short    string
	Author   string
	Subject  string
	Time     time.Time
	Unpushed bool
}

// Refs are given in full, as a tag may have the same short name as a branch.
const (
	localRefs  = "refs/heads/"
	originRefs = "refs/remotes/origin/"
)

func OriginRef(branch string) string { return originRefs + branch }

func ShortRef(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, localRefs), "refs/remotes/")
}

func Base(ctx context.Context, root, branch string) string {
	candidates := []string{originRefs + "main", originRefs + "master", localRefs + "main", localRefs + "master"}
	if ref, err := git(ctx, root, "symbolic-ref", originRefs+"HEAD"); err == nil {
		candidates = append([]string{strings.TrimSpace(ref)}, candidates...)
	}
	for _, ref := range candidates {
		if !RefExists(ctx, root, ref) {
			continue
		}
		if strings.TrimPrefix(strings.TrimPrefix(ref, originRefs), localRefs) == branch {
			return ""
		}
		return ref
	}
	return ""
}

func RefExists(ctx context.Context, root, ref string) bool {
	_, err := git(ctx, root, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	return err == nil
}

func head(ctx context.Context, root string) (string, error) {
	if RefExists(ctx, root, "HEAD") {
		return "HEAD", nil
	}
	tree, err := git(ctx, root, "hash-object", "-t", "tree", os.DevNull)
	return strings.TrimSpace(tree), err
}

func ReadCommits(ctx context.Context, root, base, tip, upstream string, limit int) ([]Commit, error) {
	revisions := tip
	if base != "" {
		revisions = base + ".." + tip
	}
	out, err := git(ctx, root, "log", "-z", "--format=%H%x1f%h%x1f%an%x1f%ct%x1f%s",
		"--max-count="+strconv.Itoa(limit), "--end-of-options", revisions, "--")
	if err != nil {
		return nil, err
	}
	commits := parseCommits(out)

	if upstream == "" {
		return commits, nil
	}
	list, err := git(ctx, root, "rev-list", "--max-count="+strconv.Itoa(limit), "--end-of-options", upstream+".."+tip, "--")
	if err != nil {
		return commits, nil //nolint:nilerr // the upstream may be gone; the commits still stand
	}
	unpushed := map[string]bool{}
	for _, hash := range strings.Fields(list) {
		unpushed[hash] = true
	}
	for i := range commits {
		commits[i].Unpushed = unpushed[commits[i].Hash]
	}
	return commits, nil
}

func parseCommits(out string) []Commit {
	var commits []Commit
	for _, record := range strings.Split(out, "\x00") {
		f := strings.SplitN(record, "\x1f", 5)
		if len(f) != 5 {
			continue
		}
		seconds, _ := strconv.ParseInt(f[3], 10, 64)
		commits = append(commits, Commit{Hash: f[0], Short: f[1], Author: f[2], Time: time.Unix(seconds, 0), Subject: f[4]})
	}
	return commits
}

func ReadBranchChanges(ctx context.Context, root, base, tip string) ([]Change, error) {
	span := base + "..." + tip
	names, err := git(ctx, root, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "--end-of-options", span, "--")
	if err != nil {
		return nil, err
	}
	counts, err := git(ctx, root, "diff", "--no-ext-diff", "--no-textconv", "--numstat", "-z", "--end-of-options", span, "--")
	if err != nil {
		return nil, err
	}
	changes := parseNameStatus(names)
	applyCounts(changes, parseNumstat(counts))
	return changes, nil
}

func parseNameStatus(out string) []Change {
	var changes []Change
	records := strings.Split(out, "\x00")
	for i := 0; i+1 < len(records); i += 2 {
		letter, path := records[i], records[i+1]
		if letter == "" {
			break
		}
		change := Change{Path: path, Kind: kindOf(letter[:1])}
		if (letter[0] == 'R' || letter[0] == 'C') && i+2 < len(records) {
			change.OldPath, change.Path = path, records[i+2]
			i++
		}
		changes = append(changes, change)
	}
	return changes
}

func LastFetch(ctx context.Context, root string) time.Time {
	out, err := git(ctx, root, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return time.Time{}
	}
	var last time.Time
	// A linked worktree keeps its own FETCH_HEAD beside the shared one.
	for _, dir := range strings.Split(strings.TrimSpace(out), "\n") {
		if info, err := os.Stat(filepath.Join(dir, "FETCH_HEAD")); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

func OriginURL(ctx context.Context, root string) string {
	out, err := git(ctx, root, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func WorktreeDiff(ctx context.Context, root string, c Change) (string, error) {
	w, err := openWorktree(ctx, root)
	if err != nil {
		return "", err
	}
	if c.Kind == Untracked {
		// It may have been added since.
		if out, err := git(ctx, root, "ls-files", "-z", "--", c.Path); err != nil {
			return "", err
		} else if out != "" {
			c.Kind = Modified
		}
	}
	if c.Kind == Untracked {
		// --no-index exits with 1 when the files differ, which is the point,
		// but also when it cannot read one; then it prints no diff.
		out, code, err := gitCode(ctx, root, w.env, "diff", "--no-ext-diff", "--no-textconv", "--no-index", "--", os.DevNull, filepath.FromSlash(c.Path))
		if code == 1 && out != "" {
			return out, nil
		}
		return out, err
	}
	against, err := head(ctx, root)
	if err != nil {
		return "", err
	}
	args := append([]string{"diff", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", against, "--"}, c.paths()...)
	if diff, err := w.git(ctx, args...); err != nil || diff != "" {
		return diff, err
	}
	// A change can be staged and then undone on disk.
	return w.git(ctx, slices.Insert(args, 1, "--cached")...)
}

func BranchDiff(ctx context.Context, root, base, tip string, c Change) (string, error) {
	return git(ctx, root, append([]string{"diff", "--no-ext-diff", "--no-textconv", "--end-of-options", base + "..." + tip, "--"}, c.paths()...)...)
}

func CommitDiff(ctx context.Context, root, hash string) (string, error) {
	if hash == "" {
		return "", fmt.Errorf("no commit given")
	}
	return git(ctx, root, "show", "--no-ext-diff", "--no-textconv", "--stat", "--patch", "--format=fuller", "--end-of-options", hash, "--")
}

func (c Change) paths() []string {
	if c.OldPath != "" {
		return []string{c.OldPath, c.Path}
	}
	return []string{c.Path}
}

func ListFiles(ctx context.Context, root string) ([]string, error) {
	out, err := git(ctx, root, "ls-files", "--cached", "--others", "--exclude-standard", "--deduplicate", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}
