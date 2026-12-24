package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type Kind int

const (
	Unchanged Kind = iota
	Ignored
	Untracked
	Added
	Modified
	Renamed
	Deleted
	Conflicted
)

func (k Kind) Letter() string {
	switch k {
	case Untracked:
		return "?"
	case Added:
		return "A"
	case Modified:
		return "M"
	case Renamed:
		return "R"
	case Deleted:
		return "D"
	case Conflicted:
		return "U"
	default:
		return ""
	}
}

type Change struct {
	Path    string
	OldPath string
	Kind    Kind
	Lines   *LineCount
}

type LineCount struct {
	Added, Deleted int
}

type Status struct {
	Branch   string
	Head     string
	Upstream string
	Ahead    int
	Behind   int
	Tracked  bool
	Changes  []Change
	Ignored  []string
}

func ReadStatus(ctx context.Context, root string) (Status, error) {
	w, err := openWorktree(ctx, root)
	if err != nil {
		return Status{}, err
	}
	status, err := w.status(ctx, "all")
	if err != nil {
		return Status{}, err
	}

	against, err := head(ctx, root)
	if err != nil {
		return Status{}, err
	}
	counts, err := w.git(ctx, "diff", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", "--numstat", "-z", against, "--")
	if err != nil {
		return Status{}, err
	}
	applyCounts(status.Changes, parseNumstat(counts))
	countUntracked(root, status.Changes)
	return status, nil
}

func ReadStatusWithIgnored(ctx context.Context, root string) (Status, error) {
	w, err := openWorktree(ctx, root)
	if err != nil {
		return Status{}, err
	}
	return w.status(ctx, "normal", "--ignored")
}

// This runs every few seconds, so links, binary files and whatever exceeds the
// budget are left out.
func countUntracked(root string, changes []Change) {
	budget := int64(8 << 20)
	folder, err := os.OpenRoot(root)
	if err != nil {
		return
	}
	defer func() { _ = folder.Close() }()
	for i, c := range changes {
		if c.Kind != Untracked {
			continue
		}
		path := filepath.FromSlash(c.Path)
		info, err := folder.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > budget {
			continue
		}
		f, err := folder.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			continue
		}
		data, err := readRegular(f, budget)
		_ = f.Close()
		budget -= int64(len(data))
		if err != nil || bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
			continue
		}
		lines := bytes.Count(data, []byte("\n"))
		if len(data) > 0 && data[len(data)-1] != '\n' {
			lines++
		}
		changes[i].Lines = &LineCount{Added: lines}
	}
}

func parseStatus(out string) Status {
	var s Status
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		record := records[i]
		if len(record) < 2 {
			continue
		}
		switch record[0] {
		case '#':
			s.parseHeader(record)
		case '1':
			if f := strings.SplitN(record, " ", 9); len(f) == 9 {
				s.Changes = append(s.Changes, Change{Path: f[8], Kind: kindOf(f[1])})
			}
		case '2':
			f := strings.SplitN(record, " ", 10)
			if len(f) == 10 && i+1 < len(records) {
				i++ // the old path is a record of its own
				s.Changes = append(s.Changes, Change{Path: f[9], OldPath: records[i], Kind: Renamed})
			}
		case 'u':
			if f := strings.SplitN(record, " ", 11); len(f) == 11 {
				s.Changes = append(s.Changes, Change{Path: f[10], Kind: Conflicted})
			}
		case '?':
			s.Changes = append(s.Changes, Change{Path: record[2:], Kind: Untracked})
		case '!':
			s.Ignored = append(s.Ignored, record[2:])
		}
	}
	return s
}

func (s *Status) parseHeader(record string) {
	key, value, _ := strings.Cut(strings.TrimPrefix(record, "# "), " ")
	switch key {
	case "branch.oid":
		if value != "(initial)" {
			s.Head = value
		}
	case "branch.head":
		if value != "(detached)" {
			s.Branch = value
		}
	case "branch.upstream":
		s.Upstream = value
	case "branch.ab":
		ahead, behind, _ := strings.Cut(value, " ")
		s.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
		s.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
		s.Tracked = true
	}
}

func kindOf(xy string) Kind {
	switch {
	case strings.Contains(xy, "D"):
		return Deleted
	case strings.Contains(xy, "A"):
		return Added
	case strings.ContainsAny(xy, "RC"):
		return Renamed
	default:
		return Modified
	}
}

func parseNumstat(out string) map[string]LineCount {
	counts := map[string]LineCount{}
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		f := strings.SplitN(records[i], "\t", 3)
		if len(f) != 3 {
			continue
		}
		path := f[2]
		if path == "" {
			if i+2 >= len(records) {
				break
			}
			path = records[i+2]
			i += 2
		}
		added, errAdded := strconv.Atoi(f[0])
		deleted, errDeleted := strconv.Atoi(f[1])
		if errAdded == nil && errDeleted == nil {
			counts[path] = LineCount{Added: added, Deleted: deleted}
		}
	}
	return counts
}

func applyCounts(changes []Change, counts map[string]LineCount) {
	for i := range changes {
		if c, ok := counts[changes[i].Path]; ok {
			changes[i].Lines = &c
		}
	}
}

func Total(changes []Change) LineCount {
	var total LineCount
	for _, c := range changes {
		if c.Lines != nil {
			total.Added += c.Lines.Added
			total.Deleted += c.Lines.Deleted
		}
	}
	return total
}

func (s Status) Marks(root string) map[string]Kind {
	marks := map[string]Kind{}
	for _, path := range s.Ignored {
		marks[filepath.Join(root, filepath.FromSlash(path))] = Ignored
	}
	for _, c := range s.Changes {
		path := filepath.Join(root, filepath.FromSlash(c.Path))
		marks[path] = c.Kind
		for dir := filepath.Dir(path); len(dir) >= len(root); dir = filepath.Dir(dir) {
			if inherited := folderKind(c.Kind); inherited > marks[dir] {
				marks[dir] = inherited
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return marks
}

func folderKind(k Kind) Kind {
	switch k {
	case Untracked, Conflicted:
		return k
	default:
		return Modified
	}
}
