package scenario

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// Helpers below belong to the scenarios Tenten will rewrite; they go away with those rewrites.
// writeConfig writes a whole config file of ~/.config/aura.
func writeConfig(d *desktop, name, text string) {
	d.Helper()
	p := filepath.Join(d.home, ".config/aura", name)
	d.must(os.MkdirAll(filepath.Dir(p), 0o755))
	d.must(os.WriteFile(p, []byte(text), 0o644))
}

// reload makes the running session read the config and widget files again.
func reload(d *desktop) {
	d.Helper()
	out, err := exec.Command("aura-session", "reload").CombinedOutput()
	if err != nil {
		d.Fatalf("reload: %v: %s", err, strings.TrimSpace(string(out)))
	}
}

func colorNear(a, b color.RGBA, tol int) bool {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(a.R, b.R) <= tol && d(a.G, b.G) <= tol && d(a.B, b.B) <= tol
}

func pixelsDifferent(a, b *image.RGBA) int {
	if a == nil || b == nil || a.Rect != b.Rect {
		return 1 << 30
	}
	n := 0
	for i := 0; i < len(a.Pix) && i < len(b.Pix); i += 4 {
		if !colorNear(color.RGBA{a.Pix[i], a.Pix[i+1], a.Pix[i+2], 255}, color.RGBA{b.Pix[i], b.Pix[i+1], b.Pix[i+2], 255}, 12) {
			n++
		}
	}
	return n
}

func colorBounds(img *image.RGBA, target color.RGBA, tol int) image.Rectangle {
	var out image.Rectangle
	found := false
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if colorNear(color.RGBA{c.R, c.G, c.B, 255}, target, tol) {
				p := image.Pt(x, y)
				if !found {
					out = image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}
					found = true
				} else {
					if p.X < out.Min.X {
						out.Min.X = p.X
					}
					if p.Y < out.Min.Y {
						out.Min.Y = p.Y
					}
					if p.X+1 > out.Max.X {
						out.Max.X = p.X + 1
					}
					if p.Y+1 > out.Max.Y {
						out.Max.Y = p.Y + 1
					}
				}
			}
		}
	}
	return out
}

func colorRegions(img *image.RGBA, target color.RGBA, tol, minArea int) []image.Rectangle {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	mask := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y)
			if colorNear(color.RGBA{c.R, c.G, c.B, 255}, target, tol) {
				mask[y*w+x] = true
			}
		}
	}
	var out []image.Rectangle
	seen := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if !mask[i] || seen[i] {
				continue
			}
			seen[i] = true
			queue := []int{i}
			minX, minY, maxX, maxY := x, y, x, y
			area := 0
			for len(queue) > 0 {
				j := queue[len(queue)-1]
				queue = queue[:len(queue)-1]
				xx, yy := j%w, j/w
				area++
				if xx < minX {
					minX = xx
				}
				if xx > maxX {
					maxX = xx
				}
				if yy < minY {
					minY = yy
				}
				if yy > maxY {
					maxY = yy
				}
				for _, nb := range [][2]int{{xx - 1, yy}, {xx + 1, yy}, {xx, yy - 1}, {xx, yy + 1}} {
					nx, ny := nb[0], nb[1]
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					k := ny*w + nx
					if mask[k] && !seen[k] {
						seen[k] = true
						queue = append(queue, k)
					}
				}
			}
			if area >= minArea {
				out = append(out, image.Rect(img.Rect.Min.X+minX, img.Rect.Min.Y+minY,
					img.Rect.Min.X+maxX+1, img.Rect.Min.Y+maxY+1))
			}
		}
	}
	return out
}

