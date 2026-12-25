package viewer_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tchcd/rex-sidebars/internal/ui"
	"github.com/tchcd/rex-sidebars/internal/uitest"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

const (
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	cyan   = "\x1b[36m"
	purple = "\x1b[35m"
)

func open(t *testing.T, r viewer.Request) *uitest.Screen {
	t.Helper()
	return uitest.New(t, viewer.New(r, viewer.Options{Icons: ui.NewIcons("plain")}), 80, 12)
}

func folder(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	uitest.Write(t, dir, name, content)
	return dir
}

func numbered(count int) string {
	var b strings.Builder
	for i := range count {
		fmt.Fprintf(&b, "line %d\n", i+1)
	}
	return b.String()
}

func wantText(t *testing.T, s *uitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(s.Text(), text) {
			t.Errorf("no %q on the screen:\n%s", text, s.Text())
		}
	}
}

func wantNoText(t *testing.T, s *uitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if strings.Contains(s.Text(), text) {
			t.Errorf("%q is on the screen:\n%s", text, s.Text())
		}
	}
}

func wantStyled(t *testing.T, s *uitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(s.Styled(), text) {
			t.Errorf("no %q on the screen:\n%q", text, s.Styled())
		}
	}
}

func waitStyled(t *testing.T, s *uitest.Screen, text string) {
	t.Helper()
	s.Wait(fmt.Sprintf("the style %q", text), func() bool { return strings.Contains(s.Styled(), text) })
}

func TestFile(t *testing.T) {
	t.Parallel()
	dir := folder(t, "cmd/main.go", "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	s := open(t, viewer.Request{Root: dir, Path: "cmd/main.go"})
	s.WaitFor("cmd/main.go", "File | Diff", "5/5", "1  package main", `4      println("hi")`)
	waitStyled(t, s, purple+"func")
	waitStyled(t, s, green+`"hi"`)
	wantNoText(t, s, "6 ")
}

func TestScroll(t *testing.T) {
	t.Parallel()
	s := open(t, viewer.Request{Root: folder(t, "a.txt", numbered(100)), Path: "a.txt"})
	first := func(line int) {
		t.Helper()
		if got := s.Row(fmt.Sprintf(" %d  line %d", line, line)); got != 1 {
			t.Errorf("line %d is on row %d, want 1:\n%s", line, got, s.Text())
		}
	}
	s.WaitFor("line 10", "10/100")
	s.Press("up")
	first(1)
	s.Press("down", "down")
	first(3)
	wantText(t, s, "12/100")
	s.Press("up", "pgdown")
	first(11)
	s.Press("pgup")
	first(2)
	s.Send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	first(5)
	s.Send(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	first(2)
	s.Press("end")
	first(91)
	wantText(t, s, "100/100")
	s.Press("down", "pgdown")
	first(91)
	s.Send(tea.WindowSizeMsg{Width: 80, Height: 22})
	first(81)
	s.Press("home")
	first(1)
}

func TestSideways(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("0123456789", 15)
	s := open(t, viewer.Request{Root: folder(t, "a.txt", "short\n"+long+"\n"), Path: "a.txt"})
	s.WaitFor("2  0123456789", "5›")
	wantNoText(t, s, "‹")
	s.Press("right")
	wantText(t, s, "1  ‹\n", "2  ‹90123", "›")
	for range 30 {
		s.Press("right")
	}
	wantText(t, s, "123456789\n")
	wantNoText(t, s, "›")
	for range 30 {
		s.Press("left")
	}
	wantText(t, s, "1  short", "2  0123456789")
	wantNoText(t, s, "‹")
}

func TestOddCharacters(t *testing.T) {
	t.Parallel()
	dir := folder(t, "a.txt", "\uFEFFa\tb\n日本\tc\ncrlf\r\nesc \x1b[31mred\x07\nbad \xff utf\nend\u202e\n")
	s := open(t, viewer.Request{Root: dir, Path: "a.txt"})
	s.WaitFor("1  a   b\n", "2  日本    c\n", "3  crlf\n", "4  esc \uFFFD[31mred\uFFFD\n", "5  bad \uFFFD utf\n", "6  end\uFFFD\n")
	wantNoText(t, s, "\r", "\uFEFF")
}

func TestWideCharactersAtTheEdges(t *testing.T) {
	t.Parallel()
	dir := folder(t, "a.txt", strings.Repeat("日本語", 40)+"\nx"+strings.Repeat("日本語", 40)+"\n")
	s := open(t, viewer.Request{Root: dir, Path: "a.txt"})
	s.WaitFor("日本", "›")
	for range 25 {
		wantCells(t, s, 80, 12)
		s.Press("right")
	}
	wantText(t, s, "‹")
}

func TestNotShown(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	outside := folder(t, "secret.txt", "secret\n")
	uitest.Write(t, dir, "binary", "abc\x00def")
	uitest.Write(t, dir, "big", strings.Repeat("0123456\n", 2<<20/8)+"x")
	uitest.Write(t, dir, "empty", "")
	uitest.Write(t, dir, "real.txt", "inside\n")
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"in": "real.txt", "out": filepath.Join(outside, "secret.txt"), "broken": "nowhere",
		"topipe": "pipe", "device": os.DevNull, "outdir": outside,
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{
		"binary":            "binary file",
		"big":               "over 2 MB",
		"empty":             "This file is empty",
		"pipe":              "Not a regular file",
		"topipe":            "Not a regular file",
		"in":                "1  inside",
		"out":               "leads out of the folder: ",
		"outdir/secret.txt": "leads out of the folder: ",
		"device":            "leads out of the folder: " + os.DevNull,
		"broken":            "A broken link to nowhere",
		"..":                "leads out of the folder: ",
		".":                 "This is a folder",
		"gone.txt":          "Not in a git repository",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			s := open(t, viewer.Request{Root: dir, Path: path})
			s.WaitFor(want)
			wantNoText(t, s, "  secret")
		})
	}
}

