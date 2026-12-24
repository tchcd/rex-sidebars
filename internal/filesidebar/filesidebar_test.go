package filesidebar_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tchcd/rex-sidebars/internal/filesidebar"
	"github.com/tchcd/rex-sidebars/internal/sidebar/sidebartest"
	"github.com/tchcd/rex-sidebars/internal/ui"
	"github.com/tchcd/rex-sidebars/internal/uitest"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

const fakeRex = `
shift # --autostart=false
case "$1 $2" in
"block list")
	id=block:agent
	[ -f "$FAKE_DIR/closed" ] && id=block:other
	echo '{"blocks":[{"block_id":"'$id'","label":"shell","window_id":"window:1"}]}' ;;
"block call") echo '{"foreground":{},"ancestors":[]}' ;;
*) printf '%s\n' "$*" >> "$FAKE_DIR/calls"; echo '{"block_ids":["block:new"]}' ;;
esac
`

func start(t *testing.T, dir string) *uitest.Screen {
	t.Helper()
	return uitest.New(t, filesidebar.New(sidebartest.Env(t, ""), dir), 44, 20)
}

func startInRex(t *testing.T, dir string) (*uitest.Screen, string) {
	t.Helper()
	fake := uitest.FakeProgram(t, "rex", fakeRex)
	return uitest.New(t, filesidebar.New(sidebartest.Env(t, "block:agent"), dir), 44, 20), fake
}

func folder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "shop")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func age(t *testing.T, path string, d time.Duration) {
	t.Helper()
	when := time.Now().Add(-d)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
}

func line(t *testing.T, s *uitest.Screen, text string) string {
	t.Helper()
	row := s.Row(text)
	if row < 0 {
		t.Fatalf("no %q on the screen:\n%s", text, s.Text())
	}
	return strings.Split(s.Text(), "\n")[row]
}

func selectRow(t *testing.T, s *uitest.Screen, text string) {
	t.Helper()
	s.WaitFor(text)
	s.Press("home")
	for range 100 {
		if isSelected(s, text) {
			return
		}
		s.Press("down")
	}
	t.Fatalf("cannot select %q:\n%s", text, s.Text())
}

func isSelected(s *uitest.Screen, text string) bool {
	for _, l := range strings.Split(s.Styled(), "\n") {
		if strings.HasPrefix(l, "\x1b[7m") && strings.Contains(ansi.Strip(l), text) {
			return true
		}
	}
	return false
}

func waitColor(s *uitest.Screen, name string, style ui.Style) {
	s.Wait(name+" in color "+string(style), func() bool { return strings.Contains(s.Styled(), style.Render(name)) })
}

func waitCall(t *testing.T, s *uitest.Screen, fake, text string) string {
	t.Helper()
	var last string
	s.Wait("rex to be asked for "+text, func() bool {
		data, _ := os.ReadFile(filepath.Join(fake, "calls"))
		calls := strings.Split(strings.TrimSpace(string(data)), "\n")
		last = calls[len(calls)-1]
		return strings.Contains(last, text)
	})
	return last
}

