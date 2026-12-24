package reposidebar_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/reposidebar"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
	"github.com/tchcd/rex-sidebars/internal/sidebar/sidebartest"
	"github.com/tchcd/rex-sidebars/internal/ui"
	"github.com/tchcd/rex-sidebars/internal/uitest"
)

const (
	anchor = "block:agent"
	origin = "https://gitlab.example.com/team/api.git"
)

type world struct {
	t         *testing.T
	env       sidebar.Env
	rex, glab string
}

// Leaves only these on PATH, so that no test can reach the real tools.
func newWorld(t *testing.T) world {
	t.Helper()
	bin := t.TempDir()
	for _, name := range []string{"git", "cat"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	w := world{t: t}
	w.rex = uitest.FakeProgram(t, "rex", `
echo "$@" >> "$FAKE_DIR/calls"
[ -f "$FAKE_DIR/closed" ] && { echo '{"blocks":[]}'; exit 0; }
case "$2 $3" in
"block list") echo '{"blocks":[{"block_id":"block:agent","window_id":"window:1"}]}' ;;
"block call")
	case "$*" in
	*" format "*) [ -f "$FAKE_DIR/screen" ] && cat "$FAKE_DIR/screen" || echo '{"content":""}' ;;
	*) echo '{"foreground":{"cwd":"/elsewhere"}}' ;;
	esac ;;
"api call") echo '{"block_ids":["block:new"]}' ;;
esac
`)
	w.glab = uitest.FakeProgram(t, "glab", `
echo "$@" >> "$FAKE_DIR/calls"
[ -f "$FAKE_DIR/error" ] && { cat "$FAKE_DIR/error" >&2; exit 1; }
case "$1 $2" in
"mr list") cat "$FAKE_DIR/list" ;;
"mr view") [ -f "$FAKE_DIR/view$3" ] && cat "$FAKE_DIR/view$3" || echo '{"head_pipeline":{"id":5,"project_id":7}}' ;;
"api "*) cat "$FAKE_DIR/jobs" ;;
esac
`)
	t.Cleanup(func() {
		// Commands may still be running. Start no more, and let these end, so
		// they do not write to a folder that is being removed.
		os.Remove(filepath.Join(w.rex, "rex"))   //nolint:errcheck // removed with its folder anyway
		os.Remove(filepath.Join(w.glab, "glab")) //nolint:errcheck // the same
		time.Sleep(50 * time.Millisecond)
	})
	w.answer("list", "[]")
	w.answer("jobs", "[]")
	w.env = sidebartest.Env(t, anchor)
	return w
}

func (w world) answer(name, content string) { uitest.Write(w.t, w.glab, name, content) }

func (w world) request(state, target string) {
	w.answer("list", fmt.Sprintf(`[{"iid":42,"title":"Add refunds","state":%q,"web_url":"https://gitlab.example.com/team/api/-/merge_requests/42",
		"user_notes_count":3,"target_branch":%q,"source_project_id":7,"target_project_id":7}]`, state, target))
}

func calls(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func branchRepo(t *testing.T, dir string) string {
	t.Helper()
	root := uitest.Repo(t, dir, "kept.txt", "one\ntwo\n", "gone.txt", "x\n")
	uitest.Git(t, root, "remote", "add", "origin", origin)
	uitest.Git(t, root, "update-ref", "refs/remotes/origin/main", "HEAD")
	uitest.Git(t, root, "switch", "-q", "-c", "feature/refunds")
	commit(t, root, "internal/refund/policy.go", "package refund\n", "Add policy")
	uitest.Git(t, root, "switch", "-q", "-c", "elsewhere")
	commit(t, root, "theirs.txt", "t\n", "Theirs")
	uitest.Git(t, root, "update-ref", "refs/remotes/origin/feature/refunds", "HEAD")
	uitest.Git(t, root, "switch", "-q", "feature/refunds")
	uitest.Git(t, root, "config", "branch.feature/refunds.remote", "origin")
	uitest.Git(t, root, "config", "branch.feature/refunds.merge", "refs/heads/feature/refunds")
	commit(t, root, "internal/refund/limit.go", "package refund\n\nconst limit = 5\n", "Add limit")
	return root
}

func commit(t *testing.T, root, file, content, subject string) {
	t.Helper()
	uitest.Write(t, root, file, content)
	uitest.Git(t, root, "add", ".")
	uitest.Git(t, root, "commit", "-q", "-m", subject)
}

func open(t *testing.T, w world, dir string) *uitest.Screen {
	t.Helper()
	return uitest.New(t, reposidebar.New(w.env, dir), 44, 40)
}

func rowOf(s *uitest.Screen, text string) string {
	row := s.Row(text)
	if row < 0 {
		return ""
	}
	return strings.Split(s.Text(), "\n")[row]
}

func TestBranchAgainstUpstream(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, filepath.Join(t.TempDir(), "api"))
	s := open(t, w, root)
	s.WaitFor("api", "feature/refunds", "↑1 ↓1 · never fetched", "Commits 2")
	if row := rowOf(s, "Add limit"); !strings.HasPrefix(row, " ↑ ") {
		t.Errorf("the unpushed commit is not marked: %q", row)
	}
	if row := rowOf(s, "Add policy"); row == "" || strings.Contains(row, "↑") {
		t.Errorf("the pushed commit is marked or missing: %q", row)
	}

	uitest.Write(t, root, ".git/FETCH_HEAD", "")
	s.Press("ctrl+r")
	s.WaitFor("fetched just now")
}

func TestBranchWithoutUpstream(t *testing.T) {
	w := newWorld(t)
	root := uitest.Repo(t, t.TempDir())
	uitest.Git(t, root, "switch", "-q", "-c", "topic")
	commit(t, root, "a.txt", "a\n", "Local only")
	s := open(t, w, root)
	s.WaitFor("no upstream · never fetched", "No remote called origin")
	if row := rowOf(s, "Local only"); !strings.HasPrefix(row, " ↑ ") {
		t.Errorf("a commit that was never pushed is not marked: %q", row)
	}
}

func TestScopes(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	s := open(t, w, root)
	s.WaitFor("2 files  +4  vs origin/main", "limit.go", "policy.go")

	uitest.Write(t, root, "kept.txt", "one\n2\n3\n")
	uitest.Write(t, root, "drafts/a.txt", "a\n")
	s.Press("ctrl+r")
	s.WaitFor("2 files  +3 −1", "M kept.txt", "? drafts/a.txt")
	if row := rowOf(s, "kept.txt"); !strings.HasSuffix(row, "+2 −1") {
		t.Errorf("no line counts at the right: %q", row)
	}

	s.Press("tab")
	s.WaitFor("vs origin/main", "A internal/refund/limit.go")
	uitest.Write(t, root, "more.txt", "m\n")
	s.Press("ctrl+r")
	s.WaitFor("vs origin/main")
	s.Press("tab")
	s.WaitFor("more.txt")

	y := s.Row("Changes")
	x := strings.Index(rowOf(s, "Changes"), "uncommitted")
	s.Click(x+len("uncommitted")+4, y)
	s.WaitFor("vs origin/main")
	s.Click(x, y)
	s.WaitFor("more.txt")

	uitest.Git(t, root, "stash", "-q", "-u")
	s.Press("ctrl+r")
	s.WaitFor("No changes")
}

func TestBaseBranch(t *testing.T) {
	w := newWorld(t)
	root := uitest.Repo(t, t.TempDir())
	uitest.Git(t, root, "remote", "add", "origin", origin)
	for i := range 12 {
		uitest.Git(t, root, "commit", "-q", "--allow-empty", "-m", fmt.Sprintf("Step %02d", i))
	}
	s := open(t, w, root)
	s.WaitFor("main", "No changes", "Latest commits", "Step 11", "Step 02")
	if strings.Contains(s.Text(), "Step 01") {
		t.Error("more than ten commits of the base branch")
	}
	if strings.Contains(s.Text(), "│") {
		t.Error("the base branch offers a comparison with itself")
	}
	s.Press("tab", "ctrl+r")
	s.WaitFor("No changes")
	if got := calls(t, w.glab); got != "" {
		t.Errorf("a request was looked up for the base branch: %s", got)
	}
}

func TestDetachedAndUnborn(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	uitest.Git(t, root, "switch", "-q", "--detach")
	s := open(t, w, root)
	s.WaitFor("detached", "no upstream", "Add limit")
	if got := calls(t, w.glab); got != "" {
		t.Errorf("a request was looked up for a detached HEAD: %s", got)
	}

	empty := t.TempDir()
	uitest.Git(t, empty, "init", "-q", "-b", "main")
	uitest.Write(t, empty, "a.txt", "a\n")
	open(t, w, empty).WaitFor("main", "? a.txt", "No commits yet")
}

func TestChangeRequest(t *testing.T) {
	w := newWorld(t)
	w.request("opened", "main")
	w.answer("jobs", `[{"name":"build","status":"success"},{"name":"unit","status":"success"},
		{"name":"lint","status":"failed"},{"name":"deploy","status":"running"}]`)
	root := branchRepo(t, t.TempDir())
	s := open(t, w, root)
	s.WaitFor("MR !42  Open", "Add refunds", "into main", "✓ 2  ✗ 1  ● 1   3 comments", "   ✗ lint")

	w.answer("error", "dial tcp: no such host")
	s.Press("ctrl+r")
	s.WaitFor("MR !42  Open", "✗ lint", "No answer, this is 1m old")

	if err := os.Remove(filepath.Join(w.glab, "error")); err != nil {
		t.Fatal(err)
	}
	w.request("merged", "main")
	commit(t, root, "b.txt", "b\n", "One more")
	s.WaitFor("MR !42  Merged", "One more")

	w.answer("list", "[]")
	uitest.Git(t, root, "switch", "-q", "-c", "other")
	s.WaitFor("No MR for this branch")
	if strings.Contains(s.Text(), "!42") {
		t.Error("the request of the last branch is still there")
	}
}

func TestTargetOfTheRequestIsTheBase(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	uitest.Git(t, root, "update-ref", "refs/remotes/origin/develop", "HEAD~1")
	w.request("opened", "develop")
	s := open(t, w, root)
	s.WaitFor("1 file  +3  vs origin/develop", "Commits 1")

	w.request("closed", "develop")
	s.Press("ctrl+r")
	s.WaitFor("MR !42  Closed", "2 files  +4  vs origin/main")

	w.request("opened", "never-fetched")
	s.Press("ctrl+r")
	s.WaitFor("into never-fetched", "vs origin/main")
}

func TestRequestProblems(t *testing.T) {
	tests := []struct{ name, origin, error, want string }{
		{"none", origin, "", "No MR for this branch"},
		{"no login", origin, "Please use glab auth login", "Log in with: glab auth login"},
		{"no network", origin, "dial tcp: no such host", "No answer from GitLab"},
		{"other", origin, "404 Project Not Found", "glab: 404 Project Not Found"},
		{"not installed", "https://github.com/team/api", "", "Install gh to see the PR"},
		{"on disk", "/srv/git/api.git", "", "Not on GitHub or GitLab"},
		{"unknown host", "https://git.example.com/team/api", "not here", "No gh or glab login for git.example.com"},
	}
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.error != "" {
				w.answer("error", tt.error)
				defer os.Remove(filepath.Join(w.glab, "error")) //nolint:errcheck // the next case shows it
			}
			uitest.Git(t, root, "remote", "set-url", "origin", tt.origin)
			s := open(t, w, root)
			s.WaitFor(tt.want, "limit.go", "Add limit")
			s.Press("ctrl+o")
			s.WaitFor("No change request to open")
		})
	}
	t.Run("neither tool", func(t *testing.T) {
		if err := os.Remove(filepath.Join(w.glab, "glab")); err != nil {
			t.Fatal(err)
		}
		uitest.Git(t, root, "remote", "set-url", "origin", "https://git.example.com/team/api")
		open(t, w, root).WaitFor("Install gh or glab to see it")
	})
}