func TestUncommittedDiff(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", numbered(30), "same.txt", "same\n")
	uitest.Write(t, repo, "a.txt", strings.Replace(numbered(30), "line 20\n", "line twenty\nand more\n", 1))

	s := open(t, viewer.Request{Root: repo, Path: "a.txt", Diff: true})
	s.WaitFor("diff --git a/a.txt b/a.txt", "@@ -17,7 +17,8 @@", "17 17   line 17", "20     -line 20", "   20  +line twenty", "   21  +and more", "21 22   line 21")
	wantStyled(t, s, red+"-line 20", green+"+line twenty", cyan+"@@ -17,7 +17,8 @@", "\x1b[1mdiff --git")
	wantNoText(t, s, "index ", "--- a", "+++ b")

	s.Press("tab")
	s.WaitFor("1  line 1", "31")
	s.Press("tab")
	s.WaitFor("-line 20")
	s.Click(strings.Index(strings.Split(s.Text(), "\n")[0], "File"), 0)
	s.WaitFor("1  line 1")

	s = open(t, viewer.Request{Root: repo, Path: "same.txt"})
	s.WaitFor("1  same")
	s.Press("tab")
	s.WaitFor("No changes")
}

func TestBranchDiff(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", "one\n")
	uitest.Git(t, repo, "switch", "-q", "-c", "topic")
	uitest.Write(t, repo, "a.txt", "one\ncommitted\n")
	uitest.Git(t, repo, "commit", "-q", "-am", "add")
	uitest.Write(t, repo, "a.txt", "one\ncommitted\nuncommitted\n")

	s := open(t, viewer.Request{Root: repo, Path: "a.txt", Base: "main", Diff: true})
	s.WaitFor("+committed")
	wantNoText(t, s, "+uncommitted")
	s.Press("tab")
	s.WaitFor("3  uncommitted")
}

