package git

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type worktree struct {
	root           string
	env            []string
	hidesUntracked bool
}

// Git runs a filter's program on changed files, even just to compare them. A
// repository that came as an archive can bring such a program along in its own
// configuration, so only filters from outside it are left on. Git LFS is one of
// those, but runs the extensions that the repository names, and writes where the
// repository says, so with such settings no filter is left on.
func openWorktree(ctx context.Context, root string) (worktree, error) {
	w := worktree{root: root}
	out, code, err := gitCode(ctx, root, nil, "config", "--show-scope", "-z", "--get-regexp",
		`^(filter\..*\.(clean|smudge|process|required)|lfs\.extension\..*|lfs\.storage|status\.showuntrackedfiles)$`)
	if code == 1 {
		return w, nil
	}
	if err != nil {
		return w, err
	}

	outside := map[string]string{}
	var own []string
	noFilters := false
	records := strings.Split(out, "\x00")
	for i := 0; i+1 < len(records); i += 2 {
		scope := records[i]
		key, value, _ := strings.Cut(records[i+1], "\n")
		switch {
		case key == "status.showuntrackedfiles":
			w.hidesUntracked = value == "no" || value == "false"
		case strings.HasPrefix(key, "lfs."):
			noFilters = noFilters || scope == "local" || scope == "worktree"
		case scope == "local" || scope == "worktree":
			own = append(own, key)
		default:
			outside[key] = value
		}
	}
	if noFilters {
		for key := range outside {
			own = append(own, key)
		}
		clear(outside)
	}
	if len(own) == 0 {
		return w, nil
	}
	count, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	for _, key := range own {
		value, ok := outside[key]
		if !ok && strings.HasSuffix(key, ".required") {
			value = "false"
		}
		w.env = append(w.env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", count, key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", count, value))
		count++
	}
	w.env = append(w.env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", count))
	return w, nil
}

func (w worktree) git(ctx context.Context, args ...string) (string, error) {
	out, _, err := gitCode(ctx, w.root, w.env, args...)
	return out, err
}

func (w worktree) status(ctx context.Context, untracked string, args ...string) (Status, error) {
	if w.hidesUntracked {
		untracked = "no"
	}
	// Looking into submodules would run git with their configuration.
	out, err := w.git(ctx, append([]string{
		"status", "--porcelain=v2", "--branch", "-z",
		"--ignore-submodules=dirty", "--untracked-files=" + untracked,
	}, args...)...)
	if err != nil {
		return Status{}, err
	}
	return parseStatus(out), nil
}