func TestViewerRequests(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	uitest.Git(t, root, "mv", "kept.txt", "moved.txt")
	uitest.Write(t, root, "new.txt", "n\n")
	uitest.Repo(t, filepath.Join(root, "drafts"), "a.txt", "a\n")
	s := open(t, w, root)
	s.WaitFor("R moved.txt", "? drafts/", "? new.txt")

	opens := func(want ...string) {
		t.Helper()
		before := strings.Count(calls(t, w.rex), "session.new_layer")
		s.Press("enter")
		s.Wait("the viewer to open", func() bool {
			return strings.Count(calls(t, w.rex), "session.new_layer") > before
		})
		all := strings.Split(strings.TrimSpace(calls(t, w.rex)), "\n")
		for _, text := range append(want, `"--root=`+root+`"`) {
			if last := all[len(all)-1]; !strings.Contains(last, text) {
				t.Errorf("no %s in: %s", text, last)
			}
		}
	}
	s.Press("home")
	opens(`"--path=moved.txt"`, `"--old-path=kept.txt"`, `"--diff"`)
	s.Press("down", "enter")
	s.WaitFor("a repository of its own")
	s.Press("down")
	opens(`"--path=new.txt"`, `"--untracked"`, `"--diff"`)
	s.Press("tab", "home")
	opens(`"--path=internal/refund/limit.go"`, `"--base=refs/remotes/origin/main"`, `"--diff"`)
	s.Press("end")
	opens(`"--commit=`)

	before := calls(t, w.rex)
	s.Click(5, s.Row("policy.go"))
	if calls(t, w.rex) != before {
		t.Error("one click opened the viewer")
	}
	s.Click(5, s.Row("policy.go"))
	s.Wait("the viewer to open", func() bool {
		return strings.Contains(calls(t, w.rex), `"--path=internal/refund/policy.go"`)
	})
}

