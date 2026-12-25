package sidebar

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tchcd/rex-sidebars/internal/uitest"
)

// setupIn runs setup next to the given init.lua, with nothing but the named
// programs on PATH.
func setupIn(t *testing.T, p Program, init, rex string, programs ...string) (config, out string, err error) {
	t.Helper()
	config = filepath.Join(t.TempDir(), "rex", "init.lua")
	t.Setenv("REX_CONFIG", config)
	if init != "" {
		uitest.Write(t, filepath.Dir(config), "init.lua", init)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	uitest.FakeProgram(t, "rex", rex)
	for _, name := range programs {
		uitest.FakeProgram(t, name, "exit 1")
	}
	var b bytes.Buffer
	err = p.run([]string{"setup"}, &b)
	return config, b.String(), err
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSetupAddsTheLine(t *testing.T) {
	const alone = `require("rexplore").setup{ key = "cmd+[KeyE]" }` + "\n"
	const both = `require("rexplore").setup{ key = "cmd+[KeyE]", both = "cmd+[KeyB]" }` + "\n"
	for _, test := range []struct {
		name, init, want string
		programs         []string
	}{
		{"no init.lua", "", alone, nil},
		{"after other lines", "-- mine\n", "-- mine\n" + alone, nil},
		{"no line break at the end", "-- mine", "-- mine\n" + alone, nil},
		{"the other sidebar is installed", "", both, []string{"rexrepo"}},
		{"the other sidebar has the key for both", "f{ both = 'cmd+b' }\n", "f{ both = 'cmd+b' }\n" + alone, []string{"rexrepo"}},
		{"commented out", "-- " + alone, "-- " + alone + alone, nil},
		{"the key is used", "rex.bind('Cmd+E', 'x')\n", "rex.bind('Cmd+E', 'x')\nrequire(\"rexplore\").setup()\n", nil},
		{"already loaded", "require 'rexplore'.setup{}\n", "require 'rexplore'.setup{}\n", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			config, out, err := setupIn(t, program, test.init, "", test.programs...)
			if err != nil {
				t.Fatal(err)
			}
			if got := read(t, config); got != test.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, test.want)
			}
			if module := read(t, filepath.Join(filepath.Dir(config), "rexplore.lua")); strings.Contains(module, "@") {
				t.Errorf("a blank was not filled in:\n%s", module)
			}
			if test.name == "the key is used" && !strings.Contains(out, "Cmd+E is already used") {
				t.Errorf("nothing about the key:\n%s", out)
			}
			if err := program.run([]string{"setup"}, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			if got := read(t, config); got != test.want {
				t.Errorf("the second setup changed it:\n%s", got)
			}
			if files, _ := filepath.Glob(filepath.Join(filepath.Dir(config), "trial-*")); len(files) > 0 {
				t.Errorf("left behind: %v", files)
			}
		})
	}
}

func TestSetupKeepsAConfigurationRexWouldRefuse(t *testing.T) {
	config, out, err := setupIn(t, program, "return 1\n", `
[ "$2" = config ] && [ "$3" = check ] && { echo "error $(basename "$4"):2: syntax error"; echo bad >&2; exit 1; }`)
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), "init.lua:2: syntax error") {
		t.Errorf("no reason: %v", err)
	}
	if !strings.Contains(out, `require("rexplore").setup{ key = "cmd+[KeyE]" }`) {
		t.Errorf("no line to add:\n%s", out)
	}
	if got := read(t, config); got != "return 1\n" {
		t.Errorf("init.lua changed:\n%s", got)
	}
}

func TestSetupFollowsALink(t *testing.T) {
	config, _, err := setupIn(t, program, "", "")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "dotfiles.lua")
	if err := os.WriteFile(target, []byte("-- mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, config); err != nil {
		t.Fatal(err)
	}
	if err := program.run([]string{"setup"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(config); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v", err)
	}
	if !strings.Contains(read(t, target), "rexplore") {
		t.Error("the file behind the link has no line")
	}
}

func TestSetupWhenRexIsNotRunning(t *testing.T) {
	_, out, err := setupIn(t, program, "", `[ "$3" = reload ] && { echo "no server" >&2; exit 1; }; exit 0`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Rex has not read it yet: rex config: no server") {
		t.Errorf("nothing about the reload:\n%s", out)
	}
}

func TestTheLoginOfATool(t *testing.T) {
	timeout := toolTimeout
	toolTimeout = 2 * time.Second
	t.Cleanup(func() { toolTimeout = timeout })
	tool := Tool{Name: "forge-tool", For: "requests", Install: "get it", Check: []string{"auth", "status"}, Login: "log in"}
	for _, test := range []struct {
		name, script string
		want         []string
		unknown      bool
	}{
		{"not installed", "", []string{"get it", "log in"}, false},
		{"logged in", "exit 0", nil, false},
		{"gh without a login", "echo 'To log in, run: gh auth login' >&2; exit 1", []string{"log in"}, false},
		{"glab without a login", "echo '! No token found (checked config file)' >&2; exit 1", []string{"log in"}, false},
		{"no network", "echo 'API call failed: context deadline exceeded' >&2; exit 1", nil, true},
		{"no answer", "exec sleep 20", nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.script != "" {
				uitest.FakeProgram(t, tool.Name, test.script)
			}
			got, err := tool.missing()
			if !slices.Equal(got, test.want) || (err != nil) != test.unknown {
				t.Errorf("got %q, %v", got, err)
			}
			p := program
			p.Tools = []Tool{tool}
			t.Setenv("REX_CONFIG", filepath.Join(t.TempDir(), "init.lua"))
			uitest.FakeProgram(t, "rex", "")
			var out bytes.Buffer
			if err := p.run([]string{"setup"}, &out); err != nil {
				t.Fatal(err)
			}
			hint := "To see requests, run:\n\n    " + strings.Join(test.want, "\n    ") + "\n"
			if told := strings.Contains(out.String(), "To see requests"); told != (test.want != nil) || told && !strings.Contains(out.String(), hint) {
				t.Errorf("setup says:\n%s", &out)
			}
		})
	}
}

// Glab would take settings from a repository that setup happens to run in.
func TestToolsAreCheckedOutsideTheRepository(t *testing.T) {
	fake := uitest.FakeProgram(t, "forge-tool", `pwd > "$FAKE_DIR/dir"`)
	t.Chdir(t.TempDir())
	if _, err := (Tool{Name: "forge-tool", Check: []string{"auth", "status"}}).missing(); err != nil {
		t.Fatal(err)
	}
	if dir := read(t, filepath.Join(fake, "dir")); dir != "/\n" {
		t.Errorf("checked in %s", dir)
	}
}
