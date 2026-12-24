package viewer

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	"github.com/tchcd/rex-sidebars/internal/git"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

type diffText struct {
	message string
	raw     string
	cut     bool
}

type diffMsg struct {
	request Request
	text    diffText
	same    bool
	lines   []line
}

func readDiff(r Request, last *diffText) diffMsg {
	text := fetchDiff(r)
	if last != nil && *last == text {
		return diffMsg{request: r, text: text, same: true}
	}
	msg := diffMsg{request: r, text: text, lines: parseDiff(text.raw)}
	if text.cut {
		msg.lines = append(msg.lines, line{}, line{text: "The rest is not shown, the diff is too long", style: ui.Yellow})
	}
	return msg
}

func fetchDiff(r Request) diffText {
	ctx := context.Background()
	var raw string
	var err error
	switch {
	case r.Commit != "":
		raw, err = git.CommitDiff(ctx, r.Root, r.Commit)
	case r.Base != "":
		raw, err = git.BranchDiff(ctx, r.Root, r.Base, cmp.Or(r.Tip, "HEAD"), r.Change())
	default:
		if r.Untracked {
			if _, v := inspect(r); v.problem != "" {
				return diffText{message: v.problem}
			}
		}
		raw, err = git.WorktreeDiff(ctx, r.Root, r.Change())
	}
	switch {
	case err != nil && git.Top(ctx, r.Root) == "":
		return diffText{message: "Not in a git repository"}
	case err != nil:
		return diffText{message: ui.Clean(err.Error())}
	case raw != "":
		raw, cut := cutLines(raw, maxSize, maxLines)
		return diffText{raw: raw, cut: cut}
	}
	if _, v := inspect(r); v.missing {
		return diffText{message: "This file does not exist"}
	}
	return diffText{message: "No changes"}
}

func cutLines(text string, size, lines int) (string, bool) {
	end := 0
	for range lines {
		next := strings.IndexByte(text[end:], '\n')
		if next < 0 {
			end = len(text)
			break
		}
		end += next + 1
	}
	end = min(end, size)
	if end == len(text) {
		return text, false
	}
	text = text[:end]
	if end := strings.LastIndexByte(text, '\n'); end >= 0 {
		text = text[:end+1]
	}
	return strings.Clone(text), true // so that the rest can be freed
}

func parseDiff(raw string) []line {
	var lines []line
	var h hunk
	header := false
	for _, text := range splitLines(raw) {
		// Only the counts of a hunk tell its lines from headers: a removed
		// line can read "--- a".
		if h.open() {
			lines = append(lines, h.line(text))
			continue
		}
		if next, ok := parseHunk(text); ok {
			h, header = next, false
			lines = append(lines, line{text: sanitize(text), style: ui.Cyan})
			continue
		}
		if strings.HasPrefix(text, "diff --") {
			header = true
			lines = append(lines, line{text: sanitize(text), style: ui.Bold})
			continue
		}
		if header && (strings.HasPrefix(text, "index ") || strings.HasPrefix(text, "--- ") || strings.HasPrefix(text, "+++ ")) {
			continue
		}
		lines = append(lines, aside(sanitize(text), header))
	}
	return lines
}

func aside(text string, header bool) line {
	l := line{text: text}
	switch {
	case header, text == "---", strings.HasPrefix(text, `\`):
		l.style = ui.Gray
	case strings.HasPrefix(text, "commit "):
		l.style = ui.Yellow
	case strings.HasPrefix(text, " ") && !strings.HasPrefix(text, "    ") && strings.Contains(text, " | "):
		plus := len(strings.TrimRight(text, "+-"))
		minus := len(strings.TrimRight(text, "-"))
		l.spans = []span{{plus, ui.Plain}, {minus, ui.Green}, {len(text), ui.Red}}
	}
	return l
}

// The hunks of a merge have an old side for every parent.
type hunk struct {
	oldLeft           []int
	newLeft           int
	oldNumber, number int
}

func parseHunk(text string) (hunk, bool) {
	parents := len(text) - len(strings.TrimLeft(text, "@")) - 1
	fields := strings.Fields(text)
	if parents < 1 || len(fields) < parents+3 {
		return hunk{}, false
	}
	var h hunk
	for i, field := range fields[1 : parents+2] {
		sign := "-"
		if i == parents {
			sign = "+"
		}
		start, count, ok := parseRange(field, sign)
		if !ok {
			return hunk{}, false
		}
		if i == parents {
			h.number, h.newLeft = start, count
			continue
		}
		if i == 0 {
			h.oldNumber = start
		}
		h.oldLeft = append(h.oldLeft, count)
	}
	return h, true
}

func parseRange(field, sign string) (start, count int, ok bool) {
	field, ok = strings.CutPrefix(field, sign)
	if !ok {
		return 0, 0, false
	}
	first, rest, counted := strings.Cut(field, ",")
	start, err := strconv.Atoi(first)
	if err != nil {
		return 0, 0, false
	}
	if !counted {
		return start, 1, true
	}
	count, err = strconv.Atoi(rest)
	return start, count, err == nil
}

func (h *hunk) open() bool {
	for _, left := range h.oldLeft {
		if left > 0 {
			return true
		}
	}
	return h.newLeft > 0
}

func (h *hunk) line(raw string) line {
	if strings.HasPrefix(raw, `\`) {
		return line{text: sanitize(raw), style: ui.Gray}
	}
	// One sign for each parent. Git may leave them out of an empty line.
	parents := len(h.oldLeft)
	signs, content := strings.Repeat(" ", parents), ""
	if len(raw) >= parents {
		signs, content = raw[:parents], raw[parents:]
	}
	removed := strings.Contains(signs, "-")
	l := line{text: sanitize(signs) + sanitize(content)}
	for i, sign := range []byte(signs) {
		if sign == '-' || sign == ' ' && !removed {
			h.oldLeft[i]--
			if i == 0 {
				l.old = h.oldNumber
				h.oldNumber++
			}
		}
	}
	switch {
	case removed:
		l.style = ui.Red
		return l
	case strings.Contains(signs, "+"):
		l.style = ui.Green
	}
	l.new = h.number
	h.number++
	h.newLeft--
	return l
}
