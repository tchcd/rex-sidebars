package uitest

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const patience = 30 * time.Second

type Screen struct {
	t        *testing.T
	model    tea.Model
	messages chan tea.Msg
	done     chan struct{}
	quit     bool
}

func New(t *testing.T, model tea.Model, width, height int) *Screen {
	t.Helper()
	s := &Screen{t: t, model: model, messages: make(chan tea.Msg), done: make(chan struct{})}
	t.Cleanup(func() { close(s.done) })
	s.start(model.Init())
	s.Send(tea.WindowSizeMsg{Width: width, Height: height})
	return s
}

func (s *Screen) start(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if msg == nil {
			return
		}
		select {
		case s.messages <- msg:
		case <-s.done:
		}
	}()
}

func (s *Screen) Send(msg tea.Msg) {
	if _, ok := msg.(tea.QuitMsg); ok {
		s.quit = true
		return
	}
	// tea.Batch and tea.Sequence return lists of commands; the order of a
	// sequence does not matter to these tests.
	if list := reflect.ValueOf(msg); list.Kind() == reflect.Slice && list.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
		for i := range list.Len() {
			s.start(list.Index(i).Interface().(tea.Cmd))
		}
		return
	}
	var cmd tea.Cmd
	s.model, cmd = s.model.Update(msg)
	s.start(cmd)
}

func (s *Screen) Press(keys ...string) {
	s.t.Helper()
	named := map[string]rune{
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEscape, "backspace": tea.KeyBackspace,
		"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
	}
	for _, key := range keys {
		if code, ok := named[key]; ok {
			s.Send(tea.KeyPressMsg{Code: code})
			continue
		}
		letter, ok := strings.CutPrefix(key, "ctrl+")
		if !ok || len([]rune(letter)) != 1 {
			s.t.Fatalf("no key is called %q", key)
		}
		s.Send(tea.KeyPressMsg{Code: []rune(letter)[0], Mod: tea.ModCtrl})
	}
}

func (s *Screen) Type(text string) {
	for _, r := range text {
		s.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func (s *Screen) Click(x, y int) {
	s.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func (s *Screen) Text() string {
	lines := strings.Split(ansi.Strip(s.Styled()), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

func (s *Screen) Styled() string { return s.model.View().Content }

func (s *Screen) Row(text string) int {
	for i, line := range strings.Split(s.Text(), "\n") {
		if strings.Contains(line, text) {
			return i
		}
	}
	return -1
}

func (s *Screen) WaitFor(texts ...string) {
	s.t.Helper()
	s.wait("the screen to show "+strings.Join(texts, ", "), func() bool {
		for _, text := range texts {
			if !strings.Contains(s.Text(), text) {
				return false
			}
		}
		return true
	})
}

func (s *Screen) WaitGone(text string) {
	s.t.Helper()
	s.wait("the screen to lose "+text, func() bool { return !strings.Contains(s.Text(), text) })
}

func (s *Screen) WaitQuit() {
	s.t.Helper()
	s.wait("the program to quit", func() bool { return s.quit })
}

func (s *Screen) Wait(what string, ok func() bool) {
	s.t.Helper()
	s.wait(what, ok)
}

func (s *Screen) wait(what string, ok func() bool) {
	s.t.Helper()
	deadline := time.After(patience)
	look := time.NewTicker(20 * time.Millisecond)
	defer look.Stop()
	for !ok() {
		select {
		case msg := <-s.messages:
			s.Send(msg)
		case <-look.C:
		case <-deadline:
			s.t.Fatalf("waited too long for %s; the screen is:\n%s", what, s.Text())
		}
	}
}

func Repo(t *testing.T, dir string, files ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	Git(t, dir, "init", "-q", "-b", "main")
	for i := 0; i+1 < len(files); i += 2 {
		Write(t, dir, files[i], files[i+1])
	}
	Git(t, dir, "add", ".")
	Git(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	return dir
}

func Git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=dev", "GIT_AUTHOR_EMAIL=dev@example.com",
		"GIT_COMMITTER_NAME=dev", "GIT_COMMITTER_EMAIL=dev@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func Write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func FakeProgram(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nFAKE_DIR='"+dir+"'\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}
