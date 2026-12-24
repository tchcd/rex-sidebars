package viewer

import (
	"slices"
	"testing"
)

func TestEditorCommand(t *testing.T) {
	tests := []struct {
		editor []string
		line   int
		want   []string
	}{
		{[]string{"vi"}, 12, []string{"vi", "+12", "/r/a b.go"}},
		{[]string{"/usr/bin/nvim", "-R"}, 3, []string{"/usr/bin/nvim", "-R", "+3", "/r/a b.go"}},
		{[]string{"nano"}, 0, []string{"nano", "/r/a b.go"}},
		{[]string{"code", "--wait"}, 12, []string{"code", "--wait", "/r/a b.go"}},
	}
	for _, tt := range tests {
		if got := editorCommand(tt.editor, "/r/a b.go", tt.line); !slices.Equal(got, tt.want) {
			t.Errorf("editorCommand(%q, %d) = %q, want %q", tt.editor, tt.line, got, tt.want)
		}
	}
}

func TestFileLine(t *testing.T) {
	p := page{top: 1, lines: []line{{new: 1}, {old: 2}, {new: 2}, {new: 3}}}
	if got := p.fileLine(3); got != 2 {
		t.Errorf("fileLine = %d, want 2", got)
	}
	if got := p.fileLine(1); got != 0 {
		t.Errorf("fileLine = %d with only a removed line, want 0", got)
	}
}
