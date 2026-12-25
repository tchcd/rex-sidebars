package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const commandTimeout = 10 * time.Second

const macTool = "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"

type Client struct {
	Path string
}

func New() Client {
	if path, err := exec.LookPath("rex"); err == nil {
		return Client{Path: path}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if path := filepath.Join(home, macTool); isFile(path) {
			return Client{Path: path}
		}
	}
	return Client{Path: "rex"}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func CurrentPane() string { return os.Getenv("REX_BLOCK") }

type Pane struct {
	ID     string `json:"block_id"`
	Label  string `json:"label"`
	Window string `json:"window_id"`
}

func (c Client) run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	// A sidebar must not start a server that is not there.
	cmd := exec.CommandContext(ctx, c.Path, append([]string{"--autostart=false"}, args...)...)
	cmd.WaitDelay = time.Second // something it started may keep the pipes open
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("rex %s: %w", args[0], ctx.Err())
		}
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return stdout.Bytes(), fmt.Errorf("rex %s: %s", args[0], message)
		}
		return nil, fmt.Errorf("rex %s: %w", args[0], err)
	}
	return stdout.Bytes(), nil
}

// CheckConfig says what is wrong with a configuration file, without using it.
func (c Client) CheckConfig(ctx context.Context, path string) error {
	out, err := c.run(ctx, "config", "check", path)
	if err == nil {
		return nil
	}
	for line := range strings.Lines(string(out)) {
		if problem, ok := strings.CutPrefix(line, "error "); ok {
			return errors.New(strings.TrimSpace(problem))
		}
	}
	return err
}

func (c Client) ReloadConfig(ctx context.Context) error {
	_, err := c.run(ctx, "config", "reload")
	return err
}

func (c Client) Version(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "version")
	line, _, _ := strings.Cut(string(out), "\n")
	return line, err
}

func (c Client) Panes(ctx context.Context, pane string) ([]Pane, error) {
	out, err := c.run(ctx, "block", "list", "-s", pane, "--json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Blocks []Pane `json:"blocks"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("read rex's list of panes: %w", err)
	}
	return list.Blocks, nil
}

func Find(panes []Pane, id string) (Pane, bool) {
	for _, p := range panes {
		if p.ID == id {
			return p, true
		}
	}
	return Pane{}, false
}

func (c Client) Directory(ctx context.Context, pane string) (string, error) {
	out, err := c.run(ctx, "block", "call", "-s", pane, "-b", pane, "process")
	if err != nil {
		return "", err
	}
	type process struct {
		Cwd string `json:"cwd"`
	}
	var tree struct {
		Foreground process   `json:"foreground"`
		Ancestors  []process `json:"ancestors"`
	}
	if err := json.Unmarshal(out, &tree); err != nil {
		return "", fmt.Errorf("read what runs in the pane: %w", err)
	}
	// A program that hides its directory was started by a shell that does not.
	for _, p := range append([]process{tree.Foreground}, tree.Ancestors...) {
		if p.Cwd != "" {
			return p.Cwd, nil
		}
	}
	return "", errors.New("rex does not know the pane's directory")
}

type SplitOptions struct {
	Beside  string
	Side    string
	Percent int
	Label   string
	Dir     string
	Command []string
}

func (c Client) Split(ctx context.Context, o SplitOptions) (string, error) {
	out, err := c.run(ctx, append([]string{
		"split", "-s", o.Beside, "-b", o.Beside,
		"--split", o.Side, "--ratio", strconv.Itoa(o.Percent),
		"--label", o.Label, "-c", o.Dir, "--focus=false", "--json", "--",
	}, o.Command...)...)
	if err != nil {
		return "", err
	}
	return newPane(out)
}

func (c Client) Float(ctx context.Context, pane, label, dir string, command []string) (string, error) {
	for _, arg := range append([]string{dir}, command...) {
		if !utf8.ValidString(arg) { // JSON cannot carry it
			return "", errors.New("this name is not valid UTF-8")
		}
	}
	panes, err := c.Panes(ctx, pane)
	if err != nil {
		return "", err
	}
	over, ok := Find(panes, pane)
	if !ok {
		return "", errors.New("the pane to open over is gone")
	}
	request, err := json.Marshal(map[string]any{
		"window_id": over.Window,
		"bounds":    []float64{0.08, 0.06, 0.84, 0.88},
		"focus":     true,
		"layout": map[string]any{"block": map[string]any{
			"flavor":  "com.superlogical.terminal.shell",
			"label":   label,
			"options": map[string]any{"command": command, "cwd": dir},
		}},
	})
	if err != nil {
		return "", err
	}
	out, err := c.run(ctx, "api", "call", "-s", pane, "session.new_layer", string(request))
	if err != nil {
		return "", err
	}
	return newPane(out)
}

func newPane(answer []byte) (string, error) {
	var created struct {
		IDs []string `json:"block_ids"`
	}
	if err := json.Unmarshal(answer, &created); err != nil || len(created.IDs) == 0 {
		return "", errors.New("rex did not say which pane it opened")
	}
	return created.IDs[0], nil
}

func (c Client) Focus(ctx context.Context, pane string) error {
	_, err := c.run(ctx, "focus", "-s", pane, pane)
	return err
}

func (c Client) Output(ctx context.Context, pane string, size int) (string, error) {
	call := func(method string, args map[string]any, into any) error {
		request, err := json.Marshal(args)
		if err != nil {
			return err
		}
		out, err := c.run(ctx, "block", "call", "-s", pane, "-b", pane, method, string(request))
		if err != nil {
			return err
		}
		return json.Unmarshal(out, into)
	}
	var whole struct {
		Content string `json:"content"`
		ID      int    `json:"id"`
		Total   int    `json:"total"`
	}
	if err := call("format", map[string]any{"format": "vt", "unwrap": true, "max_bytes": size}, &whole); err != nil || whole.ID == 0 {
		return whole.Content, err
	}
	var end struct {
		Data string `json:"data"`
	}
	err := call("blob_read", map[string]any{"id": whole.ID, "offset": max(0, whole.Total-size/2), "max_bytes": size}, &end)
	return end.Data, err
}

func (c Client) Type(ctx context.Context, pane, text string) error {
	_, err := c.run(ctx, "send", "-s", pane, "-b", pane, "--", text)
	return err
}

func (c Client) Close(ctx context.Context, pane string) error {
	_, err := c.run(ctx, "block", "close", "-s", pane, pane)
	return err
}
