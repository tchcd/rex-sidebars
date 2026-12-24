package sidebar

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tchcd/rex-sidebars/internal/uitest"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

const fakeRex = `
echo "$@" >> "$FAKE_DIR/calls"
shift # --autostart=false
case "$1 $2" in
"block list")
	printf '{"blocks":[{"block_id":"block:agent","label":"shell","window_id":"window:1"}'
	[ -f "$FAKE_DIR/open" ] && printf ',{"block_id":"block:side","label":"rexplore","window_id":"window:1"}'
	echo ']}' ;;
"block call") echo '{"foreground":{},"ancestors":[{"cwd":"/work/shop"}]}' ;;
"block close") rm "$FAKE_DIR/open" ;;
"split "*) touch "$FAKE_DIR/open"; echo '{"block_ids":["block:side"]}' ;;
esac
`

var program = Program{Name: "rexplore", Other: "rexrepo", Title: "Files Sidebar", Key: "cmd+e"}

func testEnv(t *testing.T, anchor string) Env {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	env, err := NewEnv(Config{Anchor: anchor, Icons: "plain"})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func calls(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestToggleOpensThenCloses(t *testing.T) {
	testEnv(t, "")
	fake := uitest.FakeProgram(t, "rex", fakeRex)

	if err := program.run([]string{"toggle", "--block=block:agent", "--icons=plain"}, nil); err != nil {
		t.Fatal(err)
	}
	got := calls(t, fake)
	for _, want := range []string{"--split left", "--ratio 17", "--focus=false", "-c /work/shop", "--icons=plain", "--anchor=block:agent"} {
		if !strings.Contains(got, want) {
			t.Errorf("the split lacks %q:\n%s", want, got)
		}
	}

	if err := program.run([]string{"toggle", "--block=block:side"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, fake); !strings.Contains(got, "block close -s block:side block:side") {
		t.Errorf("the second toggle did not close the sidebar:\n%s", got)
	}
}

func TestToggleOutsideRex(t *testing.T) {
	t.Setenv("REX_BLOCK", "")
	if err := program.run([]string{"toggle"}, nil); err == nil {
		t.Error("toggle outside Rex says nothing")
	}
}

func TestTypePath(t *testing.T) {
	env := testEnv(t, "block:agent")
	fake := uitest.FakeProgram(t, "rex", fakeRex)
	env.rex.Path = filepath.Join(fake, "rex")

	for path, want := range map[string]string{
		"/work/shop/a/b.go":   "-- @a/b.go ",
		"/work/shop/my file":  `-- @"my file" `,
		"/elsewhere/other.go": "-- @/elsewhere/other.go ",
	} {
		if msg, ok := env.TypePath(path)().(NoticeMsg); !ok || msg.Error {
			t.Errorf("%s: %+v", path, msg)
		}
		if got := calls(t, fake); !strings.Contains(got, want) {
			t.Errorf("%s: no %q in:\n%s", path, want, got)
		}
	}
	before := calls(t, fake)
	if got := calls(t, fake); strings.Contains(got, "focus") {
		t.Errorf("the focus left the sidebar:\n%s", got)
	}
	if msg, ok := env.TypePath("/work/shop/a\nrm -rf b")().(NoticeMsg); !ok || !msg.Error {
		t.Error("a name with a line break was typed")
	}
	if calls(t, fake) != before {
		t.Error("rex was called for a name with a line break")
	}
}

func TestSetupLeavesInitAlone(t *testing.T) {
	config := filepath.Join(t.TempDir(), "rex", "init.lua")
	t.Setenv("REX_CONFIG", config)
	uitest.Write(t, filepath.Dir(config), "init.lua", "-- mine\n")

	var out bytes.Buffer
	if err := program.run([]string{"setup"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `require("rexplore").setup{ key = "cmd+e" }`) {
		t.Errorf("no line to add:\n%s", &out)
	}
	if init, _ := os.ReadFile(config); string(init) != "-- mine\n" {
		t.Errorf("init.lua changed: %s", init)
	}
	module, err := os.ReadFile(filepath.Join(filepath.Dir(config), "rexplore.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(module), "@") {
		t.Errorf("a blank was not filled in:\n%s", module)
	}
}

func TestRequestTravelsAsArguments(t *testing.T) {
	for _, want := range []viewer.Request{
		{Root: "/r", Path: "a b.go", OldPath: "-old", Base: "origin/main", Diff: true},
		{Root: "/r", Path: "--diff", Untracked: true},
		{Root: "/r", Commit: "abc"},
	} {
		got, err := viewer.ParseRequest(want.Args())
		if err != nil || got != want {
			t.Errorf("got %+v, %v; want %+v", got, err, want)
		}
	}
	if _, err := viewer.ParseRequest([]string{"--root=/r"}); err == nil {
		t.Error("a request for nothing is accepted")
	}
}

func TestRepoRequestReachesTheSameAnchor(t *testing.T) {
	uitest.FakeProgram(t, "rex", fakeRex)
	env := testEnv(t, "block:agent")
	env.ShowRepo("/work/shop/api")()
	if repo, when := env.RequestedRepo(); repo != "/work/shop/api" || when.IsZero() {
		t.Errorf("got %q at %v", repo, when)
	}
	env.anchor = "block:another"
	if repo, _ := env.RequestedRepo(); repo != "" {
		t.Errorf("another anchor got %q", repo)
	}
}