func TestEditorAndPath(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	uitest.Write(t, root, "kept.txt", "changed\n")
	s := open(t, w, root)
	s.WaitFor("D gone.txt", "M kept.txt")
	s.Press("home", "ctrl+e")
	s.WaitFor("This file is deleted")
	s.Press("down", "ctrl+e")
	s.Wait("the editor to open", func() bool {
		return strings.Contains(calls(t, w.rex), `"edit","--","ed","`+filepath.Join(root, "kept.txt")+`"]`)
	})
	s.Press("ctrl+a")
	s.WaitFor("Typed the path, not sent")
	if !strings.Contains(calls(t, w.rex), "@"+filepath.Join(root, "kept.txt")+" ") {
		t.Errorf("the path was not typed:\n%s", calls(t, w.rex))
	}
	s.Press("end", "ctrl+a")
	s.WaitFor("Select a file first")
}

func TestSwitchRepository(t *testing.T) {
	w := newWorld(t)
	folder := t.TempDir()
	branchRepo(t, filepath.Join(folder, "api"))
	web := uitest.Repo(t, filepath.Join(folder, "web"))
	commit(t, web, "page.html", "<p>\n", "Add page")
	s := open(t, w, filepath.Join(folder, "api"))
	s.WaitFor("limit.go")

	s.Press("ctrl+s")
	s.WaitFor("Repositories", "web", "● api", "feature/refunds")
	if s.Row("web") > s.Row("● api") {
		t.Error("the latest used repository is not first")
	}
	s.Press("esc")
	s.WaitFor("limit.go")

	s.Press("ctrl+s")
	s.WaitFor("web")
	s.Press("up", "enter")
	s.WaitFor("web", "Add page")
	s.WaitGone("limit.go")

	s.Click(40, 0)
	s.WaitFor("● web")
	y := s.Row("api")
	s.Click(3, y)
	s.Click(3, y)
	s.WaitFor("limit.go")
}

