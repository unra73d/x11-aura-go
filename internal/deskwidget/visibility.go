package deskwidget

import (
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

// visEnv is what visibility needs that is the same for all the widgets at one moment.
type visEnv struct {
	locked bool
	screen bool
}

func (v *view) env() visEnv {
	return visEnv{
		locked: v.locked != nil && v.locked(),
		screen: ui.ScreenOn(v.x),
	}
}

// uncovered reports whether some part of the widget's content is visible.
func (v *view) uncovered(it *item) bool {
	if it.win == nil || it.win.at.Empty() {
		return false
	}
	for _, r := range v.x.Uncovered(it.win.at) {
		if !r.Empty() {
			return true
		}
	}
	return false
}

// updateVisible updates whether the widget is seen and tells the host. It returns true when
// the widget has just become visible and has to draw.
func (v *view) updateVisible(it *item) bool {
	return v.updateVisibleEnv(it, v.env())
}

func (v *view) updateVisibleEnv(it *item, env visEnv) bool {
	fits := it.widthSet && it.mon != nil && v.composited && it.err == ""
	vis := fits && !env.locked && env.screen && v.uncovered(it)
	if !fits {
		v.hide(it)
	}
	was := it.visible
	if was == vis {
		return false
	}
	it.visible = vis
	widget.Shared().SetVisible(it.copy, vis)
	if !vis {
		it.dirty = false
		return false
	}
	return true
}

func (v *view) syncVisible() {
	env := v.env()
	for _, it := range v.items {
		if v.updateVisibleEnv(it, env) {
			v.requestDraw(it)
		}
	}
	v.syncCloseButtons()
}
