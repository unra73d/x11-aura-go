package run

import (
	"fmt"
	"image"
	"io/fs"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/calc"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/settings"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// Their ids start with a colon, so they are not there before something is typed.

func settingChoices() (list []*choice) {
	for _, e := range settings.Entries() {
		list = append(list, &choice{id: ":set " + e.Page + "/" + e.Label, group: groupActions, name: e.Label, hint: e.Page, icon: "aura-settings", words: e.Words,
			run: func() error { return apps.Start("", "aura-settings", "-page", e.Page) }})
	}
	return list
}

func windowChoices(x *ui.X) (list []*choice) {
	current := 0
	if d := x.Prop32(x.Root, "_NET_CURRENT_DESKTOP"); len(d) > 0 {
		current = int(d[0])
	}
	for _, v := range x.Prop32(x.Root, "_NET_CLIENT_LIST") {
		w := xproto.Window(v)
		title := x.Title(w)
		if x.Skip(w) || title == "" {
			continue
		}
		c := &choice{id: ":window", key: fmt.Sprintf("window:%d", w), group: groupWindows, name: title}
		if a := apps.ForWindow(x.Class(w)); a != nil {
			c.icon, c.words, c.hint = a.Icon, []string{a.Name, a.Local}, a.Local
		}
		if d := x.Prop32(w, "_NET_WM_DESKTOP"); len(d) > 0 && d[0] != 0xffffffff && int(d[0]) != current {
			if c.hint != "" {
				c.hint += " · "
			}
			c.hint += fmt.Sprintf("desktop %d", int(d[0])+1)
		}
		c.run = func() error {
			x.Ask(w, "_NET_ACTIVE_WINDOW", 2, 0, 0)
			return nil
		}
		list = append(list, c)
	}
	return list
}

// fileChoices looks through the home folder, for a short time.
func fileChoices() (list []*choice) {
	defer func() {
		if p := recover(); p != nil { // it runs in the background, where this would end the whole desktop
			log.Printf("reading the files: %v", p)
			list = nil
		}
	}()
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	const most, deep = 30000, 7
	end := time.Now().Add(150 * time.Millisecond)
	filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if path == home {
			return err
		}
		if len(list) >= most || len(list)%256 == 0 && time.Now().After(end) {
			return fs.SkipAll
		}
		name := d.Name()
		if err != nil || name[0] == '.' || name == "node_modules" || name == "__pycache__" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil && info.Mode().Perm()&0o111 != 0 {
				return nil // a program, not a file to open
			}
		}
		folder := filepath.Dir(path)
		c := &choice{id: ":file " + path, group: groupFiles, name: name, hint: "~" + strings.TrimPrefix(folder, home)}
		if c.icon = "folder"; !d.IsDir() {
			c.icon = strings.ReplaceAll(apps.MimeByName(name), "/", "-")
		}
		c.run = func() error { return open(path, d.IsDir()) }
		if strings.HasPrefix(c.icon, "image-") {
			c.picture = func(size int) *image.RGBA { return thumb(path, size) }
		}
		list = append(list, c)
		if d.IsDir() && strings.Count(path[len(home):], "/") >= deep {
			return fs.SkipDir
		}
		return nil
	})
	return list
}

// thumb is a small copy of a picture, or nil.
func thumb(path string, size int) (small *image.RGBA) {
	defer func() {
		if p := recover(); p != nil { // a broken file must not end the desktop
			log.Printf("%s: %v", path, p)
			small = nil
		}
	}()
	src, err := ui.ReadImageMax(path, 50e6) // too much memory
	if err != nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	long := max(w, h)
	if long < 8 { // nothing to see
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, max(1, w*size/long), max(1, h*size/long)))
	pix.Scale(img, img.Rect, src, src.Bounds(), false)
	return img
}

func open(path string, folder bool) error {
	if folder {
		return apps.Start("", "aura-files", path)
	}
	if list := apps.Handlers(apps.Mime(path)); len(list) > 0 {
		return list[0].Open([]string{path}, filepath.Dir(path))
	}
	return apps.Start("", "xdg-open", path)
}

// sumChoice is the result, when a sum was typed.
func sumChoice(text string) *choice {
	expr := strings.TrimSpace(text)
	expr = strings.TrimSpace(strings.TrimPrefix(expr, "="))
	if !strings.ContainsAny(expr, "0123456789") || !strings.ContainsAny(strings.TrimLeft(expr, "-+ "), "+-*/^%×÷√!(") {
		return nil
	}
	v, err := calc.Eval(expr, new(big.Float))
	if err != nil {
		return nil
	}
	s := calc.Format(v)
	if s == expr {
		return nil
	}
	return &choice{name: "= " + s, hint: "Enter goes on with the result", group: groupActions, key: "sum", icon: "aura-calc", text: s}
}
