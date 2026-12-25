package sidebar

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/rex"
	"github.com/tchcd/rex-sidebars/internal/ui"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

const (
	FilesSidebar = "rexplore"
	RepoSidebar  = "rexrepo"
)

type Program struct {
	Name  string
	Other string
	Title string
	Key   string
	Tools []Tool
	New   func(env Env, dir string) tea.Model
}

var toolTimeout = 5 * time.Second

type Tool struct {
	Name    string
	For     string
	Install string
	Check   []string
	Login   string
}

type settings struct {
	icons  string
	editor string
}

func (s *settings) register(fs *flag.FlagSet) {
	fs.StringVar(&s.icons, "icons", "nerd", "")
	fs.StringVar(&s.editor, "editor", "", "")
}

func (s settings) args() []string {
	args := []string{"--icons=" + s.icons}
	if s.editor != "" {
		args = append(args, "--editor="+s.editor)
	}
	return args
}

func (s settings) check() error {
	if s.icons != "nerd" && s.icons != "plain" {
		return fmt.Errorf("--icons is nerd or plain, not %q", s.icons)
	}
	return nil
}

func (s settings) editorCommand() []string {
	for _, command := range []string{s.editor, os.Getenv("VISUAL"), os.Getenv("EDITOR")} {
		if words := splitCommand(command); len(words) > 0 {
			return words
		}
	}
	return []string{"vi"}
}

func splitCommand(command string) []string {
	var words []string
	var word strings.Builder
	var quote rune
	inWord, escaped := false, false
	for _, r := range command {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			inWord, escaped = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			inWord, quote = true, r
		case unicode.IsSpace(r):
			if inWord {
				words = append(words, word.String())
				word.Reset()
			}
			inWord = false
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words
}

func Main(p Program) int {
	extendPath()
	err := p.run(os.Args[1:], os.Stdout)
	if err == nil {
		return 0
	}
	fmt.Fprintf(os.Stderr, "%s: %s\n", p.Name, ui.Clean(err.Error()))
	return 1
}

func (p Program) run(args []string, out io.Writer) error {
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "toggle":
		return p.toggle(args[1:])
	case "view":
		return p.view(args[1:])
	case "edit":
		return p.edit(args[1:])
	case "setup":
		return p.setup(out)
	case "doctor":
		return p.doctor(out)
	case "version", "--version":
		_, err := fmt.Fprintln(out, p.Name, version())
		return err
	case "help", "--help", "-h":
		_, err := fmt.Fprint(out, p.usage())
		return err
	default:
		return p.show(args)
	}
}

func (p Program) usage() string {
	return fmt.Sprintf(`%[1]s: %[2]s for the Rex terminal

Usage:
  %[1]s [DIR]     show it in this terminal
  %[1]s toggle    open or close it beside the current Rex pane
  %[1]s setup     add it to Rex, or update it there
  %[1]s doctor    check what it needs
  %[1]s version   print the version

Options, for [DIR] and toggle:
  --icons nerd|plain   symbols from a Nerd Font, or plain ones (default nerd)
  --editor COMMAND     the editor to use (default $VISUAL, $EDITOR, or vi)

Options for toggle:
  --both               the same for %[3]s: open both, or close what is open
`, p.Name, strings.ToLower(p.Title), p.Other)
}

