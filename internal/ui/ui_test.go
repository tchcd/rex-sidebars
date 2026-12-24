package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestKey(t *testing.T) {
	tests := []struct {
		name string
		key  tea.Key
		want string
		text string
	}{
		{"arrow", tea.Key{Code: tea.KeyUp}, "up", ""},
		{"enter", tea.Key{Code: tea.KeyEnter}, "enter", ""},
		{"letter", tea.Key{Code: 'd', Text: "d"}, "", "d"},
		{"space", tea.Key{Code: tea.KeySpace, Text: " "}, "", " "},
		{"command", tea.Key{Code: 'd', Mod: tea.ModAlt}, "ctrl+d", ""},
		{"command with caps lock", tea.Key{Code: 'd', Mod: tea.ModAlt | tea.ModCapsLock}, "ctrl+d", ""},
		{"russian layout", tea.Key{Code: 'в', Mod: tea.ModAlt}, "ctrl+d", ""},
		{"any layout, key reported", tea.Key{Code: 'δ', BaseCode: 'd', Mod: tea.ModAlt}, "ctrl+d", ""},
		{"another Latin layout", tea.Key{Code: 'a', BaseCode: 'q', Mod: tea.ModAlt}, "ctrl+a", ""},
		{"Control", tea.Key{Code: 'd', Mod: tea.ModCtrl}, "ctrl+d", ""},
		{"Control in the russian layout", tea.Key{Code: 'р', Mod: tea.ModCtrl}, "ctrl+h", ""},
		{"question mark", tea.Key{Code: '/', Mod: tea.ModShift, Text: "?"}, "", "?"},
		{"help", tea.Key{Code: '/', Mod: tea.ModCtrl}, "ctrl+/", ""},
		{"help in the russian layout", tea.Key{Code: '.', BaseCode: '/', Mod: tea.ModCtrl}, "ctrl+/", ""},
		{"help in an older terminal", tea.Key{Code: '_', Mod: tea.ModCtrl}, "ctrl+/", ""},
		{"Alt+C is not Control-C", tea.Key{Code: 'c', Mod: tea.ModAlt}, "", ""},
		{"other modifiers", tea.Key{Code: 'd', Mod: tea.ModAlt | tea.ModCtrl}, "", ""},
	}
	for _, tt := range tests {
		msg := tea.KeyPressMsg(tt.key)
		if got := Key(msg); got != tt.want {
			t.Errorf("%s: Key = %q, want %q", tt.name, got, tt.want)
		}
		if got := Text(msg); got != tt.text {
			t.Errorf("%s: Text = %q, want %q", tt.name, got, tt.text)
		}
	}
}

func TestCleanStopsEscapes(t *testing.T) {
	if got := Clean("a\x1b[31mb\nc\u202e"); got != "a\uFFFD[31mb\uFFFDc\uFFFD" {
		t.Errorf("Clean = %q", got)
	}
}

func TestFitCountsCells(t *testing.T) {
	for _, text := range []string{"", "short", "a much longer line", "日本語のファイル名", Red.Render("styled and long")} {
		if got := Width(Fit(text, 9)); got != 9 {
			t.Errorf("Fit(%q) is %d cells wide", text, got)
		}
	}
	if got := Between("a long left side", "right", 12); Width(got) != 12 {
		t.Errorf("Between = %q", got)
	}
}

func TestListStaysInside(t *testing.T) {
	var l List
	for range 9 {
		l.Move("down", 5, 3)
	}
	if l.Cursor != 4 || l.Offset != 2 {
		t.Errorf("after moving down: %+v", l)
	}
	l.Reveal(1, 3)
	if l.Cursor != 0 || l.Offset != 0 {
		t.Errorf("after shrinking: %+v", l)
	}
	l.Reveal(0, 3)
	if l.Cursor != 0 {
		t.Errorf("empty list: %+v", l)
	}
}

func TestAgo(t *testing.T) {
	now := time.Now()
	for d, want := range map[time.Duration]string{time.Second: "now", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 50 * time.Hour: "2d"} {
		if got := Ago(now.Add(-d), now); got != want {
			t.Errorf("Ago(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestSelectedRowKeepsItsColors(t *testing.T) {
	row := Row(Yellow.Render("name")+" "+Gray.Render("branch"), 14, true, true)
	if want := "\x1b[7m\x1b[33mname\x1b[m\x1b[7m branch\x1b[m\x1b[7m   \x1b[m"; row != want {
		t.Errorf("Row = %q, want %q", row, want)
	}
}
