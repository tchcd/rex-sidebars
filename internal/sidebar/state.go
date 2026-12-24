package sidebar

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tchcd/rex-sidebars/internal/rex"
	"github.com/tchcd/rex-sidebars/internal/viewer"
)

// State files pass small values between the programs. Each belongs to a pane:
// "anchor" names the anchor pane of a sidebar or viewer, "repo" the repository
// that was last asked for beside an anchor pane, "view" what a viewer that is
// open should show next, and "opener" the pane to focus when a window closes.

const stateKept = 30 * 24 * time.Hour

func stateDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "rex-sidebars")
	return dir, os.MkdirAll(dir, 0o700)
}

func statePath(pane, name string) (string, error) {
	id := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-') {
			return r
		}
		return '_'
	}, pane)
	if id == "" {
		return "", errors.New("no pane")
	}
	dir, err := stateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, id+"."+name), nil
}

func writeState(pane, name, value string) error {
	path, err := statePath(pane, name)
	if err != nil {
		return err
	}
	return replaceFile(path, value, 0o600)
}

// A rename, so that nobody reads half of the file, and a link in its place is
// replaced, not followed.
func replaceFile(path, content string, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "new-*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if err = errors.Join(err, f.Chmod(mode), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func readState(pane, name string) (string, time.Time) {
	path, err := statePath(pane, name)
	if err != nil {
		return "", time.Time{}
	}
	// Both come from the same open file, as another may take its place.
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", time.Time{}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return "", time.Time{}
	}
	return string(data), info.ModTime()
}

func removeState(pane, name string) {
	if path, err := statePath(pane, name); err == nil {
		_ = os.Remove(path)
	}
}

func removeOldState() {
	dir, err := stateDir()
	if err != nil {
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > stateKept {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// The system releases the lock if this program dies.
func lockState(pane, name string) (unlock func(), err error) {
	path, err := statePath(pane, name)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return func() { _ = f.Close() }, nil
}

func askViewer(pane string, r viewer.Request) error {
	args := r.Args()
	for _, arg := range args {
		if !utf8.ValidString(arg) { // JSON cannot carry it
			return errors.New("this name is not valid UTF-8")
		}
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	return writeState(pane, "view", string(data))
}

func viewerRequests(pane string) func() (viewer.Request, bool) {
	var last time.Time
	return func() (viewer.Request, bool) {
		value, when := readState(pane, "view")
		if value == "" || when.Equal(last) {
			return viewer.Request{}, false
		}
		last = when
		var args []string
		if json.Unmarshal([]byte(value), &args) != nil {
			return viewer.Request{}, false
		}
		request, err := viewer.ParseRequest(args)
		return request, err == nil
	}
}

func findSidebar(panes []rex.Pane, name, anchor string) (rex.Pane, bool) {
	for _, p := range panes {
		if p.Label != name {
			continue
		}
		if of, _ := readState(p.ID, "anchor"); of == anchor {
			return p, true
		}
	}
	return rex.Pane{}, false
}
