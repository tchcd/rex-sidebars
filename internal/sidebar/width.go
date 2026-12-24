package sidebar

import (
	"context"
	"math"
	"time"

	"github.com/tchcd/rex-sidebars/internal/rex"
)

type place struct {
	side    string
	part    float64
	columns int
}

var places = map[string]place{
	FilesSidebar: {side: "left", part: 0.17, columns: 30},
	RepoSidebar:  {side: "right", part: 0.20, columns: 40},
}

const most = 1.0 / 3

func (p place) width(columns float64) float64 {
	width := p.part
	if columns > 0 {
		width = max(width, float64(p.columns)/columns)
	}
	return min(width, most)
}

type widths struct {
	rex    rex.Client
	anchor string
	tab    float64
	panes  map[string]sized
}

type sized struct {
	side  string
	width float64
}

func (e Env) readWidths(ctx context.Context, panes []rex.Pane, anchor string) (*widths, rex.Layout) {
	w := &widths{rex: e.rex, anchor: anchor, panes: map[string]sized{}}
	layout, err := e.rex.Layout(ctx, anchor)
	if err != nil {
		return w, layout
	}
	if columns, err := e.rex.Columns(ctx, anchor); err == nil && layout.Width(anchor) > 0 {
		w.tab = float64(columns) / layout.Width(anchor)
	}
	for name, place := range places {
		if open, ok := findSidebar(panes, name, anchor); ok && layout.Width(open.ID) > 0 {
			w.panes[open.ID] = sized{place.side, layout.Width(open.ID)}
		}
	}
	return w, layout
}

// With "Autobalance splits", which is on by default, Rex makes all panes of a
// tab equally wide just after one opens or closes. It does not say when it is
// done, so the widths are held for a moment.
func (w *widths) keep(ctx context.Context) {
	const (
		moment = 1500 * time.Millisecond
		every  = 60 * time.Millisecond
		near   = 0.005
	)
	for end := time.Now().Add(moment); len(w.panes) > 0 && time.Now().Before(end); time.Sleep(every) {
		// Moving one border may move the other pane's, so look again after each.
		for range w.panes {
			layout, err := w.rex.Layout(ctx, w.anchor)
			if err != nil {
				return
			}
			pane, far := "", near
			for id, want := range w.panes {
				now := layout.Width(id)
				if now == 0 {
					delete(w.panes, id)
				} else if off := math.Abs(now - want.width); off > far {
					pane, far = id, off
				}
			}
			if pane == "" {
				break
			}
			want := w.panes[pane]
			if w.rex.SetWidth(ctx, layout, pane, want.side, w.anchor, want.width) != nil {
				delete(w.panes, pane)
			}
		}
	}
}