func TestUntracked(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", "one\n")
	uitest.Write(t, repo, "new file.txt", "fresh")
	uitest.Write(t, repo, "sub/b.txt", "b\n")
	if err := syscall.Mkfifo(filepath.Join(repo, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := open(t, viewer.Request{Root: repo, Path: "new file.txt", Untracked: true, Diff: true})
	s.WaitFor("1  +fresh", `\ No newline at end of file`)

	open(t, viewer.Request{Root: repo, Path: "pipe", Untracked: true, Diff: true}).WaitFor("Not a regular file")
	open(t, viewer.Request{Root: repo, Path: "sub/", Untracked: true, Diff: true}).WaitFor("This is a folder")
}

func TestDeleted(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", "one\n")
	if err := os.Remove(filepath.Join(repo, "a.txt")); err != nil {
		t.Fatal(err)
	}
	s := open(t, viewer.Request{Root: repo, Path: "a.txt"})
	s.WaitFor("1    -one")
	wantNoText(t, s, "File")
	s.Press("tab", "ctrl+e")
	wantText(t, s, "-one", "This file does not exist")

	open(t, viewer.Request{Root: repo, Path: "never.txt"}).WaitFor("This file does not exist")
}

func TestRenamed(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "old.txt", numbered(20))
	uitest.Git(t, repo, "mv", "old.txt", "new.txt")
	uitest.Write(t, repo, "new.txt", numbered(20)+"more\n")
	s := open(t, viewer.Request{Root: repo, Path: "new.txt", OldPath: "old.txt", Diff: true})
	s.WaitFor("old.txt → new.txt", "rename from old.txt", "rename to new.txt", "+more")
	wantNoText(t, s, "+line 1")
}

func TestCommit(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", "one\n", "b.txt", "one\n")
	uitest.Write(t, repo, "a.txt", "two\n")
	uitest.Write(t, repo, "b.txt", "two\n")
	uitest.Git(t, repo, "commit", "-q", "-am", "Change both\n\ndiff --git is only text here")
	hash, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	r := viewer.Request{Root: repo, Commit: strings.TrimSpace(string(hash))}
	s := uitest.New(t, viewer.New(r, viewer.Options{}), 80, 40)
	s.WaitFor("Commit "+r.Commit[:8]+" ", "Author:     dev", "    Change both", "    diff --git is only", "2 files changed",
		"diff --git a/a.txt b/a.txt", "diff --git a/b.txt b/b.txt", "1    -one", "  1  +two")
	wantStyled(t, s, green+"+\x1b[m"+red+"-")
	wantNoText(t, s, "File", "index ")
	s.Press("tab", "ctrl+e")
	wantText(t, s, "Change both", "A commit has no file to edit")
	s.Press("down")
	wantNoText(t, s, "no file to edit")

	open(t, viewer.Request{Root: repo, Commit: "0123456"}).WaitFor("git show: fatal")
}

func TestMergeCommit(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", "one\ntwo\nthree\n")
	uitest.Git(t, repo, "switch", "-q", "-c", "topic")
	uitest.Write(t, repo, "a.txt", "one\nTOPIC\nthree\n")
	uitest.Git(t, repo, "commit", "-q", "-am", "topic")
	uitest.Git(t, repo, "switch", "-q", "main")
	uitest.Write(t, repo, "a.txt", "one\nMAIN\nthree\n")
	uitest.Git(t, repo, "commit", "-q", "-am", "main")
	uitest.Git(t, repo, "merge", "-q", "-s", "ours", "--no-commit", "topic")
	uitest.Write(t, repo, "a.txt", "one\nBOTH\nthree\n")
	uitest.Git(t, repo, "commit", "-q", "-am", "merge")

	s := uitest.New(t, viewer.New(viewer.Request{Root: repo, Commit: "HEAD"}, viewer.Options{}), 80, 40)
	s.WaitFor("@@@ -1,3 -1,3 +1,3 @@@", "1 1    one", "2    - MAIN", "      -TOPIC", "  2  ++BOTH", "3 3    three")
}

// Lines of a hunk that look like headers are still lines of the hunk.
func TestTrickyDiff(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.sql", "-- old\nkeep\n\nindex 1\n")
	uitest.Write(t, repo, "a.sql", "++ new\nkeep\n\n@@ -1 +1 @@\ndiff --git a/x b/x\nindex 1\n")
	s := uitest.New(t, viewer.New(viewer.Request{Root: repo, Path: "a.sql", Diff: true}, viewer.Options{}), 80, 20)
	s.WaitFor("1    --- old", "  1  +++ new", "2 2   keep", "  4  +@@ -1 +1 @@", "  5  +diff --git a/x b/x", "4 6   index 1")
	wantStyled(t, s, red+"--- old", green+"+++ new", green+"+@@ -1 +1 @@")
}

func TestDiffOddCharacters(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", "one\r\n\tx\n")
	uitest.Write(t, repo, "a.txt", "two\r\n\tx\n\x1b[2Jz\n")
	s := open(t, viewer.Request{Root: repo, Path: "a.txt", Diff: true})
	s.WaitFor("-one\n", "+two\n", "2 2       x\n", "+\uFFFD[2Jz\n")
}

func TestLongDiffIsCut(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.txt", "one\n")
	uitest.Write(t, repo, "a.txt", strings.Repeat("0123456\n", 300_000))
	s := open(t, viewer.Request{Root: repo, Path: "a.txt", Diff: true})
	s.WaitFor("+0123456")
	s.Press("end")
	s.WaitFor("The rest is not shown, the diff is too long")
}

func TestSearch(t *testing.T) {
	t.Parallel()
	lines := strings.Split(numbered(100), "\n")
	lines[4], lines[49], lines[89] = "a needle", "Needle twice, needle", strings.Repeat("-", 200)+"needle"
	s := open(t, viewer.Request{Root: folder(t, "a.txt", strings.Join(lines, "\n")), Path: "a.txt"})
	s.WaitFor("line 1")
	s.Press("pgdown", "ctrl+f")
	s.WaitFor("Find:")
	s.Type("needle")
	wantText(t, s, "Find: needle", "2/4", "50  Needle twice")
	wantStyled(t, s, "\x1b[1;7;33mNeedle", "\x1b[4;33mneedle")
	s.Press("enter")
	wantText(t, s, "3/4")
	s.Press("enter")
	wantText(t, s, "4/4", "‹", "-needle\n")
	s.Press("enter")
	wantText(t, s, "1/4", "5  a needle")
	s.Press("up")
	wantText(t, s, "4/4")
	s.Press("down")
	wantText(t, s, "1/4")

	for range len("needle") {
		s.Press("backspace")
	}
	wantNoText(t, s, "/4")
	s.Type("Needle")
	wantText(t, s, "1/1", "50  Needle twice")
	s.Type("s")
	wantText(t, s, "no matches")
	s.Press("enter", "up")

	s.Press("esc")
	wantNoText(t, s, "Find:")
	if strings.Contains(s.Styled(), "33m") {
		t.Errorf("still highlighted: %q", s.Styled())
	}
	s.Press("esc")
	s.WaitQuit()
}

func TestSearchPaste(t *testing.T) {
	t.Parallel()
	s := open(t, viewer.Request{Root: folder(t, "a.txt", numbered(100)), Path: "a.txt"})
	s.WaitFor("line 1")
	s.Send(tea.PasteMsg{Content: "line 70"})
	wantNoText(t, s, "line 70")
	s.Press("ctrl+f")
	s.Send(tea.PasteMsg{Content: "line 70\nline 71"})
	wantText(t, s, "Find: line 70", "1/1", "70  line 70")
}

func TestPlainTextDoesNothing(t *testing.T) {
	t.Parallel()
	s := open(t, viewer.Request{Root: folder(t, "a.txt", numbered(100)), Path: "a.txt"})
	s.WaitFor("line 1")
	before := s.Styled()
	s.Type("qhefdgjk G/?:q!й 0$")
	if s.Styled() != before {
		t.Errorf("typing changed the screen:\n%s", s.Text())
	}
}

func TestHelpAndClosing(t *testing.T) {
	t.Parallel()
	r := viewer.Request{Root: folder(t, "a.txt", "one\n"), Path: "a.txt"}
	s := open(t, r)
	s.WaitFor("one")
	s.Press("ctrl+/")
	wantText(t, s, "pgup pgdown", "ctrl+f")
	s.Click(1, 11)
	wantText(t, s, "1  one")
	row := strings.Split(s.Text(), "\n")[11]
	s.Click(strings.Index(row, "ctrl+/"), 11)
	wantText(t, s, "pgup pgdown", "ctrl+f")
	s.Press("esc")
	wantText(t, s, "1  one")
	s.Click(strings.Index(row, "esc close"), 11)
	wantText(t, s, "1  one")
	s.Press("ctrl+e")
	wantText(t, s, "No editor is set")
	s.Press("esc")
	s.WaitQuit()

	s = open(t, r)
	s.Press("ctrl+/", "ctrl+c")
	s.WaitQuit()
}

func TestReload(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "a.go", numbered(100))
	s := open(t, viewer.Request{Root: repo, Path: "a.go"})
	s.WaitFor("line 1")
	s.Press("pgdown", "pgdown")
	uitest.Write(t, repo, "a.go", strings.Replace(numbered(100), "line 20\n", "changed\n", 1))
	s.WaitFor("20  changed", "19  line 19")
	if got := s.Row("19  line 19"); got != 1 {
		t.Errorf("the place moved, line 19 is on row %d", got)
	}

	s.Press("tab")
	s.WaitFor("+changed")
	uitest.Git(t, repo, "commit", "-q", "-am", "change")
	s.WaitFor("No changes")
	s.Press("tab")

	if err := os.Remove(filepath.Join(repo, "a.go")); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("deleted file", "-line 1")
	uitest.Write(t, repo, "a.go", "back\n")
	s.WaitFor("1  back")
}

