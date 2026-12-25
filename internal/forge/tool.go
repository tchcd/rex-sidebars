package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const commandTimeout = 15 * time.Second

type tool struct {
	forge Forge
	name  string
	dir   string
	host  string
}

// Glab reads settings from the repository it is started in. They can name
// another server, which would then get the user's login, so glab starts outside
// and is told the project.
func newTool(f Forge, root, host string) tool {
	if f == GitLab {
		return tool{forge: f, name: "glab", dir: "/", host: host}
	}
	return tool{forge: f, name: "gh", dir: root, host: host}
}

func (t tool) installed() bool {
	_, err := exec.LookPath(t.name)
	return err == nil
}

func (t tool) fail(reason Reason, detail string) *Error {
	return &Error{Reason: reason, Forge: t.forge, Tool: t.name, Host: t.host, Detail: detail}
}

func chooseTool(ctx context.Context, root, host string) (tool, error) {
	gh, glab := newTool(GitHub, root, host), newTool(GitLab, root, host)
	switch {
	case host == "":
		return tool{}, &Error{Reason: Unsupported}
	case host == "github.com" || strings.HasSuffix(host, ".ghe.com"):
		return gh, gh.need()
	case strings.Contains(host, "gitlab"):
		return glab, glab.need()
	}

	if !gh.installed() && !glab.installed() {
		return tool{}, &Error{Reason: NotInstalled, Host: host}
	}
	var silent *tool
	for _, t := range []tool{gh, glab} {
		if !t.installed() {
			continue
		}
		_, err := t.run(ctx, "auth", "status", "--hostname="+host)
		if err == nil {
			return t, nil
		}
		if silent == nil && ReasonOf(err) == NoAnswer {
			silent = &t
		}
	}
	if silent != nil {
		return tool{}, silent.fail(NoAnswer, "")
	}
	return tool{}, &Error{Reason: Unsupported, Host: host}
}

func (t tool) need() error {
	if !t.installed() {
		return t.fail(NotInstalled, "")
	}
	return nil
}

func (t tool) read(ctx context.Context, into any, args ...string) error {
	out, err := t.run(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, into); err != nil {
		return t.fail(Failed, "the answer is not the JSON we expect")
	}
	return nil
}

func (t tool) run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.name, args...)
	cmd.Dir = t.dir
	cmd.WaitDelay = time.Second // something it started may keep the pipes open
	cmd.Env = append(os.Environ(), "NO_COLOR=1",
		"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_TELEMETRY=0",
		"GLAB_NO_PROMPT=1", "GLAB_CHECK_UPDATE=false", "GLAB_SEND_TELEMETRY=false",
		"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	// The git they start should not run a program the repository names.
	count, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	cmd.Env = append(cmd.Env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", count+1),
		fmt.Sprintf("GIT_CONFIG_KEY_%d=core.fsmonitor", count), fmt.Sprintf("GIT_CONFIG_VALUE_%d=false", count))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	if ctx.Err() != nil {
		return nil, t.fail(NoAnswer, "")
	}
	said := message(stdout.Bytes(), stderr.String())
	if said == "" {
		said = err.Error()
	}
	return nil, t.fail(classify(cmd.ProcessState.ExitCode(), stderr.String()+said), firstLine(said))
}

// With JSON output glab wraps its message in JSON, which is easier to read than
// the decorated text it also prints.
func message(stdout []byte, stderr string) string {
	var wrapped struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(stdout, &wrapped) == nil && wrapped.Error.Message != "" {
		return wrapped.Error.Message
	}
	return strings.TrimSpace(stderr)
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(line)
}

// The tools have no error codes for these, apart from gh's 4 for a missing
// login, so their words have to do.
var (
	silence = regexp.MustCompile(`(?i)error connecting to|dial tcp|timeout|timed out|deadline exceeded|connection reset|unexpected EOF|(HTTP |: )50[234]\b`)
	noLogin = regexp.MustCompile(`(?i)auth login|401 unauthorized|(HTTP |: )401\b|invalid_grant`)
)

func classify(exitCode int, said string) Reason {
	switch {
	case silence.MatchString(said):
		return NoAnswer
	case exitCode == 4 || noLogin.MatchString(said):
		return NotLoggedIn
	default:
		return Failed
	}
}
