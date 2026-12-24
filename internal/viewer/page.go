package viewer

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tchcd/rex-sidebars/internal/ui"
)

type page struct {
	message string
	lines   []line
	digits  int
	diff    bool

	top, left int
}

func (p *page) set(message string, lines []line) {
	p.message, p.lines = message, lines
	largest := 0
	for _, l := range lines {
		largest = max(largest, l.old, l.new)
	}
	p.digits = len(strconv.Itoa(largest))
}

func (p *page) scroll(delta, height int) {
	p.top = max(0, min(p.top+delta, len(p.lines)-max(1, height)))
}

func (p *page) scrollSideways(delta, width, height int) {
	if delta > 0 {
		end := p.left + width - p.gutter(width)
		wider := false
		for _, l := range p.visible(height) {
			wider = wider || l.widerThan(end)
		}
		if !wider {
			return
		}
	}
	p.left = max(0, p.left+delta)
}

func (p *page) reveal(m match, width, height int) {
	if m.line < p.top || m.line >= p.top+height {
		p.top = m.line - height/3
	}
	p.scroll(0, height)

	room := width - p.gutter(width)
	start, end := p.lines[m.line].column(m.start), p.lines[m.line].column(m.end)
	switch {
	case start > p.left && end < p.left+room, start == 0 && p.left == 0:
	case end < room:
		p.left = 0
	default:
		p.left = max(0, start-room/3)
	}
}

func (p *page) visible(height int) []line {
	top := min(p.top, len(p.lines))
	return p.lines[top:min(top+max(0, height), len(p.lines))]
}

func (p *page) fileLine(height int) int {
	for _, l := range p.visible(height) {
		if l.new > 0 {
			return l.new
		}
	}
	return 0
}

func (p *page) gutter(width int) int {
	cells := p.digits + 2
	if p.diff {
		cells += p.digits + 1
	}
	if width < 2*cells {
		return 0
	}
	return cells
}

func (p *page) render(width, height int, s search) []string {
	if len(p.lines) == 0 {
		return []string{"", " " + p.message}
	}
	gutter := p.gutter(width)
	rows := make([]string, 0, max(0, height))
	for i, l := range p.visible(height) {
		numbers := ""
		if gutter > 0 {
			numbers = ui.Gray.Render(p.numbers(l))
		}
		rows = append(rows, numbers+l.render(p.left, width-gutter, s.marks(p.top+i)))
	}
	return rows
}

func (p *page) numbers(l line) string {
	number := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", p.digits)
		}
		return fmt.Sprintf("%*d", p.digits, n)
	}
	if p.diff {
		return number(l.old) + " " + number(l.new) + "  "
	}
	return number(l.new) + "  "
}

func (p *page) position(height int) string {
	if len(p.lines) == 0 {
		return ""
	}
	return fmt.Sprintf("%d/%d", min(p.top+max(1, height), len(p.lines)), len(p.lines))
}