func TestBigFileGetsItsColorsLater(t *testing.T) {
	t.Parallel()
	dir := folder(t, "a.go", "package a\n"+strings.Repeat("var x = 1\n", 2_000))
	s := open(t, viewer.Request{Root: dir, Path: "a.go"})
	s.WaitFor("2001", "var x = 1")
	waitStyled(t, s, purple+"var")
	s.Press("end")
	wantStyled(t, s, purple+"var")
}

func TestAnySize(t *testing.T) {
	t.Parallel()
	repo := uitest.Repo(t, t.TempDir(), "日本.go", numbered(30))
	uitest.Write(t, repo, "日本.go", numbered(29)+strings.Repeat("日本語\t", 40)+"\n")
	s := open(t, viewer.Request{Root: repo, Path: "日本.go"})
	s.WaitFor("line 1")
	s.Press("tab")
	s.WaitFor("-line 30")
	for _, size := range [][2]int{{0, 0}, {1, 1}, {2, 2}, {1, 5}, {5, 1}, {3, 3}, {7, 4}, {12, 3}, {21, 9}, {200, 60}} {
		s.Send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, key := range []string{"right", "end", "left", "pgdown", "down", "tab", "home", "end", "right", "ctrl+/", "ctrl+/", "ctrl+f"} {
			s.Press(key)
			wantCells(t, s, size[0], size[1])
		}
		s.Type("日本")
		s.Press("enter")
		wantCells(t, s, size[0], size[1])
		s.Click(0, 0)
		s.Press("esc", "tab")
	}
}

