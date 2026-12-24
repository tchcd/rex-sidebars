package viewer

import (
	"errors"
	"flag"
	"io"
	"path/filepath"

	"github.com/tchcd/rex-sidebars/internal/git"
)

type Request struct {
	Root   string
	Commit string

	Path      string
	OldPath   string
	Untracked bool
	Base      string
	Tip       string
	Diff      bool
}

func (r Request) Change() git.Change {
	c := git.Change{Path: r.Path, OldPath: r.OldPath, Kind: git.Modified}
	if r.Untracked {
		c.Kind = git.Untracked
	}
	return c
}

func (r Request) File() string {
	if r.Path == "" {
		return ""
	}
	return filepath.Join(r.Root, filepath.FromSlash(r.Path))
}

func (r Request) Args() []string {
	args := []string{"--root=" + r.Root}
	for _, f := range []struct{ name, value string }{
		{"commit", r.Commit}, {"path", r.Path}, {"old-path", r.OldPath}, {"base", r.Base}, {"tip", r.Tip},
	} {
		if f.value != "" {
			args = append(args, "--"+f.name+"="+f.value)
		}
	}
	if r.Untracked {
		args = append(args, "--untracked")
	}
	if r.Diff {
		args = append(args, "--diff")
	}
	return args
}

func ParseRequest(args []string) (Request, error) {
	var r Request
	fs := flag.NewFlagSet("view", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&r.Root, "root", "", "")
	fs.StringVar(&r.Commit, "commit", "", "")
	fs.StringVar(&r.Path, "path", "", "")
	fs.StringVar(&r.OldPath, "old-path", "", "")
	fs.StringVar(&r.Base, "base", "", "")
	fs.StringVar(&r.Tip, "tip", "", "")
	fs.BoolVar(&r.Untracked, "untracked", false, "")
	fs.BoolVar(&r.Diff, "diff", false, "")
	if err := fs.Parse(args); err != nil {
		return Request{}, err
	}
	if r.Root == "" || (r.Path == "") == (r.Commit == "") {
		return Request{}, errors.New("view needs --root and either --path or --commit")
	}
	return r, nil
}
