package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// spec: desktop-widgets/edit
func TestDesktopWidgetsDrag(t *testing.T) {
	d := start(t, widgets("deskred", "deskblank"), config("session", "dock = false\npanel = false\n"))

	fake := func(kind, detail byte, p image.Point) {
		d.must(xtest.FakeInputChecked(d.X.Conn, kind, detail, 0, d.X.Root, int16(p.X), int16(p.Y), 0).Check())
		time.Sleep(10 * time.Millisecond)
	}
	press := func(p image.Point) {
		fake(xproto.MotionNotify, 0, p)
		time.Sleep(30 * time.Millisecond)
		fake(xproto.ButtonPress, 1, p)
		time.Sleep(80 * time.Millisecond)
	}
	move := func(from, to image.Point, steps int) {
		for i := 1; i <= steps; i++ {
			fake(xproto.MotionNotify, 0, from.Add(to.Sub(from).Mul(i).Div(steps)))
		}
	}
	release := func(p image.Point) {
		fake(xproto.MotionNotify, 0, p)
		time.Sleep(50 * time.Millisecond)
		fake(xproto.ButtonRelease, 1, p)
		time.Sleep(80 * time.Millisecond)
	}
	absInt := func(n int) int {
		if n < 0 {
			return -n
		}
		return n
	}
	near := func(a, b image.Point, tol int) bool {
		return absInt(a.X-b.X) <= tol && absInt(a.Y-b.Y) <= tol
	}
	waitPatch := func(want image.Point) image.Rectangle {
		return waitFor(d, fmt.Sprintf("the red widget top-left near %v", want), func() (image.Rectangle, string, bool) {
			r, ok := d.deskContent("red")
			if !ok {
				return image.Rectangle{}, "no red patch", false
			}
			if !near(r.Min, want, 2) {
				return image.Rectangle{}, fmt.Sprintf("%v with top-left %v", r, r.Min), false
			}
			return r, "", true
		})
	}

	// A placed solid-red desktop widget at A and a transparent dot widget elsewhere.
	atA := image.Pt(300, 220)
	addDesktopWidget(d, "Desk Red", atA)
	startRect := d.deskColour("red").wait()
	blankAt := image.Pt(900, 120)
	addDesktopWidget(d, widgetTitle(d, "deskblank"), blankAt)
	blankBox := dotsContentBox(d, "blue")

	d.step("In the normal mode, a drag does not move a widget and a right click offers Edit.")
	// Normal mode: a drag on the widget moves nothing.
	drag(d, mid(startRect), mid(startRect).Add(image.Pt(220, 120)))
	time.Sleep(400 * time.Millisecond)
	if got, ok := d.deskContent("red"); !ok || absInt(got.Min.X-startRect.Min.X) > 2 || absInt(got.Min.Y-startRect.Min.Y) > 2 {
		d.fail("the widget still at "+startRect.String()+" after a normal-mode drag", fmt.Sprintf("%v (found %v)", got, ok))
	}
	// A right click opens a small menu with one row; it enters edit when chosen.
	_, mr := openWidgetPopup(d, startRect)
	if rows := menuRowBandsIn(d, mr); len(rows) != 1 {
		d.fail("a one-row widget menu in the normal mode", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	texts := menuTextsIn(d, mr)
	hasEdit := false
	for _, t := range texts {
		if strings.Contains(strings.ReplaceAll(norm(t), " ", ""), "edit") {
			hasEdit = true
		}
	}
	if !hasEdit {
		d.fail("the normal-mode widget menu offers Edit", fmt.Sprintf("%q", texts))
	}
	closeWidgetPopup(d, startRect, mr)

	d.step("After picking Edit, a left drag anywhere in a widget's rectangle moves it; a right click offers Small, Medium and Large, no Remove; a picked size changes it.")
	editEnter(d, startRect)
	offset := image.Pt(max(40, startRect.Dx()/4), max(40, startRect.Dy()/4))
	grab := startRect.Min.Add(offset)
	midPoint := image.Pt(640, 400)
	releasePoint := image.Pt(820, 560)

	press(grab)
	move(grab, midPoint, 5)
	midRect := waitPatch(midPoint.Sub(offset))
	if !midPoint.In(midRect) {
		d.fail(fmt.Sprintf("the pointer %v inside the dragged patch", midPoint), fmt.Sprintf("%v", midRect))
	}
	if midRect.Min == startRect.Min {
		d.fail("the patch moved from A", fmt.Sprintf("still at %v", midRect.Min))
	}

	move(midPoint, releasePoint, 5)
	waitPatch(releasePoint.Sub(offset))
	release(releasePoint)
	released := waitPatch(releasePoint.Sub(offset))
	if !releasePoint.In(released) {
		d.fail(fmt.Sprintf("the release point %v inside the patch", releasePoint), fmt.Sprintf("%v", released))
	}
	if released.Overlaps(startRect) {
		d.fail(fmt.Sprintf("the patch after release not overlapping A %v", startRect), fmt.Sprintf("%v", released))
	}

	// Wait and check that it stays where it was released.
	time.Sleep(500 * time.Millisecond)
	stayed, ok := d.deskContent("red")
	if !ok || stayed != released {
		d.fail(fmt.Sprintf("the widget staying at %v", released), fmt.Sprintf("%v (found %v)", stayed, ok))
	}

	// Extra: a plain left click without movement does not move the widget.
	clickPt := released.Min.Add(image.Pt(released.Dx()/2, released.Dy()/2))
	press(clickPt)
	release(clickPt)
	time.Sleep(400 * time.Millisecond)
	afterClick, ok := d.deskContent("red")
	if !ok || afterClick != released {
		d.fail(fmt.Sprintf("the widget still at %v after a plain click", released), fmt.Sprintf("%v (found %v)", afterClick, ok))
	}

	// Extra: dragging from near the bottom-right edge keeps the grab point under the pointer (no snap to the centre).
	edge := afterClick.Max.Sub(image.Pt(5, 5))
	edgeOffset := edge.Sub(afterClick.Min)
	target := image.Pt(260, 560)
	press(edge)
	move(edge, target, 8)
	edgeMoved := waitPatch(target.Sub(edgeOffset))
	if !target.In(edgeMoved) {
		d.fail(fmt.Sprintf("the pointer %v inside the patch", target), fmt.Sprintf("%v", edgeMoved))
	}
	release(target)
	edgeFinal := waitPatch(target.Sub(edgeOffset))
	if !target.In(edgeFinal) {
		d.fail(fmt.Sprintf("the release point %v inside the patch", target), fmt.Sprintf("%v", edgeFinal))
	}

	// Extra: a drag starts from a blank spot inside the transparent widget, not only from drawn ink.
	gap := mid(blankBox)
	delta := image.Pt(-220, 20)
	blankTarget := gap.Add(delta)
	drag(d, gap, blankTarget)
	wantBox := blankBox.Add(delta)
	gotBox := waitFor(d, "the blank widget follows the drag from its empty spot", func() (image.Rectangle, string, bool) {
		regs := d.deskColourRegions("blue", 16)
		b := dotsBox(regs)
		if b.Empty() {
			return image.Rectangle{}, fmt.Sprint(regs), false
		}
		return b, fmt.Sprint(b), absInt(b.Min.X-wantBox.Min.X) <= 2 && absInt(b.Min.Y-wantBox.Min.Y) <= 2
	})
	if !blankTarget.In(gotBox) {
		d.fail(fmt.Sprintf("the release point %v inside the dragged blank widget", blankTarget), gotBox.String())
	}
}