func wantCells(t *testing.T, s *uitest.Screen, width, height int) {
	t.Helper()
	if height == 0 {
		if s.Styled() != "" {
			t.Errorf("no window shows %q", s.Styled())
		}
		return
	}
	rows := strings.Split(s.Styled(), "\n")
	if len(rows) != height {
		t.Errorf("%dx%d: %d rows", width, height, len(rows))
	}
	for i, row := range rows {
		if got := ansi.StringWidth(row); got != width {
			t.Errorf("%dx%d: row %d is %d cells wide: %q", width, height, i, got, row)
		}
	}
}

func TestShowsWhatIsAskedNext(t *testing.T) {
	dir := t.TempDir()
	uitest.Write(t, dir, "a.txt", "first\n")
	uitest.Write(t, dir, "b.txt", "second\n")
	asked := make(chan viewer.Request, 1)
	s := uitest.New(t, viewer.New(viewer.Request{Root: dir, Path: "a.txt"}, viewer.Options{
		Icons: ui.NewIcons("plain"),
		Next: func() (viewer.Request, bool) {
			select {
			case r := <-asked:
				return r, true
			default:
				return viewer.Request{}, false
			}
		},
	}), 80, 12)
	s.WaitFor("a.txt", "first")
	s.Press("ctrl+f")
	s.Type("fir")
	asked <- viewer.Request{Root: dir, Path: "b.txt"}
	s.WaitFor("b.txt", "second", "ctrl+f find")
	s.WaitGone("first")
	asked <- viewer.Request{Root: dir, Path: "a.txt"}
	s.WaitFor("a.txt", "first")
}