func waitViewer(t *testing.T, s *uitest.Screen, fake, path string) viewer.Request {
	t.Helper()
	call := waitCall(t, s, fake, `"--path=`+path+`"`)
	_, data, _ := strings.Cut(call, "session.new_layer ")
	var layer struct {
		Layout struct {
			Block struct {
				Options struct{ Command []string }
			}
		}
	}
	if err := json.Unmarshal([]byte(data), &layer); err != nil {
		t.Fatalf("%v in %s", err, call)
	}
	command := layer.Layout.Block.Options.Command
	if len(command) < 5 || command[1] != "view" {
		t.Fatalf("command %q", command)
	}
	args := command[2:]
	for len(args) > 0 && !strings.HasPrefix(args[0], "--root=") {
		args = args[1:]
	}
	request, err := viewer.ParseRequest(args)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func TestTreeOrder(t *testing.T) {
	dir := uitest.Repo(t, folder(t), "b.go", "", "A.go", "", ".env", "", "zoo/x.go", "", "Api/x.go", "")
	s := start(t, dir)
	s.WaitFor("shop", "main", "b.go")
	var names []string
	for _, l := range strings.Split(s.Text(), "\n")[1:6] {
		names = append(names, strings.Trim(l, " ▸●"))
	}
	if got := strings.Join(names, " "); got != "Api zoo .env A.go b.go" {
		t.Errorf("order: %s", got)
	}
	if strings.Contains(s.Text(), ".git") {
		t.Error(".git is shown")
	}
}

func TestSeveralRepositories(t *testing.T) {
	dir := folder(t)
	api := uitest.Repo(t, filepath.Join(dir, "api"), "one.go", "1\n", "two.go", "2\n")
	web := uitest.Repo(t, filepath.Join(dir, "web"), "page.js", "1\n")
	uitest.Git(t, web, "switch", "-q", "-c", "feature/menu")
	uitest.Write(t, dir, "notes.txt", "")
	uitest.Write(t, api, "one.go", "changed\n")

	s := start(t, dir)
	s.WaitFor("▸ api  main", "▸ web  feature/menu", "notes.txt")
	s.Press("down")
	waitColor(s, "api", ui.Yellow)
	if strings.Contains(s.Styled(), ui.Yellow.Render("web")) {
		t.Error("a repository without changes looks changed")
	}
	s.Press("up", "right")
	s.WaitFor("▾ api", "│   one.go", "│   two.go")
	if got := line(t, s, "one.go"); !strings.Contains(got, "M") {
		t.Errorf("no letter: %q", got)
	}
	if got := line(t, s, "two.go"); strings.Contains(got, "M") {
		t.Errorf("a letter on an unchanged file: %q", got)
	}
	waitColor(s, "one.go", ui.Yellow)
	s.Press("left")
	s.WaitGone("one.go")
}

func TestManyRepositories(t *testing.T) {
	dir := folder(t)
	const count = 12
	for i := range count {
		repo := uitest.Repo(t, filepath.Join(dir, fmt.Sprintf("repo%02d", i)), "a.txt", "1\n")
		uitest.Write(t, repo, "a.txt", "2\n")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	fake := uitest.FakeProgram(t, "git", `
case "$*" in *" status "*)
	touch "$FAKE_DIR/run.$$"
	ls "$FAKE_DIR" | grep -c '^run\.' >> "$FAKE_DIR/running"
	sleep 0.1
	rm "$FAKE_DIR/run.$$" ;;
esac
exec '`+git+`' "$@"
`)
	s := start(t, dir)
	for i := 1; i < count; i++ {
		waitColor(s, fmt.Sprintf("repo%02d", i), ui.Yellow)
	}
	data, err := os.ReadFile(filepath.Join(fake, "running"))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range strings.Fields(string(data)) {
		if n, err := strconv.Atoi(field); err != nil || n > 4 {
			t.Errorf("%s git processes at the same time", field)
		}
	}
}

func TestNewRepositoryAppears(t *testing.T) {
	dir := folder(t)
	s := start(t, dir)
	s.WaitFor("empty")
	uitest.Repo(t, filepath.Join(dir, "api"), "a.go", "")
	s.Press("ctrl+r")
	s.WaitFor("▸ api  main")
}

func TestStatesReachIntoFolders(t *testing.T) {
	dir := uitest.Repo(t, folder(t), ".gitignore", "build/\n", "src/kept.go", "")
	uitest.Write(t, dir, "build/deep/out.bin", "")
	uitest.Write(t, dir, "fresh/inner/new.go", "")
	uitest.Write(t, dir, "src/extra.go", "")
	s := start(t, dir)

	selectRow(t, s, "fresh")
	s.Press("right")
	selectRow(t, s, "inner")
	s.Press("right")
	selectRow(t, s, "build")
	s.Press("right")
	selectRow(t, s, "deep")
	s.Press("right")
	selectRow(t, s, "src")
	s.Press("right")
	s.WaitFor("new.go", "out.bin", "kept.go")

	waitColor(s, "new.go", ui.Green)
	waitColor(s, "inner", ui.Green)
	waitColor(s, "out.bin", ui.Gray)
	for _, name := range []string{"fresh", "inner", "new.go", "extra.go"} {
		if got := line(t, s, name); !strings.Contains(got, "?") {
			t.Errorf("no letter: %q", got)
		}
	}
	for _, name := range []string{"src", "kept.go"} {
		if got := line(t, s, name); strings.Contains(got, "?") {
			t.Errorf("a letter on something git knows: %q", got)
		}
	}
	if got := line(t, s, "out.bin"); strings.Contains(got, "●") {
		t.Errorf("a dot on an ignored file: %q", got)
	}
}

func TestNestedRepositoryKeepsItsOwnState(t *testing.T) {
	dir := uitest.Repo(t, folder(t), "outer.go", "")
	uitest.Repo(t, filepath.Join(dir, "nested"), "inner.go", "")
	s := start(t, dir)
	selectRow(t, s, "nested  main")
	s.Press("right")
	s.WaitFor("inner.go")
	s.Press("ctrl+f")
	s.WaitFor("Find in nested:", "1 of 1")
	s.Press("esc")
	if got := line(t, s, "inner.go"); strings.Contains(got, "?") {
		t.Errorf("a committed file of the nested repository is untracked: %q", got)
	}
}

func TestDeletedFilesStayVisible(t *testing.T) {
	dir := uitest.Repo(t, folder(t), "gone.go", "1\n", "kept.go", "", "old/deep/last.go", "1\n")
	remove(t, filepath.Join(dir, "gone.go"))
	remove(t, filepath.Join(dir, "old"))
	s, fake := startInRex(t, dir)
	selectRow(t, s, "old")
	s.Press("right")
	selectRow(t, s, "deep")
	s.Press("right")
	s.WaitFor("last.go")
	waitColor(s, "gone.go", ui.Red)

	selectRow(t, s, "gone.go")
	s.Press("ctrl+e")
	s.WaitFor("This file is deleted")
	s.Press("enter")
	if got := waitViewer(t, s, fake, "gone.go"); !got.Diff {
		t.Errorf("a deleted file opens as %+v", got)
	}
}

func TestRecentDotGoesAway(t *testing.T) {
	dir := folder(t)
	uitest.Write(t, dir, "sub/new.txt", "")
	uitest.Write(t, dir, "old.txt", "")
	uitest.Write(t, dir, "soon.txt", "")
	age(t, filepath.Join(dir, "old.txt"), time.Hour)
	age(t, filepath.Join(dir, "soon.txt"), 5*time.Minute-4*time.Second)
	s := start(t, dir)
	s.WaitFor("sub", "old.txt", "soon.txt")
	if got := line(t, s, "soon.txt"); !strings.HasSuffix(got, "●") {
		t.Errorf("no dot: %q", got)
	}
	for _, name := range []string{"old.txt", "sub"} {
		if got := line(t, s, name); strings.Contains(got, "●") {
			t.Errorf("a dot: %q", got)
		}
	}
	s.WaitGone("●")
}

func TestUpdatesKeepThePlace(t *testing.T) {
	dir := uitest.Repo(t, folder(t), "m.txt", "1\n", "sub/x.txt", "", "z.txt", "")
	s := start(t, dir)
	selectRow(t, s, "sub")
	s.Press("right")
	selectRow(t, s, "m.txt")

	uitest.Write(t, dir, "a.txt", "")
	uitest.Write(t, dir, "sub/y.txt", "")
	uitest.Write(t, dir, "m.txt", "2\n")
	s.WaitFor("a.txt", "y.txt")
	s.Wait("m.txt to be changed", func() bool { return strings.Contains(line(t, s, "m.txt"), "M") })
	if !isSelected(s, "m.txt") {
		t.Errorf("the selection moved:\n%s", s.Text())
	}

	remove(t, filepath.Join(dir, "a.txt"))
	s.Press("ctrl+r")
	s.WaitGone("a.txt")
	if !isSelected(s, "m.txt") || s.Row("y.txt") < 0 {
		t.Errorf("the selection moved or a folder closed:\n%s", s.Text())
	}

	uitest.Git(t, dir, "add", ".")
	uitest.Git(t, dir, "commit", "-q", "-m", "second")
	remove(t, filepath.Join(dir, "z.txt"))
	uitest.Git(t, dir, "commit", "-q", "-am", "third")
	s.Press("ctrl+r")
	s.WaitGone("z.txt")
}

func TestScrolledTreeStaysPut(t *testing.T) {
	dir := folder(t)
	for i := range 60 {
		uitest.Write(t, dir, fmt.Sprintf("file%02d", i), "")
	}
	s := start(t, dir)
	s.WaitFor("file00")
	s.Press("end")
	s.Press("up", "up", "up")
	row := s.Row("file56")
	for i := range 5 {
		uitest.Write(t, dir, fmt.Sprintf("early%d", i), "")
	}
	s.Press("ctrl+r")
	uitest.Write(t, dir, "file56x", "")
	s.WaitFor("file56x")
	if got := s.Row("file56"); got != row || !isSelected(s, "file56") {
		t.Errorf("file56 went from line %d to %d:\n%s", row, got, s.Text())
	}
}

func TestFind(t *testing.T) {
	dir := uitest.Repo(t, folder(t),
		"internal/refund/policy.go", "", "internal/refund/policy_test.go", "",
		"policy/readme.md", "", "p/o/l/icy.txt", "", "main.go", "")
	s := start(t, dir)
	s.WaitFor("main.go")
	s.Press("ctrl+f")
	s.WaitFor("Find in shop:", "5 of 5")
	s.Type("POLICY")
	s.WaitFor("4 of 5")
	if first, second := s.Row("policy.go"), s.Row("policy_test.go"); first != 2 || second != 3 {
		t.Errorf("files named like the query are not first:\n%s", s.Text())
	}
	s.Type("zz")
	s.WaitFor("No file matches")
	s.Press("backspace", "backspace", "down", "up", "enter")
	s.WaitFor("▾ internal", "│ ▾ refund", "│ │   policy.go")
	s.Wait("policy.go to be selected", func() bool { return isSelected(s, "policy.go") })

	s.Press("ctrl+f")
	s.WaitFor("5 of 5")
	s.Type("main")
	s.Press("esc")
	if !isSelected(s, "policy.go") || strings.Contains(s.Text(), "Find") {
		t.Errorf("esc did not go back:\n%s", s.Text())
	}
}

func TestFindRanking(t *testing.T) {
	dir := uitest.Repo(t, folder(t),
		"userService.go", "", "abuses.go", "", "us/x.go", "", "u/s/deep/file.go", "", "docs/us.go", "")
	s := start(t, dir)
	s.WaitFor("abuses.go")
	s.Press("ctrl+f")
	s.WaitFor("5 of 5")
	s.Type("us")
	s.WaitFor("5 of 5")
	want := []string{"us.go", "userService.go", "abuses.go", "x.go", "file.go"}
	for i, name := range want {
		if got := strings.Split(s.Text(), "\n")[2+i]; !strings.HasPrefix(got, name) {
			t.Errorf("match %d is %q, want %s", i, got, name)
		}
	}
}

func TestFindOutsideRepositories(t *testing.T) {
	dir := folder(t)
	uitest.Write(t, dir, "a/b/deep name.txt", "")
	s := start(t, dir)
	s.WaitFor("▸ a")
	s.Press("ctrl+f")
	s.WaitFor("1 of 1")
	s.Type("deep n")
	s.Press("enter")
	s.Wait("the file to be selected", func() bool { return isSelected(s, "deep name.txt") })
}

func TestPlainTextDoesNothing(t *testing.T) {
	dir := uitest.Repo(t, folder(t), "a.go", "", "sub/b.go", "")
	s, fake := startInRex(t, dir)
	s.WaitFor("a.go", "main")
	before := s.Styled()
	s.Send(tea.FocusMsg{})
	focused := s.Styled()
	if before == focused {
		t.Error("the selected row looks the same with the focus")
	}
	s.Type(" abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/?:!")
	s.Send(tea.PasteMsg{Content: "git push"})
	if got := s.Styled(); got != focused {
		t.Errorf("typing changed the screen:\n%s", s.Text())
	}
	s.Send(tea.BlurMsg{})
	if got := s.Styled(); got != before {
		t.Error("the selected row keeps the focus")
	}
	uitest.Write(t, dir, "later.go", "")
	s.Press("ctrl+r")
	s.WaitFor("later.go")
	if _, err := os.Stat(filepath.Join(fake, "calls")); err == nil {
		t.Error("typing ran something")
	}
}

func TestViewerRequests(t *testing.T) {
	dir := folder(t)
	api := uitest.Repo(t, filepath.Join(dir, "api"), "changed.go", "1\n", "old.go", "a\nb\nc\nd\n", "same.go", "1\n")
	uitest.Write(t, api, "changed.go", "2\n")
	uitest.Write(t, api, "fresh/new.go", "")
	uitest.Git(t, api, "mv", "old.go", "renamed.go")
	uitest.Write(t, dir, "notes.txt", "")

	s, fake := startInRex(t, dir)
	selectRow(t, s, "api")
	s.Press("right")
	selectRow(t, s, "fresh")
	s.Press("enter")
	s.WaitFor("new.go")
	s.Wait("the states", func() bool { return strings.Contains(line(t, s, "renamed.go"), "R") })

	for _, tt := range []struct {
		name, key string
		want      viewer.Request
	}{
		{"same.go", "enter", viewer.Request{Root: api, Path: "same.go"}},
		{"changed.go", "ctrl+d", viewer.Request{Root: api, Path: "changed.go", Diff: true}},
		{"new.go", "ctrl+d", viewer.Request{Root: api, Path: "fresh/new.go", Untracked: true, Diff: true}},
		{"renamed.go", "ctrl+d", viewer.Request{Root: api, Path: "renamed.go", OldPath: "old.go", Diff: true}},
		{"notes.txt", "enter", viewer.Request{Root: dir, Path: "notes.txt"}},
	} {
		selectRow(t, s, tt.name)
		s.Press(tt.key)
		if got := waitViewer(t, s, fake, tt.want.Path); got != tt.want {
			t.Errorf("%s on %s asks for %+v, want %+v", tt.key, tt.name, got, tt.want)
		}
	}

	for name, notice := range map[string]string{
		"same.go": "No changes in this file", "notes.txt": "Not in a repository", "fresh": "Select a file",
	} {
		selectRow(t, s, name)
		s.Press("ctrl+d")
		s.WaitFor(notice)
	}
}

func TestKeysReachTheOtherPanes(t *testing.T) {
	dir := uitest.Repo(t, folder(t), "a file.go", "")
	s, fake := startInRex(t, dir)
	selectRow(t, s, "a file.go")
	s.Press("ctrl+a")
	waitCall(t, s, fake, `-- @"`+dir+`/a file.go"`)
	s.WaitFor("not sent")
	s.Press("ctrl+e")
	waitCall(t, s, fake, `"edit","--","ed","`+dir+`/a file.go"]`)
	s.Press("ctrl+g")
	s.WaitFor("Open the repo sidebar first")
	s.WaitFor("ctrl+/ keys")
}

func TestMouse(t *testing.T) {
	dir := folder(t)
	for i := range 40 {
		uitest.Write(t, dir, fmt.Sprintf("file%02d", i), "")
	}
	uitest.Write(t, dir, "sub/inner", "")
	s, fake := startInRex(t, dir)
	s.Send(tea.FocusMsg{})
	s.WaitFor("sub", "file00")
	s.Click(0, s.Row("sub"))
	s.WaitFor("▾ sub", "inner")
	s.Click(0, s.Row("sub"))
	s.WaitGone("inner")

	s.Click(3, s.Row("file03"))
	if !isSelected(s, "file03") {
		t.Errorf("a click does not select:\n%s", s.Text())
	}
	s.Click(3, s.Row("file03"))
	waitViewer(t, s, fake, "file03")

	s.Send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if s.Row("sub") >= 0 || s.Row("file03") != 2 {
		t.Errorf("the wheel does not scroll:\n%s", s.Text())
	}
	for range 100 {
		s.Send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	}
	s.WaitFor("file39")
	s.Click(0, 0)
	s.Click(0, 19)
	s.Click(0, 500)
}

func TestParentWithLeft(t *testing.T) {
	dir := folder(t)
	uitest.Write(t, dir, "outer/middle/c.txt", "")
	s := start(t, dir)
	selectRow(t, s, "outer")
	s.Press("right")
	selectRow(t, s, "middle")
	s.Press("right")
	selectRow(t, s, "c.txt")
	s.Press("left")
	if !isSelected(s, "▾ middle") {
		t.Errorf("left on a file does not go to its folder:\n%s", s.Text())
	}
	s.Press("left", "left")
	if !isSelected(s, "▾ outer") {
		t.Errorf("left on a closed folder does not go to its parent:\n%s", s.Text())
	}
}

func TestLinksToFoldersDoNotOpen(t *testing.T) {
	dir := folder(t)
	uitest.Write(t, dir, "real/file.txt", "")
	if err := os.Symlink(dir, filepath.Join(dir, "real", "loop")); err != nil {
		t.Fatal(err)
	}
	s := start(t, dir)
	selectRow(t, s, "real")
	s.Press("right")
	selectRow(t, s, "loop")
	s.Press("right")
	if got := line(t, s, "loop"); strings.ContainsAny(got, "▸▾") {
		t.Errorf("a link can be opened: %q", got)
	}
}

func TestHelp(t *testing.T) {
	s := start(t, folder(t))
	s.WaitFor("empty")
	s.Press("ctrl+/")
	s.WaitFor("find a file", "type its path", "esc back")
	s.Press("ctrl+/")
	s.WaitFor("empty")
	s.Press("ctrl+h", "ctrl+q") // easily mistaken for Command, which hides and quits Rex
	s.WaitFor("empty")
	s.WaitGone("find a file")
}

func TestQuit(t *testing.T) {
	s := start(t, folder(t))
	s.Press("ctrl+c")
	s.WaitQuit()
}

func TestQuitsWithTheAnchorPane(t *testing.T) {
	s, fake := startInRex(t, folder(t))
	s.WaitFor("empty")
	uitest.Write(t, fake, "closed", "")
	s.WaitQuit()
}

func TestOddNames(t *testing.T) {
	dir := folder(t)
	uitest.Write(t, dir, "bad\x1b[31mname\n.txt", "")
	s := start(t, dir)
	s.WaitFor("name\uFFFD.txt")
	if strings.Contains(s.Styled(), "\x1b[31mname") {
		t.Error("a file name styles the screen")
	}
}

func TestEverySizeIsFilledExactly(t *testing.T) {
	dir := uitest.Repo(t, folder(t), "a very long file name indeed.go", "", "sub/日本語のファイル名.txt", "")
	s := start(t, dir)
	selectRow(t, s, "sub")
	s.Press("right")
	s.WaitFor("日本語")
	check := func(what string) {
		t.Helper()
		for _, size := range [][2]int{{0, 0}, {1, 1}, {1, 9}, {2, 2}, {9, 1}, {5, 3}, {17, 4}, {80, 30}} {
			width, height := size[0], size[1]
			s.Send(tea.WindowSizeMsg{Width: width, Height: height})
			s.Press("down", "up", "pgdown", "home")
			s.Click(0, height-1)
			s.Send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			lines := strings.Split(s.Styled(), "\n")
			if len(lines) != max(1, height) {
				t.Errorf("%s at %dx%d has %d lines", what, width, height, len(lines))
			}
			for _, l := range lines {
				if ui.Width(l) != width {
					t.Errorf("%s at %dx%d has a line of %d cells: %q", what, width, height, ui.Width(l), l)
				}
			}
		}
	}
	check("the tree")
	s.Press("ctrl+/")
	check("the help")
	s.Press("esc", "ctrl+f")
	s.WaitFor("2 of 2")
	check("the empty find field")
	s.Type("日本")
	check("the find field")
}

func TestBigFolderIsFast(t *testing.T) {
	dir := uitest.Repo(t, folder(t))
	for i := range 5000 {
		uitest.Write(t, dir, fmt.Sprintf("big/file%04d.txt", i), "")
	}
	s := start(t, dir)
	selectRow(t, s, "big")
	s.Press("right")
	s.WaitFor("file0000.txt")
	began := time.Now()
	for range 200 {
		s.Press("pgdown")
		_ = s.Styled()
	}
	s.Press("ctrl+f")
	s.WaitFor("5000 of 5000")
	s.Type("file4999")
	s.WaitFor("1 of 5000")
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("moving about took %v", took)
	}
}

func TestIgnoredFilesInANewFolder(t *testing.T) {
	dir := uitest.Repo(t, folder(t), ".gitignore", "*.tmp\n")
	uitest.Write(t, dir, "fresh/a.txt", "")
	uitest.Write(t, dir, "fresh/b.tmp", "")
	s := start(t, dir)
	selectRow(t, s, "fresh")
	s.Press("right")
	s.WaitFor("a.txt", "b.tmp")
	waitColor(s, "b.tmp", ui.Gray)
}
