package notify

import (
	"errors"
	"html"
	"image"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/part"
)

const (
	busName = "org.freedesktop.Notifications"
	busPath = dbus.ObjectPath("/org/freedesktop/Notifications")

	expired   = 1
	dismissed = 2
	closed    = 3
)

// note is one notification.
type note struct {
	id            uint32
	app           string
	summary, body string
	icon          string      // a name or a path
	image         image.Image // comes before icon
	actions       []action
	fallback      bool // a click on the note itself means something
	critical, low bool
	level         int           // of a bar in percent, or -1
	timeout       time.Duration // 0 is the default, below 0 is never
}

type action struct{ key, label string }

type server struct {
	p     *part.Part
	conn  *dbus.Conn
	posts chan<- func(*board)
	last  atomic.Uint32
}

func serve(p *part.Part, posts chan<- func(*board)) (*server, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	p.Defer(func() { conn.Close() })
	s := &server{p: p, conn: conn, posts: posts}
	if err := conn.Export(s, busPath, busName); err != nil {
		return nil, err
	}
	r, err := conn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return nil, err
	}
	if r != dbus.RequestNameReplyPrimaryOwner {
		return nil, errors.New("another program already shows notifications")
	}
	return s, nil
}

func (s *server) closed(id, reason uint32) {
	s.conn.Emit(busPath, busName+".NotificationClosed", id, reason)
}

func (s *server) invoked(id uint32, key string) {
	s.conn.Emit(busPath, busName+".ActionInvoked", id, key)
}

// The methods below are called over D-Bus, each in its own goroutine.

func (s *server) GetCapabilities() ([]string, *dbus.Error) {
	return []string{"actions", "body", "icon-static"}, nil
}

func (s *server) GetServerInformation() (name, vendor, version, spec string, err *dbus.Error) {
	return "aura-notify", "Aura", "0.1", "1.2", nil
}

func (s *server) CloseNotification(id uint32) *dbus.Error {
	part.Post(s.p, s.posts, func(b *board) { b.remove(id, closed) })
	return nil
}

func (s *server) Notify(app string, replaces uint32, icon, summary, body string, actions []string,
	hints map[string]dbus.Variant, expire int32) (uint32, *dbus.Error) {
	defer s.p.Catch()
	id := replaces
	for id == 0 {
		id = s.last.Add(1)
	}
	n := newNote(app, icon, summary, body, actions, hints, expire)
	n.id = id
	part.Post(s.p, s.posts, func(b *board) { b.add(n) })
	return id, nil
}

func newNote(app, icon, summary, body string, actions []string, hints map[string]dbus.Variant, expire int32) *note {
	n := &note{app: clean(app), summary: clean(summary), body: clean(plain(body)), icon: iconPath(icon), level: -1}
	if v, ok := hints["value"].Value().(int32); ok {
		n.level = int(max(0, min(v, 100)))
	}
	if n.summary == "" {
		n.summary = n.app
	}
	switch u, _ := hints["urgency"].Value().(byte); {
	case u == 2:
		n.critical = true
	case u == 0 && hints["urgency"].Value() != nil:
		n.low = true
	}
	switch {
	case expire > 0:
		n.timeout = time.Duration(expire) * time.Millisecond
	case expire == 0 || n.critical:
		n.timeout = -1
	}
	for i := 0; i+1 < len(actions); i += 2 {
		if actions[i] == "default" {
			n.fallback = true
		} else if label := clean(actions[i+1]); label != "" && len(n.actions) < 4 {
			n.actions = append(n.actions, action{actions[i], label})
		}
	}
	for _, k := range []string{"image-data", "image_data", "icon_data"} {
		if n.image == nil {
			n.image = rawImage(hints[k])
		}
	}
	for _, k := range []string{"image-path", "image_path"} {
		if p, _ := hints[k].Value().(string); p != "" {
			n.icon = iconPath(p)
		}
	}
	if id, _ := hints["desktop-entry"].Value().(string); id != "" && n.icon == "" && !strings.Contains(id, "/") {
		if a := apps.Find(id); a != nil {
			n.icon = a.Icon
		}
	}
	return n
}

func iconPath(s string) string {
	if u, err := url.Parse(s); err == nil && u.Scheme == "file" {
		return u.Path
	}
	return s
}

// Programs may send this markup even though we do not ask for it.
var tags = regexp.MustCompile(`(?i)</?(b|i|u|a|img|span|br)\b[^>]*>`)

func plain(s string) string {
	if len(s) > 4000 {
		s = s[:4000]
	}
	return html.UnescapeString(tags.ReplaceAllString(s, ""))
}

// clean drops what cannot be drawn.
func clean(s string) string {
	s = strings.ToValidUTF8(s, "")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' || r == 0x7f {
			return -1
		}
		return r
	}, s))
}

// rawImage reads the image-data hint: width, height, row length, has alpha, bits, channels, pixels.
func rawImage(v dbus.Variant) image.Image {
	f, _ := v.Value().([]any)
	if len(f) != 7 {
		return nil
	}
	w, ok1 := f[0].(int32)
	h, ok2 := f[1].(int32)
	stride, ok3 := f[2].(int32)
	alpha, ok4 := f[3].(bool)
	bits, ok5 := f[4].(int32)
	pix, ok6 := f[6].([]byte)
	size := int32(3)
	if alpha {
		size = 4
	}
	if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6) || bits != 8 || w < 1 || h < 1 || w > 4096 || h > 4096 ||
		stride < w*size || int64(stride)*int64(h-1)+int64(w*size) > int64(len(pix)) {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	for y := range int(h) {
		for x := range int(w) {
			p := pix[y*int(stride)+x*int(size):]
			q := img.Pix[y*img.Stride+x*4:]
			q[0], q[1], q[2], q[3] = p[0], p[1], p[2], 255
			if alpha {
				q[3] = p[3]
			}
		}
	}
	return img
}
