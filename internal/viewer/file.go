package viewer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const (
	maxSize    = 2 << 20
	maxLines   = 200_000
	binaryHead = 8000 // how far to look for a NUL byte, as git does

	// How long a file waits for its colors before it is shown without them, so
	// that a small one does not flicker.
	highlightPatience = 100 * time.Millisecond
)

type version struct {
	missing  bool
	problem  string
	mode     fs.FileMode
	size     int64
	modified int64
	blob     string
}

type fileMsg struct {
	request Request
	version version
	same    bool
	message string
	lines   []line
	colors  <-chan [][]span
}

type colorsMsg struct {
	lines []line
	spans [][]span
}

func readFile(r Request, last *version) fileMsg {
	path, v := inspect(r)
	if last != nil && *last == v {
		return fileMsg{request: r, version: v, same: true}
	}
	msg := fileMsg{request: r, version: v}
	if v.missing {
		msg.message = "This file does not exist"
		return msg
	}
	if v.problem != "" {
		msg.message = v.problem
		return msg
	}
	text, problem := "", ""
	if v.blob != "" {
		text, problem = readBlob(r.Root, v.blob)
	} else {
		text, problem = readText(r.Root, path)
	}
	if problem != "" {
		msg.message = problem
		return msg
	}
	for i, raw := range splitLines(text) {
		msg.lines = append(msg.lines, line{new: i + 1, text: sanitize(raw)})
	}
	colors := highlight(r.Path, msg.lines)
	select {
	case spans := <-colors:
		paint(msg.lines, spans)
	case <-time.After(highlightPatience):
		msg.colors = colors
	}
	return msg
}

// The file is not opened here, because opening a pipe or a device can block.
func inspect(r Request) (string, version) {
	problem := func(format string, args ...any) (string, version) {
		return "", version{problem: ui.Clean(fmt.Sprintf(format, args...))}
	}
	if r.Tip != "" {
		blob, err := git.FindBlob(context.Background(), r.Root, r.Tip, r.Path)
		switch {
		case err != nil:
			return problem("%v", err)
		case blob.Hash == "":
			return "", version{missing: true}
		case !blob.Regular:
			return problem("Not a regular file")
		case blob.Size > maxSize:
			return problem("Not shown, the file is over 2 MB")
		}
		return "", version{blob: blob.Hash}
	}
	path, err := filepath.EvalSymlinks(r.File())
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		if target, err := os.Readlink(r.File()); err == nil {
			return problem("A broken link to %s", target)
		}
		return "", version{missing: true}
	}
	if err != nil {
		return problem("%v", err)
	}
	root, err := filepath.EvalSymlinks(r.Root)
	if err != nil {
		return problem("%v", err)
	}
	inside, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(inside) {
		return problem("Not shown, it leads out of the folder: %s", path)
	}
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return problem("%v", err)
	case info.IsDir():
		return problem("This is a folder")
	case !info.Mode().IsRegular():
		return problem("Not a regular file")
	case info.Size() > maxSize:
		return problem("Not shown, the file is over 2 MB")
	}
	return inside, version{mode: info.Mode(), size: info.Size(), modified: info.ModTime().UnixNano()}
}

// The file may be another one than inspect saw, so it is opened in a way that
// can neither leave the root nor block.
func readText(root, path string) (text, problem string) {
	folder, err := os.OpenRoot(root)
	if err != nil {
		return "", ui.Clean(err.Error())
	}
	defer func() { _ = folder.Close() }()
	f, err := folder.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", ui.Clean(err.Error())
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", "Not a regular file"
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSize))
	if err != nil {
		return "", ui.Clean(err.Error())
	}
	return checkText(data)
}

func readBlob(root, hash string) (text, problem string) {
	data, err := git.ReadBlob(context.Background(), root, hash)
	if err != nil {
		return "", ui.Clean(err.Error())
	}
	return checkText([]byte(data))
}

func checkText(data []byte) (text, problem string) {
	switch {
	case len(data) == 0:
		return "", "This file is empty"
	case bytes.IndexByte(data[:min(len(data), binaryHead)], 0) >= 0:
		return "", "Not shown, this is a binary file"
	case bytes.Count(data, []byte("\n")) > maxLines:
		return "", "Not shown, the file has over 200,000 lines"
	}
	return strings.TrimPrefix(string(data), "\uFEFF"), ""
}

func awaitColors(msg fileMsg) tea.Cmd {
	if msg.colors == nil {
		return nil
	}
	return func() tea.Msg { return colorsMsg{lines: msg.lines, spans: <-msg.colors} }
}

func paint(lines []line, spans [][]span) {
	for i := range spans {
		lines[i].spans = spans[i]
	}
}
