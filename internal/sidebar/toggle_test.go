package sidebar

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/tchcd/rex-sidebars/internal/uitest"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

func TestTogglingTwiceAtOnceOpensOne(t *testing.T) {
	testEnv(t, "")
	fake := uitest.FakeProgram(t, "rex", strings.Replace(fakeRex, `"split "*)`, `"split "*) sleep 0.3;`, 1))
	var wait sync.WaitGroup
	for range 2 {
		wait.Go(func() {
			if err := program.run([]string{"toggle", "--block=block:agent"}, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if got := calls(t, fake); strings.Count(got, " split ") != 1 || strings.Count(got, "block close") != 1 {
		t.Errorf("want one opened and closed again:\n%s", got)
	}
}

func TestToggleAfterClosingFailed(t *testing.T) {
	testEnv(t, "")
	fake := uitest.FakeProgram(t, "rex", strings.Replace(fakeRex, `"block close")`,
		`"block close") [ -f "$FAKE_DIR/failed" ] || { touch "$FAKE_DIR/failed"; exit 1; };`, 1))
	toggle := func() error { return program.run([]string{"toggle", "--block=block:agent"}, nil) }
	if err := toggle(); err != nil {
		t.Fatal(err)
	}
	if err := toggle(); err == nil {
		t.Error("a failed close is not reported")
	}
	if err := toggle(); err != nil {
		t.Error(err)
	}
	if got := calls(t, fake); strings.Count(got, " split ") != 1 || strings.Count(got, "block close") != 2 {
		t.Errorf("it lost track of the open sidebar:\n%s", got)
	}
}

func TestShowRepoNeedsTheSidebar(t *testing.T) {
	env := testEnv(t, "block:agent")
	fake := uitest.FakeProgram(t, "rex", strings.Replace(fakeRex, `"label":"rexplore"`, `"label":"rexrepo"`, 1))
	env.rex.Path = filepath.Join(fake, "rex")

	if msg, ok := env.ShowRepo("/work")().(NoticeMsg); !ok || !msg.Error {
		t.Errorf("nothing said without a repo sidebar: %+v", msg)
	}
	uitest.Write(t, fake, "open", "")
	if err := writeState("block:side", "anchor", "block:agent"); err != nil {
		t.Fatal(err)
	}
	if msg, ok := env.ShowRepo("/work")().(NoticeMsg); !ok || msg.Error {
		t.Errorf("with one: %+v", msg)
	}
}

func TestSplitCommand(t *testing.T) {
	for command, want := range map[string][]string{
		"":                 nil,
		"  vim  -p ":       {"vim", "-p"},
		`"/My Apps/ed" -w`: {"/My Apps/ed", "-w"},
		`/My\ Apps/ed ''`:  {"/My Apps/ed", ""},
		`a'b "c'd`:         {`ab "cd`},
	} {
		if got := splitCommand(command); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
}

func TestDoctorReadsInit(t *testing.T) {
	for init, want := range map[string]bool{
		`require("rexplore").setup{}`:    true,
		`local r = require 'rexplore'`:   true,
		`-- require("rexplore").setup{}`: false,
		`require("rexplorer")`:           false,
	} {
		if got := program.loadedIn(init); got != want {
			t.Errorf("%s: %v", init, got)
		}
	}
	for line, want := range map[string]bool{"rex 1.0.1": true, "rex 1.1.0-preview.3": true, "rex 0.9.0": false, "rex dev": true} {
		if got := recentRex(line); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
}

func TestStateIsReplacedWhole(t *testing.T) {
	testEnv(t, "")
	for _, value := range []string{"a longer value", "short"} {
		if err := writeState("block:a", "repo", value); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := readState("block:a", "repo"); got != "short" {
		t.Errorf("got %q", got)
	}
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("files left behind: %v", entries)
	}
}

func TestSetupReplacesALink(t *testing.T) {
	uitest.FakeProgram(t, "rex", "")
	config := filepath.Join(t.TempDir(), "init.lua")
	t.Setenv("REX_CONFIG", config)
	uitest.Write(t, filepath.Dir(config), "init.lua", "-- mine\n")
	if err := os.Symlink(config, filepath.Join(filepath.Dir(config), "rexplore.lua")); err != nil {
		t.Fatal(err)
	}
	if err := program.run([]string{"setup"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if init, _ := os.ReadFile(config); !strings.HasPrefix(string(init), "-- mine\nrequire(") {
		t.Errorf("init.lua was replaced: %s", init)
	}
	own := filepath.Join(filepath.Dir(config), "rexplore.lua")
	uitest.Write(t, filepath.Dir(own), "other/rexplore.lua", "-- mine\n")
	linked := filepath.Join(filepath.Dir(own), "other", "init.lua")
	if err := os.Symlink("rexplore.lua", linked); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_CONFIG", linked)
	if err := program.run([]string{"setup"}, io.Discard); err == nil {
		t.Error("setup wrote over the file that init.lua links to")
	}
	t.Setenv("REX_CONFIG", own)
	if err := program.run([]string{"setup"}, io.Discard); err == nil {
		t.Error("setup wrote over the configuration itself")
	}
}

func TestShellSyntaxIsNotTyped(t *testing.T) {
	env := testEnv(t, "block:agent")
	fake := uitest.FakeProgram(t, "rex", fakeRex)
	env.rex.Path = filepath.Join(fake, "rex")
	for path, safe := range map[string]bool{
		"/work/shop/$(pwd).go": false, "/work/shop/a;b": false, "/work/shop/`a`": false,
		"/work/shop/(group)/[id].tsx": true, "/work/shop/$user.tsx": true,
	} {
		if msg, _ := env.TypePath(path)().(NoticeMsg); msg.Error == safe {
			t.Errorf("%s: %+v", path, msg)
		}
	}
}

func TestFilesShareOneViewer(t *testing.T) {
	t.Setenv("REX_BLOCK", "")
	env := testEnv(t, "block:agent")
	fake := uitest.FakeProgram(t, "rex", strings.Replace(strings.Replace(fakeRex, `"label":"rexplore"`, `"label":"Viewer"`, 1),
		`"block close")`, `"api call") touch "$FAKE_DIR/open"; echo '{"block_ids":["block:side"]}' ;;
"block close")`, 1))
	env.rex.Path = filepath.Join(fake, "rex")

	next := viewerRequests("block:side")
	first := viewer.Request{Root: "/work", Path: "a.go"}
	second := viewer.Request{Root: "/work", Path: "b.go", Diff: true}
	if msg := env.OpenViewer(first)(); msg != nil {
		t.Fatal(msg)
	}
	if _, ok := next(); ok {
		t.Error("a new viewer was also asked")
	}
	if msg := env.OpenViewer(second)(); msg != nil {
		t.Fatal(msg)
	}
	if got, ok := next(); !ok || got != second {
		t.Errorf("asked for %+v, %v", got, ok)
	}
	if _, ok := next(); ok {
		t.Error("asked twice")
	}
	got := calls(t, fake)
	if strings.Count(got, "session.new_layer") != 1 || !strings.Contains(got, "focus -s block:side block:side") {
		t.Errorf("want one window, focused again:\n%s", got)
	}
}

func TestToggleBoth(t *testing.T) {
	testEnv(t, "")
	fake := uitest.FakeProgram(t, "rex", fakeRex)
	other := uitest.FakeProgram(t, "rexrepo", `echo "$@" >> "$FAKE_DIR/calls"`)
	toggle := func() {
		t.Helper()
		if err := program.run([]string{"toggle", "--both", "--block=block:agent", "--icons=plain"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	toggle()
	if got := calls(t, fake); !strings.Contains(got, " split ") {
		t.Errorf("not opened:\n%s", got)
	}
	if got := calls(t, other); got != "toggle --part --block=block:agent --icons=plain\n" {
		t.Errorf("the other one was asked: %s", got)
	}
	toggle()
	if got := calls(t, fake); strings.Count(got, "block close") != 1 || strings.Count(got, " split ") != 1 {
		t.Errorf("want what is open closed, and nothing opened:\n%s", got)
	}
}

func TestToggleBothClosesTheOther(t *testing.T) {
	testEnv(t, "")
	fake := uitest.FakeProgram(t, "rex", strings.Replace(fakeRex, `"label":"rexplore"`, `"label":"rexrepo"`, 1))
	uitest.Write(t, fake, "open", "")
	if err := writeState("block:side", "anchor", "block:agent"); err != nil {
		t.Fatal(err)
	}
	if err := program.run([]string{"toggle", "--both", "--block=block:agent"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, fake); !strings.Contains(got, "block close") || strings.Contains(got, " split ") {
		t.Errorf("want the other one closed, and nothing opened:\n%s", got)
	}
}

func TestFocusGoesBackToTheSidebar(t *testing.T) {
	testEnv(t, "")
	fake := uitest.FakeProgram(t, "rex", strings.Replace(fakeRex, `"block close")`,
		`"api call") echo '{"block_ids":["block:window"]}' ;;
"block close")`, 1))
	t.Setenv("REX_BLOCK", "block:side")
	env, err := NewEnv(Config{Anchor: "block:agent", Icons: "plain", Editor: "true"})
	if err != nil {
		t.Fatal(err)
	}
	focused := func() int { return strings.Count(calls(t, fake), "focus -s block:side block:side") }

	uitest.Write(t, fake, "open", "")
	if msg := env.OpenEditor("/work/shop/a.go")(); msg != nil {
		t.Fatal(msg)
	}
	if got := calls(t, fake); !strings.Contains(got, `"edit","--","true","/work/shop/a.go"`) {
		t.Errorf("the editor was not started through this program:\n%s", got)
	}
	t.Setenv("REX_BLOCK", "block:window")
	if err := program.run([]string{"edit", "--", "true", "a.go"}, nil); err != nil {
		t.Fatal(err)
	}
	if focused() != 1 {
		t.Errorf("after the editor the focus is not on the sidebar:\n%s", calls(t, fake))
	}

	t.Setenv("REX_BLOCK", "block:side")
	if msg := env.OpenViewer(viewer.Request{Root: "/work", Path: "a.go"})(); msg != nil {
		t.Fatal(msg)
	}
	t.Setenv("REX_BLOCK", "block:window")
	env.focusOpener()
	env.focusOpener()
	if focused() != 2 {
		t.Errorf("after the viewer the focus is not on the sidebar once:\n%s", calls(t, fake))
	}
}