func TestFilesSidebarAsksForARepository(t *testing.T) {
	w := newWorld(t)
	folder := t.TempDir()
	api := branchRepo(t, filepath.Join(folder, "api"))
	web := uitest.Repo(t, filepath.Join(folder, "web"))
	commit(t, web, "page.html", "<p>\n", "Add page")

	w.env.ShowRepo(web)()
	s := open(t, w, api)
	s.WaitFor("limit.go")
	s.Press("ctrl+o")
	s.WaitFor("No change request to open")
	uitest.Write(t, api, "tick.txt", "x\n")
	s.WaitFor("tick.txt")
	if strings.Contains(s.Text(), "Add page") {
		t.Fatal("an old request was followed")
	}

	w.env.ShowRepo(web)()
	s.WaitFor("Add page")

	s.Press("ctrl+s")
	s.WaitFor("● web")
	s.Press(map[bool]string{true: "down", false: "up"}[s.Row("web") < s.Row("api")], "enter")
	s.WaitFor("tick.txt")
	uitest.Write(t, api, "tock.txt", "x\n")
	s.WaitFor("tock.txt")
	s.WaitFor("ctrl+/ keys")
}

func TestPlainTextDoesNothing(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	uitest.Write(t, root, "kept.txt", "changed\n")
	s := open(t, w, root)
	s.WaitFor("M kept.txt", "No MR for this branch")
	s.Press("home")
	before, asked := s.Styled(), calls(t, w.rex)
	s.Type("quit the server, s/o/r/e/a/h? йцукен ")
	if s.Styled() != before {
		t.Errorf("typing changed the screen:\n%s", s.Text())
	}
	if calls(t, w.rex) != asked {
		t.Error("typing ran a command")
	}
}

