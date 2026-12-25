package sidebar

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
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

// A key in brackets is a place on the keyboard, so it works in every layout.
const bothKey = "cmd+[KeyB]"

// options chooses the keys for a configuration that does not load the program
// yet. It leaves out those that the configuration already uses.
func (p Program) options(init string) (options, notes []string) {
	add := func(name, key, opens string) {
		if usesKey(init, key) {
			notes = append(notes, fmt.Sprintf("%s is already used there, so choose another key for %s: %s = \"...\"", keyName(key), opens, name))
			return
		}
		options = append(options, fmt.Sprintf("%s = %q", name, key))
		notes = append(notes, fmt.Sprintf("%s opens and closes %s.", keyName(key), opens))
	}
	add("key", p.Key, "the "+strings.ToLower(p.Title))
	if _, err := exec.LookPath(p.Other); err == nil && !setsBoth.MatchString(code(init)) {
		add("both", bothKey, "both sidebars")
	}
	return options, notes
}

var (
	setsBoth    = regexp.MustCompile(`\bboth\s*=`)
	quotedText  = regexp.MustCompile(`"[^"\n]*"|'[^'\n]*'`)
	physicalKey = regexp.MustCompile(`\[key([a-z])\]`)
)

func code(lua string) string {
	var b strings.Builder
	for line := range strings.Lines(lua) {
		before, _, _ := strings.Cut(line, "--")
		b.WriteString(strings.TrimRight(before, "\n") + "\n")
	}
	return b.String()
}

func usesKey(init, key string) bool {
	parts := func(key string) []string {
		parts := strings.Split(physicalKey.ReplaceAllString(strings.ToLower(key), "$1"), "+")
		slices.Sort(parts)
		return parts
	}
	return slices.ContainsFunc(quotedText.FindAllString(code(init), -1), func(text string) bool {
		return slices.Equal(parts(text[1:len(text)-1]), parts(key))
	})
}

func keyName(key string) string {
	parts := strings.Split(physicalKey.ReplaceAllString(strings.ToLower(key), "$1"), "+")
	for i, part := range parts {
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "+")
}

// addLine puts a line at the end of Rex's configuration, unless Rex would not
// accept the result.
func addLine(client rex.Client, config, init, line string) error {
	if init != "" && !strings.HasSuffix(init, "\n") {
		line = "\n" + line
	}
	line += "\n"
	// Rex looks for modules next to the file, so the trial has to be there too.
	trial, err := os.CreateTemp(filepath.Dir(config), "trial-*.lua")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(trial.Name()) }()
	_, err = trial.WriteString(init + line)
	if err = errors.Join(err, trial.Close()); err != nil {
		return err
	}
	if err := client.CheckConfig(context.Background(), trial.Name()); err != nil {
		return errors.New(strings.ReplaceAll(err.Error(), filepath.Base(trial.Name()), filepath.Base(config)))
	}
	f, err := os.OpenFile(config, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	return errors.Join(err, f.Close())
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
	data, err := os.ReadFile(config)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	init, client := string(data), rex.New()
	message := fmt.Sprintf("Updated %s. %s already loads it.\n", module, config)
	if !p.loadedIn(init) {
		options, notes := p.options(init)
		line := fmt.Sprintf(`require("%s").setup()`, p.Name)
		if len(options) > 0 {
			line = fmt.Sprintf(`require("%s").setup{ %s }`, p.Name, strings.Join(options, ", "))
		}
		if err := addLine(client, config, init, line); err != nil {
			_, _ = fmt.Fprintf(out, "Add this line to %s yourself:\n\n    %s\n\nThen run: rex config reload\n\n", config, line)
			return fmt.Errorf("init.lua was not changed: %w", err)
		}
		message = fmt.Sprintf("Added to %s:\n\n    %s\n\n%s\n", config, line, strings.Join(notes, "\n"))
	}
	if err := client.ReloadConfig(context.Background()); err != nil {
		message += fmt.Sprintf("\nRex has not read it yet: %s\nIf Rex is running, run: rex config reload\n", err)
	}
	if _, err := fmt.Fprint(out, message); err != nil {
		return err
	}
	for _, tool := range p.Tools {
		if missing, _ := tool.missing(); len(missing) > 0 {
			_, _ = fmt.Fprintf(out, "\nTo see %s, run:\n\n    %s\n", tool.For, strings.Join(missing, "\n    "))
		}
	}
	return nil
}

func (p Program) loadedIn(init string) bool {
	loads := regexp.MustCompile(`\brequire\s*\(?\s*["']` + regexp.QuoteMeta(p.Name) + `["']`)
	return loads.MatchString(code(init))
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
	report(p.loadedIn(string(init)), true, "Loaded in init.lua", "Run: "+p.Name+" setup")

	for _, tool := range p.Tools {
		missing, err := tool.missing()
		fix := "Run: " + strings.Join(missing, " && ")
		if err != nil {
			fix = "Its server did not answer. Check the network, then run: " + strings.Join(append([]string{tool.Name}, tool.Check...), " ")
		}
		report(len(missing) == 0 && err == nil, false, tool.Name+", for "+tool.For, fix)
	}
	if broken {
		return fmt.Errorf("something is missing")
	}
	return nil
}
