package sidebar

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tchcd/rex-sidebars/internal/rex"
	"github.com/tchcd/rex-sidebars/internal/ui"
)

const buttonWidth = 3

func (e Env) HeaderWidth(width int) int {
	if e.hasButton() {
		return max(0, width-buttonWidth)
	}
	return width
}

func (e Env) hasButton() bool { return e.anchor != "" && rex.CurrentPane() != "" }

type hideable struct {
	tea.Model
	arrow string
	width int
}

func newHideable(model tea.Model, side string) hideable {
	arrow := "«"
	if side == "right" {
		arrow = "»"
	}
	return hideable{Model: model, arrow: arrow}
}

func (h hideable) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h.width = msg.Width
	case tea.MouseClickMsg:
		if msg.Y == 0 && msg.X >= h.width-buttonWidth {
			if msg.Button == tea.MouseLeft {
				return h, tea.Quit
			}
			return h, nil
		}
	}
	var cmd tea.Cmd
	h.Model, cmd = h.Model.Update(msg)
	return h, cmd
}

func (h hideable) View() tea.View {
	view := h.Model.View()
	if h.width <= buttonWidth {
		return view
	}
	first, rest, more := strings.Cut(view.Content, "\n")
	view.Content = ansi.Truncate(first, h.width-buttonWidth, "") + ui.Bold.Render(" "+h.arrow+" ")
	if more {
		view.Content += "\n" + rest
	}
	return view
}
