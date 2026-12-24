package ui

type List struct {
	Cursor int
	Offset int
}

func (l *List) Move(key string, count, height int) bool {
	switch key {
	case "up":
		l.Cursor--
	case "down":
		l.Cursor++
	case "pgup":
		l.Cursor -= max(1, height-1)
	case "pgdown":
		l.Cursor += max(1, height-1)
	case "home":
		l.Cursor = 0
	case "end":
		l.Cursor = count - 1
	default:
		return false
	}
	l.Reveal(count, height)
	return true
}

func (l *List) Reveal(count, height int) {
	l.Cursor = max(0, min(l.Cursor, count-1))
	if l.Cursor < l.Offset {
		l.Offset = l.Cursor
	}
	if height > 0 && l.Cursor >= l.Offset+height {
		l.Offset = l.Cursor - height + 1
	}
	l.Offset = max(0, min(l.Offset, count-height))
}

func (l *List) Scroll(delta, count, height int) {
	l.Offset = max(0, min(l.Offset+delta, count-height))
}
