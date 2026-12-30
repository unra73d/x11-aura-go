package scenario

import (
	"fmt"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// spec: keyboard/layout
func TestKeyboard(t *testing.T) {
	d := start(t, dock("keyboard"))
	setLayouts(t)
	start := layout(t, d)

	d.step("When the user scrolls down over the widget, the next layout comes. Up brings the previous one. After the last comes the first.")
	d.widget().scroll(down, 1)
	expectLayout(t, d, (start+1)%3)
	d.widget().scroll(down, 1)
	expectLayout(t, d, (start+2)%3)
	d.widget().scroll(down, 1)
	expectLayout(t, d, start)
	d.widget().scroll(up, 1)
	expectLayout(t, d, (start+2)%3)
	d.widget().scroll(up, 1)
	expectLayout(t, d, (start+1)%3)
	d.widget().scroll(up, 1)
	expectLayout(t, d, start)

	d.step("When a quick swipe makes many steps, the layout changes only once.")
	before := layout(t, d)
	next := (before + 1) % 3
	d.widget().scroll(down, 5)
	expectLayout(t, d, next)
	d.widget().scroll(down, 1)
	expectLayout(t, d, (next+1)%3)

	d.step("When the user clicks the widget, the next layout comes.")
	before = layout(t, d)
	d.widget().changes(func() { d.widget().click() })
	expectLayout(t, d, (before+1)%3)
}

func setLayouts(t *testing.T) {
	t.Helper()
	if err := desk.Run("setxkbmap", "-layout", "us,ua,de"); err != nil {
		t.Fatal(err)
	}
}

func layout(t *testing.T, d *desktop) byte {
	t.Helper()
	g, err := keyboardGroup(d)
	d.must(err)
	return g
}

func expectLayout(t *testing.T, d *desktop, want byte) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for {
		got := layout(t, d)
		if got == want {
			break
		}
		if time.Now().After(end) {
			d.fail(fmt.Sprintf("layout %d", want), fmt.Sprintf("layout %d", got))
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(600 * time.Millisecond)
	if got := layout(t, d); got != want {
		d.fail(fmt.Sprintf("layout stays %d", want), fmt.Sprintf("layout %d", got))
	}
}

// keyboardGroup reads the locked group of the core keyboard.
func keyboardGroup(d *desktop) (byte, error) {
	ext, err := xproto.QueryExtension(d.X.Conn, 9, "XKEYBOARD").Reply()
	if err != nil {
		return 0, err
	}
	if !ext.Present {
		return 0, fmt.Errorf("the X server has no XKB")
	}
	buf := make([]byte, 8)
	buf[0] = ext.MajorOpcode
	buf[1] = 4 // XkbGetState
	xgb.Put16(buf[2:], 2)
	xgb.Put16(buf[4:], 0x0100) // XkbUseCoreKbd
	ck := d.X.Conn.NewCookie(true, true)
	d.X.Conn.NewRequest(buf, ck)
	r, err := ck.Reply()
	if err != nil {
		return 0, err
	}
	if len(r) < 32 {
		return 0, fmt.Errorf("the XKB reply is too short")
	}
	return r[13], nil
}
