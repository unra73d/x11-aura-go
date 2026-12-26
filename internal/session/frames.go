package session

import (
	"encoding/xml"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/frame"
)

// Openbox draws the frames of the windows, by a theme. Ours is made from the colours of the desktop.

var (
	themePart = regexp.MustCompile(`(?s)<theme>.*?</theme>`)
	themeName = regexp.MustCompile(`<name>[^<]*</name>`) // the first one; the others are of fonts
	layout    = regexp.MustCompile(`<titleLayout>[^<]*</titleLayout>`)
	small     = regexp.MustCompile(`<size>\s*[1-9]\s*</size>`) // of the fonts; the usual 8 is hard to read
)

// withFrames puts another theme into the config of Openbox: a name, or a folder with a full path.
func withFrames(rc, theme string, ours bool) string {
	var name strings.Builder
	xml.EscapeText(&name, []byte(theme))
	return themePart.ReplaceAllStringFunc(rc, func(s string) string {
		if at := themeName.FindStringIndex(s); at != nil {
			s = s[:at[0]] + "<name>" + name.String() + "</name>" + s[at[1]:]
		}
		if ours {
			s = layout.ReplaceAllLiteralString(s, "<titleLayout>NLIMC</titleLayout>")
			s = small.ReplaceAllLiteralString(s, "<size>10</size>")
		}
		return s
	})
}

// mix goes from one colour to another by a part.
func mix(a, b color.NRGBA, part float64) string {
	c := frame.Mix(a, b, part)
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// frameTheme has plain titles. The part "frame" puts the accent into them.
func frameTheme(t conf.Theme) string {
	bg, text, title := t.Background, t.Text, frame.Title(t)
	return strings.NewReplacer(
		"RAISED", mix(title, title, 0),
		"BACK", mix(bg, text, 0), "EDGE", mix(bg, text, .2), "HOVER", mix(bg, text, .16),
		"TEXT", mix(bg, text, 1), "PALE", mix(bg, text, .45), "FAINT", mix(bg, text, .25), "ACCENT", mix(t.Accent, text, 0),
	).Replace(`# Made by aura-session from the colours of the desktop. Changes here are lost.
border.width: 1
padding.width: 8
padding.height: 5
window.handle.width: 0
window.client.padding.width: 0
window.label.text.justify: center

window.active.border.color: BACK
window.active.title.separator.color: BACK
window.active.title.bg: flat solid
window.active.title.bg.color: RAISED
window.active.label.bg: parentrelative
window.active.label.text.color: TEXT
window.active.button.*.bg: parentrelative
window.active.button.*.image.color: TEXT
window.active.button.*.hover.bg: flat solid
window.active.button.*.hover.bg.color: HOVER
window.active.button.*.hover.image.color: ACCENT
window.active.button.*.pressed.bg: flat solid
window.active.button.*.pressed.bg.color: EDGE
window.active.button.*.pressed.image.color: ACCENT
window.active.button.disabled.image.color: FAINT

window.inactive.border.color: BACK
window.inactive.title.separator.color: BACK
window.inactive.title.bg: flat solid
window.inactive.title.bg.color: BACK
window.inactive.label.bg: parentrelative
window.inactive.label.text.color: PALE
window.inactive.button.*.bg: parentrelative
window.inactive.button.*.image.color: PALE
window.inactive.button.*.hover.bg: flat solid
window.inactive.button.*.hover.bg.color: HOVER
window.inactive.button.*.hover.image.color: TEXT
window.inactive.button.disabled.image.color: FAINT

menu.border.width: 1
menu.border.color: EDGE
menu.title.bg: flat solid
menu.title.bg.color: RAISED
menu.title.text.color: TEXT
menu.items.bg: flat solid
menu.items.bg.color: BACK
menu.items.text.color: TEXT
menu.items.disabled.text.color: PALE
menu.items.active.bg: flat solid
menu.items.active.bg.color: HOVER
menu.items.active.text.color: TEXT

osd.border.width: 1
osd.border.color: EDGE
osd.bg: flat solid
osd.bg.color: BACK
osd.label.bg: parentrelative
osd.label.text.color: TEXT
osd.hilight.bg: flat solid
osd.hilight.bg.color: ACCENT
osd.unhilight.bg: flat solid
osd.unhilight.bg.color: RAISED
`)
}

// The signs on the buttons, 10 by 10.
var frameSigns = map[string][]string{
	"close": {
		"..........", ".#......#.", "..#....#..", "...#..#...", "....##....",
		"....##....", "...#..#...", "..#....#..", ".#......#.", ".........."},
	"iconify": {
		"..........", "..........", "..........", "..........", "..........",
		"..........", "..........", ".########.", "..........", ".........."},
	"max": {
		"..........", ".########.", ".#......#.", ".#......#.", ".#......#.",
		".#......#.", ".#......#.", ".#......#.", ".########.", ".........."},
	"max_toggled": {
		"..........", "...######.", "...#....#.", ".######.#.", ".#....#.#.",
		".#....#.#.", ".#....###.", ".#....#...", ".######...", ".........."},
}

// xbm writes a sign in the format that Openbox reads: bits, the left one lowest.
func xbm(rows []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#define s_width %d\n#define s_height %d\nstatic unsigned char s_bits[] = {\n", len(rows[0]), len(rows))
	for _, row := range rows {
		bits := make([]byte, (len(row)+7)/8)
		for x := range row {
			if row[x] == '#' {
				bits[x/8] |= 1 << (x % 8)
			}
		}
		for _, v := range bits {
			fmt.Fprintf(&b, " 0x%02x,", v)
		}
		b.WriteByte('\n')
	}
	return b.String() + "};\n"
}

// writeFrames makes the theme and returns its folder.
func writeFrames(t conf.Theme) (string, error) {
	top := conf.StatePath("frames")
	dir := filepath.Join(top, "openbox-3")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for name, rows := range frameSigns {
		if err := conf.WriteFile(filepath.Join(dir, name+".xbm"), []byte(xbm(rows))); err != nil {
			return "", err
		}
	}
	return top, conf.WriteFile(filepath.Join(dir, "themerc"), []byte(frameTheme(t)))
}
