package sidebar

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/tchcd/rex-sidebars/internal/uitest"
)

type page struct{ clicked string }

func (p page) Init() tea.Cmd { return nil }
func (p page) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.MouseClickMsg); ok {
		p.clicked += "!"
	}
	return p, nil
}
func (p page) View() tea.View { return tea.NewView("header header header\nclicked" + p.clicked) }

func TestHideButton(t *testing.T) {
	s := uitest.New(t, newHideable(page{}, "right"), 20, 5)
	s.WaitFor("header header hea »\nclicked")
	s.Click(5, 0)
	s.Click(18, 1)
	s.WaitFor("clicked!!")
	s.Click(18, 0)
	s.WaitQuit()
}
