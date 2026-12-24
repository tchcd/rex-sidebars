package git

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func ByWork(ctx context.Context, repos []string) []string {
	when := lastWorked(ctx, repos)
	sorted := slices.Clone(repos)
	slices.SortStableFunc(sorted, func(a, b string) int { return when[b].Compare(when[a]) })
	return sorted
}

// The times of git's own files say less than its log: housekeeping and other
// programs touch them.
func lastWorked(ctx context.Context, roots []string) map[string]time.Time {
	const atOnce = 6
	var (
		wait  sync.WaitGroup
		mu    sync.Mutex
		slots = make(chan struct{}, atOnce)
		when  = make(map[string]time.Time, len(roots))
	)
	for _, root := range roots {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			last := lastLogged(headLog(root))
			if w, err := openWorktree(ctx, root); err == nil {
				if status, err := w.status(ctx, "normal"); err == nil {
					for _, c := range status.Changes {
						info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(c.Path)))
						if err == nil && info.ModTime().After(last) {
							last = info.ModTime()
						}
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			when[root] = last
		})
	}
	wait.Wait()
	return when
}

func setWorked(ctx context.Context, root string, branches []Branch) {
	folders := []string{root}
	for _, b := range branches {
		if b.Folder != "" && b.Folder != root {
			folders = append(folders, b.Folder)
		}
	}
	switched := map[string]time.Time{}
	for _, folder := range folders {
		for _, e := range readLog(headLog(folder), 1<<20) {
			names, ok := strings.CutPrefix(e.what, "checkout: moving from ")
			from, to, both := strings.Cut(names, " to ")
			if !ok || !both {
				continue
			}
			for _, name := range []string{from, to} {
				if e.time.After(switched[name]) {
					switched[name] = e.time
				}
			}
		}
	}
	inFolder := lastWorked(ctx, folders)
	logs := filepath.Join(commonDir(root), "logs", "refs", "heads")
	for i := range branches {
		b := &branches[i]
		if !strings.HasPrefix(b.Ref, localRefs) {
			continue
		}
		b.Worked = lastLogged(filepath.Join(logs, filepath.FromSlash(b.Name)))
		for _, t := range []time.Time{switched[b.Name], inFolder[b.Folder]} {
			if t.After(b.Worked) {
				b.Worked = t
			}
		}
		if b.Worked.IsZero() {
			b.Worked = b.Time // git may be told to keep no log
		}
	}
}

func headLog(root string) string { return filepath.Join(gitDir(root), "logs", "HEAD") }

func commonDir(root string) string {
	dir := gitDir(root)
	data, err := readSmall(filepath.Join(dir, "commondir"))
	if err != nil {
		return dir
	}
	common := strings.TrimSpace(string(data))
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	return common
}

type logged struct {
	time time.Time
	what string
}

func lastLogged(path string) time.Time {
	entries := readLog(path, 16<<10)
	if len(entries) == 0 {
		return time.Time{}
	}
	return entries[len(entries)-1].time
}

// Asking git for the log would take a process for every branch.
func readLog(path string, limit int64) []logged {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, err := io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-limit), limit))
	if err != nil {
		return nil
	}
	var entries []logged
	for line := range strings.Lines(string(data)) {
		// Two hashes, a name, an address, the time and its zone; then what was done.
		who, what, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		f := strings.Fields(who)
		if len(f) < 3 {
			continue
		}
		if seconds, err := strconv.ParseInt(f[len(f)-2], 10, 64); err == nil {
			entries = append(entries, logged{time.Unix(seconds, 0), what})
		}
	}
	return entries
}
