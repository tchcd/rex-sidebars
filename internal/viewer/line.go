package viewer

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/tchcd/rex-sidebars/internal/ui"
)

const tabWidth = 4

type line struct {
	old, new int
	text     string
	style    ui.Style
	spans    []span
}

type span struct {
	end   int
	style ui.Style
}

type mark struct {
	start, end int
	style      ui.Style
}

func sanitize(raw string) string {
	raw = strings.TrimSuffix(raw, "\r")
	if !strings.Contains(raw, "\t") {
		return ui.Clean(raw)
	}
	var b strings.Builder
	column := 0
	for i, part := range strings.Split(raw, "\t") {
		if i > 0 {
			pad := tabWidth - column%tabWidth
			b.WriteString(strings.Repeat(" ", pad))
			column += pad
		}
		part = ui.Clean(part)
		b.WriteString(part)
		column += ui.Width(part)
	}
	return b.String()
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func character(text string) (size, width int) {
	// ASCII is nearly everything in code, and long lines are walked for every
	// frame. The next byte may start a combining mark.
	if text[0] >= ' ' && text[0] < 0x7f && (len(text) == 1 || text[1] < utf8.RuneSelf) {
		return 1, 1
	}
	first, width := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
	return len(first), width
}

func (l line) column(offset int) int {
	column := 0
	for at := 0; at < min(offset, len(l.text)); {
		size, width := character(l.text[at:])
		at += size
		column += width
	}
	return column
}

func (l line) widerThan(cells int) bool {
	column := 0
	for at := 0; at < len(l.text) && column <= cells; {
		size, width := character(l.text[at:])
		at += size
		column += width
	}
	return column > cells
}

type cell struct {
	text  string
	style ui.Style
}

func (l line) render(left, width int, marks []mark) string {
	if width <= 0 {
		return ""
	}
	cells := make([]cell, width)
	for i := range cells {
		cells[i].text = " "
	}
	spans, more := l.spans, false
	for at, column := 0, 0; at < len(l.text); {
		size, wide := character(l.text[at:])
		if column+wide > left+width {
			more = true
			break
		}
		if i := column - left; i >= 0 && wide > 0 {
			for len(spans) > 0 && spans[0].end <= at {
				spans = spans[1:]
			}
			for len(marks) > 0 && marks[0].end <= at {
				marks = marks[1:]
			}
			style := l.style
			if len(spans) > 0 {
				style = spans[0].style
			}
			if len(marks) > 0 && marks[0].start <= at {
				style = marks[0].style
			}
			for j := range wide {
				cells[i+j] = cell{style: style}
			}
			cells[i].text = l.text[at : at+size]
		}
		at += size
		column += wide
	}
	if left > 0 && l.text != "" {
		if width > 1 && cells[1].text == "" {
			cells[1].text = " "
		}
		cells[0] = cell{"‹", ui.Gray}
	}
	if more {
		if width > 1 && cells[width-1].text == "" {
			cells[width-2].text = " "
		}
		cells[width-1] = cell{"›", ui.Gray}
	}
	return join(cells)
}

func join(cells []cell) string {
	var out, run strings.Builder
	for i, c := range cells {
		run.WriteString(c.text)
		if i+1 == len(cells) || cells[i+1].style != c.style {
			out.WriteString(c.style.Render(run.String()))
			run.Reset()
		}
	}
	return out.String()
}