func TestManyFiles(t *testing.T) {
	for _, size := range [][2]int{{30, 20}, {60, 60}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			w := newWorld(t)
			root := branchRepo(t, t.TempDir())
			for i := range 200 {
				uitest.Write(t, root, fmt.Sprintf("some/deep/folder/file%03d.go", i), "x\n")
			}
			uitest.Git(t, root, "add", ".")
			s := uitest.New(t, reposidebar.New(w.env, root), size[0], size[1])
			s.WaitFor("200 files  +200", "file000.go", "No MR for this branch")
			if row := rowOf(s, "file000.go"); !strings.HasSuffix(row, "+1") || !strings.HasPrefix(row, " A ") {
				t.Errorf("row %q", row)
			}
			s.Press("end")
			s.WaitFor("Commits 2", "Add policy", "feature/refunds")
			s.Press("home")
			s.WaitFor("200 files", "No MR for this branch")
			for range 25 {
				s.Press("down")
			}
			s.WaitFor("file025.go")

			row := s.Row("file025.go")
			uitest.Write(t, root, "another.go", "x\n")
			uitest.Write(t, root, "some/deep/folder/file025.go", "x\ny\n")
			uitest.Git(t, root, "add", ".")
			s.Press("ctrl+r")
			s.Wait("the new state", func() bool { return strings.HasSuffix(rowOf(s, "file025.go"), "+2") })
			if got := s.Row("file025.go"); size[1] < 25 && got != row {
				t.Errorf("the selected row moved from %d to %d", row, got)
			}
			for range 60 {
				s.Send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			}
			s.WaitFor("Commits 2")
			s.Press("ctrl+e")
			s.Wait("the editor to open", func() bool { return strings.Contains(calls(t, w.rex), "file025.go") })
		})
	}
}

func TestSelectionFollowsFocus(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	s := open(t, w, root)
	s.WaitFor("limit.go")
	s.Send(tea.FocusMsg{})
	if !strings.Contains(s.Styled(), "\x1b["+string(ui.Reverse)+"m") {
		t.Error("the selected row does not stand out with the focus")
	}
	s.Send(tea.BlurMsg{})
	if strings.Contains(s.Styled(), "\x1b["+string(ui.Reverse)+"m") {
		t.Error("the selected row stands out as much without the focus")
	}
}

