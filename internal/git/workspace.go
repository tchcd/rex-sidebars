package git

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

type Workspace struct {
	Root  string
	Repos []string
}

func OpenWorkspace(ctx context.Context, dir string) Workspace {
	dir = realPath(dir)
	nested := ReposIn(dir)
	top := Top(ctx, dir)
	switch {
	case top == "":
		return Workspace{Root: dir, Repos: nested}
	case len(nested) > 0 && !RefExists(ctx, top, "HEAD"):
		// A repository with no commits that holds others is only a folder for
		// them: everything in it is untracked, which says nothing.
		return Workspace{Root: dir, Repos: nested}
	default:
		return Workspace{Root: top, Repos: append([]string{top}, ReposIn(top)...)}
	}
}

func Top(ctx context.Context, dir string) string {
	out, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return filepath.FromSlash(strings.TrimSuffix(out, "\n"))
}

func ReposIn(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var repos []string
	for _, e := range entries {
		if path := filepath.Join(dir, e.Name()); e.IsDir() && e.Name() != ".git" && IsRepo(path) {
			repos = append(repos, path)
		}
	}
	return repos
}

func IsRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

func (w Workspace) Current() string {
	if len(w.Repos) == 0 {
		return ""
	}
	if w.Repos[0] == w.Root {
		return w.Root
	}
	return ByActivity(w.Repos)[0]
}

func (w Workspace) Choices() []string {
	repos := slices.Clone(w.Repos)
	if len(repos) > 0 && repos[0] == w.Root {
		for _, neighbor := range ReposIn(filepath.Dir(w.Root)) {
			if neighbor != w.Root {
				repos = append(repos, neighbor)
			}
		}
	}
	return ByActivity(repos)
}

func ByActivity(repos []string) []string {
	sorted := append([]string(nil), repos...)
	when := make(map[string]time.Time, len(repos))
	for _, r := range repos {
		when[r] = activity(r)
	}
	sort.SliceStable(sorted, func(i, j int) bool { return when[sorted[i]].After(when[sorted[j]]) })
	return sorted
}

func activity(root string) time.Time {
	dir := gitDir(root)
	var last time.Time
	for _, name := range []string{"index", "HEAD", filepath.Join("logs", "HEAD")} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

// In a worktree, .git is a file that says where the folder is.
func gitDir(root string) string {
	path := filepath.Join(root, ".git")
	data, err := readSmall(path)
	if err != nil {
		return path
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		return path
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	return dir
}

// Opened without blocking, as a folder may hold a pipe or a device under the
// name of one of git's files.
func readSmall(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readRegular(f, 64<<10)
}

func readRegular(f *os.File, limit int64) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

func BranchName(root string) string {
	data, err := readSmall(filepath.Join(gitDir(root), "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(head, "ref: "); ok {
		return strings.TrimPrefix(ref, "refs/heads/")
	}
	if len(head) > 8 {
		return head[:8]
	}
	return head
}

// Git prints paths with links resolved.
func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}