func center(r image.Rectangle) image.Point {
	return image.Pt((r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2)
}

func drag(d *desktop, from, to image.Point) {
	d.Helper()
	fake := func(kind, detail byte, p image.Point) {
		d.must(xtest.FakeInputChecked(d.X.Conn, kind, detail, 0, d.X.Root, int16(p.X), int16(p.Y), 0).Check())
	}
	fake(xproto.MotionNotify, 0, from)
	time.Sleep(20 * time.Millisecond)
	fake(xproto.ButtonPress, 1, from)
	time.Sleep(80 * time.Millisecond)
	for i := 1; i <= 10; i++ {
		p := from.Add(to.Sub(from).Mul(i).Div(10))
		fake(xproto.MotionNotify, 0, p)
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(80 * time.Millisecond)
	fake(xproto.MotionNotify, 0, to)
	fake(xproto.ButtonRelease, 1, to)
	time.Sleep(80 * time.Millisecond)
}

func untilLong(d *desktop, timeout time.Duration, what string, ok func() bool) {
	d.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	d.Fatal("it never happened: " + what)
}

func pidCPU(pid int) int64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	s := string(b)
	i := strings.LastIndex(s, ")")
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+2:])
	if len(f) < 15 {
		return 0
	}
	ut, _ := strconv.ParseInt(f[11], 10, 64)
	st, _ := strconv.ParseInt(f[12], 10, 64)
	return ut + st
}

// sessionCPU is the CPU time of the session: its process group and all its children, which may leave the group.
func sessionCPU(d *desktop) int64 {
	pgid, _ := syscall.Getpgid(d.session.Process.Pid)
	parent, cpu, group := map[int]int{}, map[int]int64{}, map[int]bool{}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			continue
		}
		s := string(b)
		i := strings.LastIndex(s, ")")
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+2:])
		if len(f) < 15 {
			continue
		}
		parent[pid], _ = strconv.Atoi(f[1])
		pg, _ := strconv.Atoi(f[2])
		group[pid] = pg == pgid
		cpu[pid] = pidCPU(pid)
	}
	var total int64
	for pid := range cpu {
		for p := pid; p > 1; p = parent[p] {
			if p == d.session.Process.Pid || group[pid] {
				total += cpu[pid]
				break
			}
		}
	}
	return total
}

// rfkillWatch copies writes to /dev/rfkill into the fake sysfs soft state, as the kernel would.
func rfkillWatch(d *desktop, stop chan struct{}) {
	prev := ""
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			b, _ := os.ReadFile("/dev/rfkill")
			cur := string(b)
			if len(b) >= 8 && cur != prev {
				prev = cur
				for off := 0; off+8 <= len(b); off += 8 {
					idx := binary.LittleEndian.Uint32(b[off : off+4])
					soft := b[off+6]
					if soft <= 1 {
						os.WriteFile(fmt.Sprintf("/sys/class/rfkill/rfkill%d/soft", idx), []byte(fmt.Sprintf("%d\n", soft)), 0o644)
					}
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
}

// rectOf is where w is on the screen.
func rectOf(d *desktop, w xproto.Window) image.Rectangle {
	d.Helper()
	g, err := xproto.GetGeometry(d.X.Conn, xproto.Drawable(w)).Reply()
	d.must(err)
	t, err := xproto.TranslateCoordinates(d.X.Conn, w, d.X.Root, 0, 0).Reply()
	d.must(err)
	at := image.Pt(int(t.DstX), int(t.DstY))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(int(g.Width), int(g.Height)))}
}

// auraWindow is the largest window of the dock or the panel, not its tooltip.
func auraWindow(d *desktop) xproto.Window {
	d.Helper()
	var best xproto.Window
	var area int
	for _, w := range d.Windows("aura-dock") {
		r := rectOf(d, w)
		if r.Dx()*r.Dy() > area {
			best, area = w, r.Dx()*r.Dy()
		}
	}
	if best == 0 {
		d.Fatal("there is no aura-dock window")
	}
	return best
}

// dockPoint is the middle of the dock with one item.
func dockPoint(d *desktop) image.Point {
	d.Helper()
	r := rectOf(d, auraWindow(d))
	return r.Min.Add(r.Max).Div(2)
}