func (p Program) flags() *flag.FlagSet {
	fs := flag.NewFlagSet(p.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func (p Program) show(args []string) error {
	var s settings
	fs := p.flags()
	s.register(fs)
	anchor := fs.String("anchor", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := s.check(); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("one folder at most; see %s help", p.Name)
	}
	dir := "."
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if info, err := os.Stat(dir); err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	env, err := newEnv(s, *anchor)
	if err != nil {
		return err
	}
	if self := rex.CurrentPane(); self != "" {
		defer removeState(self, "anchor")
	}
	model := p.New(env, dir)
	if env.hasButton() {
		model = newHideable(model, places[p.Name].side)
	}
	_, err = tea.NewProgram(model).Run()
	return err
}

type Config struct {
	Anchor string
	Icons  string
	Editor string
}

func NewEnv(c Config) (Env, error) {
	return newEnv(settings{icons: c.Icons, editor: c.Editor}, c.Anchor)
}

func newEnv(s settings, anchor string) (Env, error) {
	executable, err := os.Executable()
	if err != nil {
		return Env{}, err
	}
	return Env{Icons: ui.NewIcons(s.icons), anchor: anchor, rex: rex.New(), executable: executable, settings: s}, nil
}

func (p Program) view(args []string) error {
	// The sidebar's own settings come first, then the request.
	var s settings
	fs := p.flags()
	s.register(fs)
	anchor := fs.String("anchor", "", "")
	split := 0
	for split < len(args) {
		name, _, _ := strings.Cut(strings.TrimPrefix(args[split], "--"), "=")
		if fs.Lookup(name) == nil {
			break
		}
		split++
	}
	if err := fs.Parse(args[:split]); err != nil {
		return err
	}
	if err := s.check(); err != nil {
		return err
	}
	request, err := viewer.ParseRequest(args[split:])
	if err != nil {
		return err
	}
	env, err := newEnv(s, *anchor)
	if err != nil {
		return err
	}
	options := viewer.Options{Editor: s.editorCommand(), Icons: ui.NewIcons(s.icons)}
	if self := rex.CurrentPane(); self != "" && *anchor != "" {
		// So that the sidebars find this viewer, and toggling one works with
		// the focus here.
		if err := writeState(self, "anchor", *anchor); err != nil {
			return err
		}
		defer removeState(self, "anchor")
		defer removeState(self, "view")
		options.Next = viewerRequests(self)
	}
	if _, err = tea.NewProgram(viewer.New(request, options)).Run(); err != nil {
		return err
	}
	env.focusOpener()
	return nil
}

func (p Program) edit(args []string) error {
	fs := p.flags()
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("no editor to run")
	}
	env, err := newEnv(settings{}, "")
	if err != nil {
		return err
	}
	cmd := exec.Command(fs.Arg(0), fs.Args()[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	env.focusOpener()
	return err
}

func (p Program) toggle(args []string) error {
	var s settings
	fs := p.flags()
	s.register(fs)
	pane := fs.String("block", rex.CurrentPane(), "")
	both := fs.Bool("both", false, "")
	part := fs.Bool("part", false, "") // --both starts the other program with it, and sees to the widths itself
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := s.check(); err != nil {
		return err
	}
	if *pane == "" {
		return errors.New("this is not a Rex pane; name one with --block")
	}
	env, err := newEnv(s, "")
	if err != nil {
		return err
	}

	ctx := context.Background()
	anchor := *pane
	// With the focus on a sidebar or a viewer, the pane meant is the one it
	// belongs to.
	if of, _ := readState(anchor, "anchor"); of != "" {
		anchor = of
	}
	removeOldState()
	// A key pressed twice in a row starts this twice.
	unlock, err := lockState(anchor, p.Name+".lock")
	if err != nil {
		return err
	}
	defer unlock()
	panes, err := env.rex.Panes(ctx, *pane)
	if err != nil {
		return err
	}
	if _, ok := rex.Find(panes, anchor); !ok {
		return errors.New("the pane this sidebar belongs to is gone")
	}
	names := []string{p.Name}
	if *both {
		names = append(names, p.Other)
	}
	widths, layout := env.readWidths(ctx, panes, anchor)
	closed := false
	for _, name := range names {
		open, ok := findSidebar(panes, name, anchor)
		if !ok {
			continue
		}
		if err := env.rex.Close(ctx, open.ID); err != nil {
			return err
		}
		removeState(open.ID, "anchor")
		delete(widths.panes, open.ID)
		closed = true
	}
	if closed {
		unlock()
		widths.keep(ctx)
		return nil
	}

	dir, err := env.rex.Directory(ctx, anchor)
	if err != nil {
		return err
	}
	place := places[p.Name]
	width := place.width(widths.tab)
	percent := width * 100
	if space := layout.Width(anchor); space > 0 {
		percent = min(percent/space, 50)
	}
	command := append([]string{env.executable}, s.args()...)
	opened, err := env.rex.Split(ctx, rex.SplitOptions{
		Beside: anchor, Side: place.side, Percent: int(math.Round(percent)), Label: p.Name, Dir: dir,
		Command: append(command, "--anchor="+anchor, "--", dir),
	})
	if err != nil {
		return err
	}
	if err := writeState(opened, "anchor", anchor); err != nil || *part {
		return err
	}
	widths.panes[opened] = sized{place.side, width}
	if *both {
		err = openOther(ctx, env.executable, p.Other, append([]string{"toggle", "--part", "--block=" + anchor}, s.args()...))
		if panes, listErr := env.rex.Panes(ctx, anchor); listErr == nil {
			if other, ok := findSidebar(panes, p.Other, anchor); ok {
				place := places[p.Other]
				widths.panes[other.ID] = sized{place.side, place.width(widths.tab)}
			}
		}
	}
	unlock()
	widths.keep(ctx)
	return err
}

func openOther(ctx context.Context, executable, name string, args []string) error {
	path := filepath.Join(filepath.Dir(executable), name)
	if _, err := os.Stat(path); err != nil {
		if path, err = exec.LookPath(name); err != nil {
			return fmt.Errorf("%s is not installed", name)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, path, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// A program that Rex starts may get only the system's PATH.
func extendPath() {
	path := filepath.SplitList(os.Getenv("PATH"))
	have := map[string]bool{}
	for _, dir := range path {
		have[dir] = true
	}
	extra := []string{"/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		extra = append(extra, filepath.Join(home, ".local", "bin"), filepath.Join(home, "go", "bin"))
	}
	for _, dir := range extra {
		if !have[dir] {
			path = append(path, dir)
		}
	}
	_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
}

var buildVersion string

func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

var noLogin = regexp.MustCompile(`(?i)auth login|no token found|401 unauthorized`)

// missing lists the commands that make the tool ready. An error means that
// there is no telling, as when the network is down.
func (t Tool) missing() ([]string, error) {
	path, err := exec.LookPath(t.Name)
	if err != nil {
		return []string{t.Install, t.Login}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, t.Check...)
	cmd.Dir = "/" // glab reads settings from the repository it is started in
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil && ctx.Err() == nil && noLogin.Match(out) {
		return []string{t.Login}, nil
	}
	return nil, err
}
