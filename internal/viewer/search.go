package viewer

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tchcd/rex-sidebars/internal/ui"
)

const (
	matchStyle   ui.Style = "4;33"
	currentStyle ui.Style = "1;7;33"
)

type match struct {
	line       int
	start, end int
}

type search struct {
	open    bool
	query   string
	matches []match
	current int
}

func (s *search) find(lines []line, from match) {
	s.matches, s.current = nil, 0
	if s.query == "" {
		return
	}
	query, fold := s.query, !strings.ContainsFunc(s.query, unicode.IsUpper)
	if fold {
		query = lower(query)
	}
	for i, l := range lines {
		text := l.text
		if fold {
			text = lower(text)
		}
		for at := 0; ; {
			found := strings.Index(text[at:], query)
			if found < 0 {
				break
			}
			start := at + found
			at = start + len(query)
			s.matches = append(s.matches, match{line: i, start: start, end: at})
		}
	}
	s.current = sort.Search(len(s.matches), func(i int) bool {
		m := s.matches[i]
		return m.line > from.line || m.line == from.line && m.start >= from.start
	})
	if s.current == len(s.matches) {
		s.current = 0
	}
}

func (s *search) step(delta int) {
	if n := len(s.matches); n > 0 {
		s.current = (s.current + delta + n) % n
	}
}

func (s *search) selected() (match, bool) {
	if len(s.matches) == 0 {
		return match{}, false
	}
	return s.matches[s.current], true
}

func (s *search) marks(number int) []mark {
	first := sort.Search(len(s.matches), func(i int) bool { return s.matches[i].line >= number })
	var marks []mark
	for i := first; i < len(s.matches) && s.matches[i].line == number; i++ {
		style := matchStyle
		if i == s.current {
			style = currentStyle
		}
		marks = append(marks, mark{start: s.matches[i].start, end: s.matches[i].end, style: style})
	}
	return marks
}

func (s *search) render(width int) string {
	count := ""
	switch {
	case len(s.matches) > 0:
		count = fmt.Sprintf("%d/%d ", s.current+1, len(s.matches))
	case s.query != "":
		count = ui.Red.Render("no matches ")
	}
	const label = " Find: "
	room := width - ui.Width(label) - ui.Width(count) - 2
	return ui.Between(ui.Cyan.Render(label)+keepEnd(s.query, room)+ui.Reverse.Render(" "), count, width)
}

// Keeps every byte offset, so it leaves alone the few letters whose lower case
// has another length.
func lower(text string) string {
	return strings.Map(func(r rune) rune {
		if l := unicode.ToLower(r); utf8.RuneLen(l) == utf8.RuneLen(r) {
			return l
		}
		return r
	}, text)
}
