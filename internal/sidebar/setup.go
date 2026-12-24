package sidebar

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tchcd/rex-sidebars/internal/rex"
)

//go:embed module.lua
var luaModule string

func configPath() (string, error) {
	if path := os.Getenv("REX_CONFIG"); path != "" {
		return path, nil
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "rex", "init.lua"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "rex", "init.lua"), nil
}

func (p Program) moduleText() (string, error) {
	// The name on PATH outlives upgrades; the file behind it may not.
	bin, err := exec.LookPath(p.Name)
	if err != nil {
		if bin, err = os.Executable(); err != nil {
			return "", err
		}
	}
	if bin, err = filepath.Abs(bin); err != nil {
		return "", err
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(bin)
	return strings.NewReplacer(
		"@NAME@", p.Name, "@TITLE@", p.Title, "@LOWER@", strings.ToLower(p.Title), "@KEY@", p.Key, "@BIN@", quoted,
	).Replace(luaModule), nil
}

func (p Program) loadLine() string {
	return fmt.Sprintf(`require("%s").setup{ key = "%s" }`, p.Name, p.Key)
}

func leadsTo(path, target string) bool {
	to, err := os.Lstat(target)
	if err != nil || !to.Mode().IsRegular() {
		return false
	}
	from, err := os.Stat(path)
	return err == nil && os.SameFile(from, to)
}

func (p Program) setup(out io.Writer) error {
	config, err := configPath()
	if err != nil {
		return err
	}
	text, err := p.moduleText()
	if err != nil {
		return err
	}
	module := filepath.Join(filepath.Dir(config), p.Name+".lua")
	if err := os.MkdirAll(filepath.Dir(module), 0o755); err != nil {
		return err
	}
	if module == filepath.Clean(config) || leadsTo(config, module) {
		return fmt.Errorf("%s is Rex's own configuration, so the module cannot go there", module)
	}
	if err := replaceFile(module, text, 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Wrote %s\n\nAdd this line to %s:\n\n    %s\n\nThen run: rex config reload\n", module, config, p.loadLine())
	return err
}

func (p Program) loadedIn(init string) bool {
	loads := regexp.MustCompile(`\brequire\s*\(?\s*["']` + regexp.QuoteMeta(p.Name) + `["']`)
	for line := range strings.Lines(init) {
		if code, _, _ := strings.Cut(line, "--"); loads.MatchString(code) {
			return true
		}
	}
	return false
}

func recentRex(line string) bool {
	var major, minor, patch int
	if _, err := fmt.Sscanf(line, "rex %d.%d.%d", &major, &minor, &patch); err != nil {
		return true
	}
	return slices.Compare([]int{major, minor, patch}, []int{1, 0, 1}) >= 0
}

func (p Program) doctor(out io.Writer) error {
	broken := false
	report := func(ok, required bool, what, fix string) {
		mark := "ok     "
		if !ok {
			mark = "missing"
			broken = broken || required
			what += "\n         " + fix
		}
		fmt.Fprintf(out, "%s  %s\n", mark, what) //nolint:errcheck // nothing to do about a closed terminal
	}

	version, err := rex.New().Version(context.Background())
	if err != nil {
		version = "rex"
	}
	report(err == nil && recentRex(version), true, version, "Install Rex 1.0.1 or later from https://www.superlogical.com/rex")
	_, err = exec.LookPath("git")
	report(err == nil, true, "git", "Install git")

	config, err := configPath()
	if err != nil {
		return err
	}
	want, err := p.moduleText()
	if err != nil {
		return err
	}
	have, _ := os.ReadFile(filepath.Join(filepath.Dir(config), p.Name+".lua"))
	report(string(have) == want, true, "Lua module, up to date", "Run: "+p.Name+" setup")
	init, _ := os.ReadFile(config)
	report(p.loadedIn(string(init)), true, "Loaded in init.lua", "Add to "+config+": "+p.loadLine())

	for _, tool := range p.Tools {
		installed, usable := tool.ready()
		what := tool.Name + ", for " + tool.For
		if installed {
			report(usable, false, what, tool.Fix)
		} else {
			report(false, false, what, "Install "+tool.Name)
		}
	}
	if broken {
		return fmt.Errorf("something is missing")
	}
	return nil
}
