package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Empty for plain text, which must never run a command: it may have been meant
// for the agent.
func Key(msg tea.KeyPressMsg) string {
	key := msg.Key()
	switch name := key.Keystroke(); name {
	case "up", "down", "left", "right", "enter", "tab", "esc", "backspace",
		"pgup", "pgdown", "home", "end", "ctrl+c":
		return name
	}
	// Alt stands in for Control, for those whose terminal passes it on.
	mod := key.Mod &^ (tea.ModCapsLock | tea.ModNumLock)
	if mod != tea.ModCtrl && mod != tea.ModAlt {
		return ""
	}
	letter := key.Code
	// In a layout without Latin letters, the terminal may say which key it is
	// on a US keyboard.
	if key.BaseCode != 0 && (letter < 'a' || letter > 'z') {
		letter = key.BaseCode
	}
	if latin, ok := cyrillic[letter]; ok {
		letter = latin
	}
	if letter == '/' || letter == '_' { // older terminals send the same for both
		return "ctrl+/"
	}
	if letter < 'a' || letter > 'z' {
		return ""
	}
	if letter == 'c' && mod == tea.ModAlt {
		return ""
	}
	return "ctrl+" + string(letter)
}

func Text(msg tea.KeyPressMsg) string {
	if key := msg.Key(); key.Mod&(tea.ModAlt|tea.ModCtrl|tea.ModSuper|tea.ModMeta) == 0 {
		return Clean(key.Text)
	}
	return ""
}

// For terminals that do not report which key it is.
var cyrillic = func() map[rune]rune {
	const from, to = "йцукенгшщзфывапролдячсмить", "qwertyuiopasdfghjklzxcvbnm"
	latin := []rune(to)
	m := make(map[rune]rune, len(latin))
	for i, r := range []rune(from) {
		m[r] = latin[i]
	}
	return m
}()

func Help(pairs [][2]string) []string {
	widest := 0
	for _, p := range pairs {
		widest = max(widest, Width(p[0]))
	}
	lines := make([]string, 0, len(pairs))
	for _, p := range pairs {
		lines = append(lines, " "+Cyan.Render(p[0])+strings.Repeat(" ", widest-Width(p[0])+2)+p[1])
	}
	return lines
}
