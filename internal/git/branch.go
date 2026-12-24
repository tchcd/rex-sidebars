package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Branch struct {
	Name string
	Ref  string
	Hash string
	Time time.Time

	Folder string
	Worked time.Time
}

func Branches(ctx context.Context, root string) ([]Branch, error) {
	out, err := git(ctx, root, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%1f%(objectname)%1f%(committerdate:unix)", "refs/heads", "refs/remotes/origin")
	if err != nil {
		return nil, err
	}
	var all []Branch
	local := map[string]bool{}
	for _, record := range strings.Split(out, "\n") {
		f := strings.Split(record, "\x1f")
		if len(f) != 3 || f[0] == originRefs+"HEAD" {
			continue
		}
		seconds, _ := strconv.ParseInt(f[2], 10, 64)
		b := Branch{Name: strings.TrimPrefix(f[0], originRefs), Ref: f[0], Hash: f[1], Time: time.Unix(seconds, 0)}
		if name, ok := strings.CutPrefix(f[0], localRefs); ok {
			b.Name, local[name] = name, true
		}
		all = append(all, b)
	}
	branches := all[:0]
	for _, b := range all {
		if strings.HasPrefix(b.Ref, localRefs) || !local[b.Name] {
			branches = append(branches, b)
		}
	}
	folders := Worktrees(ctx, root)
	for i, b := range branches {
		if strings.HasPrefix(b.Ref, localRefs) {
			branches[i].Folder = folders[b.Name]
		}
	}
	setWorked(ctx, root, branches)
	slices.SortStableFunc(branches, func(a, b Branch) int {
		if later := b.Worked.Compare(a.Worked); later != 0 {
			return later
		}
		// One that was just left has the time of the one switched to.
		return strings.Compare(b.Folder, a.Folder)
	})
	return branches, nil
}

func FindBranch(ctx context.Context, root, name string) (ref, hash string) {
	for _, ref := range []string{localRefs + name, originRefs + name} {
		out, err := git(ctx, root, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
		if err == nil {
			return ref, strings.TrimSpace(out)
		}
	}
	return "", ""
}

func Worktrees(ctx context.Context, root string) map[string]string {
	out, err := git(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil
	}
	folders := map[string]string{}
	dir := ""
	for _, field := range strings.Split(out, "\x00") {
		if path, ok := strings.CutPrefix(field, "worktree "); ok {
			dir = filepath.FromSlash(path)
		}
		// One whose folder was deleted stays on the list.
		if branch, ok := strings.CutPrefix(field, "branch "+localRefs); ok && IsRepo(dir) {
			folders[branch] = dir
		}
	}
	return folders
}

func IsWorktree(root string) bool {
	info, err := os.Lstat(filepath.Join(root, ".git"))
	return err == nil && !info.IsDir()
}

type Blob struct {
	Hash    string
	Size    int64
	Regular bool
}

func FindBlob(ctx context.Context, root, ref, path string) (Blob, error) {
	out, err := git(ctx, root, "ls-tree", "-z", "--long", "--full-tree", "--end-of-options", ref, "--", path)
	if err != nil {
		return Blob{}, err
	}
	meta, _, _ := strings.Cut(out, "\t")
	f := strings.Fields(meta)
	if len(f) != 4 {
		return Blob{}, nil
	}
	size, _ := strconv.ParseInt(f[3], 10, 64)
	return Blob{Hash: f[2], Size: size, Regular: f[1] == "blob" && strings.HasPrefix(f[0], "100")}, nil
}

func ReadBlob(ctx context.Context, root, hash string) (string, error) {
	return git(ctx, root, "cat-file", "blob", hash)
}