func TestNoRepositoryYet(t *testing.T) {
	w := newWorld(t)
	folder := t.TempDir()
	s := open(t, w, folder)
	s.WaitFor("No git repository here")
	s.Press("up", "down", "enter", "tab", "ctrl+o", "ctrl+e", "ctrl+a", "ctrl+s")
	s.WaitFor("No git repositories here")
	s.Press("enter", "esc")
	late := uitest.Repo(t, filepath.Join(folder, "late"))
	s.WaitFor("late", "Latest commits")
	if err := os.RemoveAll(late); err != nil {
		t.Fatal(err)
	}
	s.Press("ctrl+r")
	s.WaitFor("No git repository here")
}

func TestHelpAndClosing(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	s := open(t, w, root)
	s.WaitFor("limit.go")
	s.Press("ctrl+/")
	s.WaitFor("switch repository", "refresh")
	s.Click(2, s.Row("esc back"))
	s.WaitFor("limit.go")
	s.Click(2, s.Row("ctrl+/ keys"))
	s.WaitFor("switch repository")
	s.Press("esc")
	s.WaitFor("limit.go")
	s.Press("ctrl+c")
	s.WaitQuit()

	s = open(t, w, root)
	s.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	s.WaitQuit()

	s = open(t, w, root)
	s.WaitFor("limit.go")
	uitest.Write(t, w.rex, "closed", "")
	s.WaitQuit()
}

func TestNoticeIsCleaned(t *testing.T) {
	w := newWorld(t)
	s := open(t, w, t.TempDir())
	s.Send(sidebar.NoticeMsg{Text: "bad\x1b[2Jthing", Error: true})
	if strings.Contains(s.Styled(), "\x1b[2J") || !strings.Contains(s.Styled(), ui.Red.Render("bad\uFFFD[2Jthing")) {
		t.Errorf("notice: %q", s.Styled())
	}
}

func TestAnySizeIsFilledExactly(t *testing.T) {
	w := newWorld(t)
	w.request("opened", "main")
	root := branchRepo(t, t.TempDir())
	uitest.Write(t, root, "очень/длинный/путь/имя файла.txt", "x\n")
	s := open(t, w, root)
	s.WaitFor("MR !42", "Commits 2")
	for _, view := range []string{"", "ctrl+/", "ctrl+s"} {
		if view != "" {
			s.Press(view)
		}
		if view == "ctrl+s" {
			s.WaitFor("Repositories")
		}
		for _, size := range [][2]int{{0, 0}, {1, 1}, {1, 9}, {9, 1}, {2, 2}, {5, 4}, {12, 7}, {30, 20}, {60, 60}} {
			s.Send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			s.Press("down", "end", "up", "home", "pgdown")
			s.Click(0, 0)
			s.Send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			if size[1] == 0 {
				continue
			}
			lines := strings.Split(s.Styled(), "\n")
			if len(lines) != size[1] {
				t.Errorf("%q at %v: %d lines", view, size, len(lines))
			}
			for _, text := range lines {
				if got := ui.Width(text); got != size[0] {
					t.Errorf("%q at %v: a line of %d cells: %q", view, size, got, text)
				}
			}
		}
		if view == "ctrl+/" {
			s.Press("esc")
		}
	}
}

func TestShowAnotherBranch(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	uitest.Write(t, root, "elsewhere-only.txt", "not in the branch\n")
	s := open(t, w, root)
	s.WaitFor("elsewhere-only.txt")

	s.Press("ctrl+b")
	s.WaitFor("Branches", "● feature/refunds", "elsewhere", "main")
	s.Type("ELSE")
	s.WaitGone("feature/refunds")
	s.Press("enter")
	s.WaitFor("elsewhere", "not checked out", "theirs.txt", "Theirs")
	s.WaitGone("uncommitted")
	s.Press("home", "ctrl+e")
	s.WaitFor("This branch is not checked out")
	s.Press("enter")
	s.Wait("the viewer to open", func() bool {
		return strings.Contains(calls(t, w.rex), `"--tip=refs/heads/elsewhere"`)
	})
	if got := git.BranchName(root); got != "feature/refunds" {
		t.Errorf("the repository is now on %s", got)
	}

	s.Press("ctrl+b")
	s.WaitFor("Branches", "● elsewhere", "feature/refunds")
	s.Type("refu")
	s.Press("enter")
	s.WaitFor("elsewhere-only.txt", "uncommitted")
}

