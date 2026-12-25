package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const commandTimeout = 20 * time.Second

const maxOutput = 64 << 20

// The buffer is not embedded: its ReadFrom would get around the limit.
type output struct {
	buffer bytes.Buffer
	full   bool
}

func (o *output) Write(p []byte) (int, error) {
	if o.buffer.Len()+len(p) > maxOutput {
		o.full = true
		return 0, errors.New("too much output")
	}
	return o.buffer.Write(p)
}

func (o *output) String() string { return o.buffer.String() }

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, _, err := gitCode(ctx, dir, nil, args...)
	return out, err
}

func gitCode(ctx context.Context, dir string, env []string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	// Literal pathspecs keep a file named like a pattern from matching others.
	// fsmonitor is off because a repository's config can make it a program.
	full := append([]string{
		"--no-pager", "--literal-pathspecs",
		"-c", "core.quotepath=off",
		"-c", "core.fsmonitor=false",
		"-c", "color.ui=false", "-c", "color.diff=false",
		"-c", "diff.submodule=short", // others run git with the submodule's configuration
		"-c", "diff.autoRefreshIndex=false", // a plain diff would rewrite the index
		"-c", "log.showSignature=false",
	}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second // something it started may keep the pipes open
	// In a partial clone git would fetch what it lacks, unless told not to. An old
	// git does not know the first way to say so, but has no protocol to fetch with.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.Env = append(cmd.Env, env...)

	var stdout, stderr output
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if stdout.full || stderr.full {
		return "", -1, fmt.Errorf("git %s: more than %d MB of output", args[0], maxOutput>>20)
	}
	if err == nil {
		return stdout.String(), 0, nil
	}
	if ctx.Err() != nil {
		return "", -1, fmt.Errorf("git %s: %w", args[0], ctx.Err())
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		message, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if strings.Contains(stderr.String(), "lazy fetching disabled") {
			message = "this partial clone lacks some of the files"
		}
		if message == "" {
			message = err.Error()
		}
		return stdout.String(), exit.ExitCode(), fmt.Errorf("git %s: %s", args[0], message)
	}
	return "", -1, fmt.Errorf("run git: %w", err)
}
