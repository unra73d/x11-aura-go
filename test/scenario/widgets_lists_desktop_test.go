package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/test/desk"
)

// spec: widgets/lists
func TestWidgetListsDesktop(t *testing.T) {
	d := start(t, dock("clock"), panel("left", "clock"), widgets("probe", "deskprobe"))
	deskProbe := widgetTitle(d, "deskprobe")
	probe := widgetTitle(d, "probe")

	d.step("A bar list offers only widgets for bars, and the desktop offers only widgets for the desktop.")
	// The panel list offers the bar widget and adds it to the panel, never the desktop widget.
	d.must(d.With("aura-settings", []string{"-page", "Panel"}, func() error {
		d.word("Add a widget").clickAt(0.9, 0.5)
		d.text(probe).isThere()
		d.text(deskProbe).isGone()
		d.text(probe).click()
		d.cfg("panel").has("left = probe")
		d.bar("panel").colour("red").isThere()
		return nil
	}))
	// Never put the desktop widget in a bar: it has not drawn anywhere.
	if got := strings.TrimSpace(d.file("deskprobe").text()); got != "" {
		d.fail("the desktop widget never draws in a bar", fmt.Sprintf("deskprobe log: %q", got))
	}

	// The desktop menu offers the Add widget list, which offers only desktop widgets, never the bar widget.
	clean := image.Pt(320, 480)
	openDesktopMenu(d, clean)
	firstLines := desktopMenuLines(d)
	hasLabel := func(lines []desk.Line, label string) bool {
		want := strings.ReplaceAll(norm(label), " ", "")
		for _, l := range lines {
			if strings.Contains(strings.ReplaceAll(norm(l.Text), " ", ""), want) {
				return true
			}
		}
		return false
	}
	if !hasLabel(firstLines, "Add widget") || hasLabel(firstLines, deskProbe) || hasLabel(firstLines, probe) {
		d.fail("the desktop menu offers Add widget and no individual widgets",
			fmt.Sprintf("first menu lines %q", firstLines))
	}
	desktopMenuClickLabel(d, "Add widget")
	waitWidgetListMenu(d)
	waitFor(d, "the desktop widget list offers the desktop widget and never the bar widget", func() (bool, string, bool) {
		lines := desktopMenuLines(d)
		var texts []string
		for _, l := range lines {
			texts = append(texts, l.Text)
		}
		rows := desktopMenuRows(d)
		return true, fmt.Sprintf("%d widget rows, texts %q", len(rows), texts),
			hasLabel(lines, deskProbe) && len(rows) >= 3 && !hasLabel(lines, probe)
	})
	barTitle := strings.ReplaceAll(norm(probe), " ", "")
	for _, l := range desktopMenuLines(d) {
		got := strings.ReplaceAll(norm(l.Text), " ", "")
		if strings.Contains(got, barTitle) {
			d.fail("no bar widget in the desktop widget list", fmt.Sprintf("menu line %q", l.Text))
		}
	}
	closeDesktopMenu(d)

	// Picking the desktop widget on a clean desktop puts it there, never the bar widget.
	addDesktopWidget(d, deskProbe, clean)
	d.deskColour("green").isThere()
	d.file("deskprobe").has("draw deskprobe")
	if n := d.deskColourCount("red"); n != 0 {
		d.fail("no red bar widget on the desktop", fmt.Sprintf("%d red desktop patches", n))
	}
}