func TestBranchInAnotherWorktree(t *testing.T) {
	w := newWorld(t)
	root := branchRepo(t, t.TempDir())
	linked := filepath.Join(t.TempDir(), "copy")
	uitest.Git(t, root, "worktree", "add", "-q", linked, "elsewhere")
	uitest.Write(t, linked, "draft.txt", "x\n")
	s := open(t, w, root)
	s.WaitFor("limit.go")
	s.Press("ctrl+b")
	s.WaitFor("copy")
	s.Type("elsewhere")
	s.Press("enter")
	s.WaitFor("copy", "draft.txt")
}

func (w world) screen(numbers ...int) {
	w.t.Helper()
	text := ""
	for _, n := range numbers {
		text += fmt.Sprintf("\x1b]8;;https://gitlab.example.com/team/api/-/merge_requests/%d\x1b\\!%d\x1b]8;;\x1b\\ is open\r\n", n, n)
	}
	data, err := json.Marshal(map[string]string{"content": text})
	if err != nil {
		w.t.Fatal(err)
	}
	uitest.Write(w.t, w.rex, "screen", string(data))
}

func (w world) view(number int, state, source string) {
	w.answer(fmt.Sprint("view", number), fmt.Sprintf(`{"iid":%d,"title":"Request %d","state":%q,"source_branch":%q,"target_branch":"main","source_project_id":7,"target_project_id":7}`,
		number, number, state, source))
}

func TestFollowTheRequestOfTheAgent(t *testing.T) {
	w := newWorld(t)
	folder := t.TempDir()
	branchRepo(t, filepath.Join(folder, "api"))
	web := uitest.Repo(t, filepath.Join(folder, "web"))
	uitest.Write(t, web, "new.txt", "x\n")
	s := open(t, w, folder)
	s.WaitFor("web", "new.txt")

	w.view(7, "opened", "elsewhere")
	w.screen(3, 7)
	s.WaitFor("Opened MR !7", "api", "elsewhere", "not checked out", "Request 7", "theirs.txt")
	if strings.Contains(s.Text(), "!3") || strings.Contains(s.Text(), "api !7") {
		t.Errorf("there is nothing to switch to:\n%s", s.Text())
	}

	s.Press("ctrl+s")
	s.WaitFor("Repositories", "web", "api")
	s.Type("web")
	s.Press("enter")
	s.WaitFor("new.txt", "api !7")
	s.Press("right")
	s.WaitFor("Request 7", "theirs.txt")
	s.WaitGone("api !7")

	w.view(8, "opened", "feature/refunds")
	w.screen(7, 8)
	s.WaitFor("api !7 · api !8", "Request 8", "limit.go")
	s.Press("left")
	s.WaitFor("Request 7", "theirs.txt")
	s.Press("left")
	s.WaitFor("Request 8")
	s.Click(3, s.Row("api !7"))
	s.WaitFor("Request 7")

	w.view(9, "opened", "from/afar")
	w.view(10, "opened", "main")
	w.screen(9, 10)
	s.WaitFor("api !8 · api !9 · api !10")
	s.Press("left")
	s.WaitFor("Request 9", "from/afar", "Not fetched yet")
}

func TestLinksNotToFollow(t *testing.T) {
	w := newWorld(t)
	folder := t.TempDir()
	branchRepo(t, filepath.Join(folder, "api"))
	web := uitest.Repo(t, filepath.Join(folder, "web"))
	uitest.Write(t, web, "new.txt", "x\n")
	w.view(7, "merged", "elsewhere")
	w.screen(7)
	s := open(t, w, folder)
	s.WaitFor("web", "new.txt")
	s.Wait("the request to be read", func() bool { return strings.Contains(calls(t, w.glab), "mr view 7") })
	s.WaitFor("web", "new.txt")
	if strings.Contains(s.Text(), "Opened") {
		t.Error("it followed a merged request")
	}
}
