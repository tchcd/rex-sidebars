package rex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

type Layout struct {
	node *node
}

type node struct {
	Rect  [4]float64 `json:"rect"` // left, top, width and height, in parts of the tab
	Pane  string     `json:"block_id"`
	Split *struct {
		Direction string `json:"direction"`
		Before    node   `json:"before"`
		After     node   `json:"after"`
	} `json:"split"`
}

func (n *node) find(pane string) *node {
	switch {
	case n == nil:
		return nil
	case n.Split == nil:
		if n.Pane == pane {
			return n
		}
		return nil
	}
	if found := n.Split.Before.find(pane); found != nil {
		return found
	}
	return n.Split.After.find(pane)
}

func (n *node) between(left, right string) *node {
	if n == nil || n.Split == nil {
		return nil
	}
	for _, part := range []*node{&n.Split.Before, &n.Split.After} {
		if found := part.between(left, right); found != nil {
			return found
		}
	}
	if n.Split.Direction == "horizontal" && n.Split.Before.find(left) != nil && n.Split.After.find(right) != nil {
		return n
	}
	return nil
}

func (c Client) Layout(ctx context.Context, pane string) (Layout, error) {
	out, err := c.run(ctx, "api", "call", "-s", pane, "session.view")
	if err != nil {
		return Layout{}, err
	}
	var view struct {
		Windows []struct {
			Layers []struct {
				Layout *node `json:"layout"`
			} `json:"layers"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(out, &view); err != nil {
		return Layout{}, fmt.Errorf("read rex's layout: %w", err)
	}
	for _, window := range view.Windows {
		for _, layer := range window.Layers {
			if layer.Layout.find(pane) != nil {
				return Layout{layer.Layout}, nil
			}
		}
	}
	return Layout{}, errors.New("the pane is in no tab")
}

func (l Layout) Width(pane string) float64 {
	if n := l.node.find(pane); n != nil {
		return n.Rect[2]
	}
	return 0
}

func (c Client) SetWidth(ctx context.Context, l Layout, pane, side, beside string, width float64) error {
	left, right := pane, beside
	if side == "right" {
		left, right = beside, pane
	}
	split := l.node.between(left, right)
	if split == nil || split.Rect[2] <= width {
		return errors.New("there is no border to move")
	}
	ratio := width / split.Rect[2]
	if side == "right" {
		ratio = 1 - ratio
	}
	request, err := json.Marshal(map[string]any{
		"direction": "horizontal", "before_block_id": left, "after_block_id": right, "ratio": ratio,
	})
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "api", "call", "-s", pane, "session.resize_pane", string(request))
	return err
}

func (c Client) Columns(ctx context.Context, pane string) (int, error) {
	out, err := c.run(ctx, "block", "call", "-s", pane, "-b", pane, "size")
	if err != nil {
		return 0, err
	}
	var size struct {
		Columns int `json:"columns"`
	}
	if err := json.Unmarshal(out, &size); err != nil {
		return 0, fmt.Errorf("read the pane's size: %w", err)
	}
	return size.Columns, nil
}
